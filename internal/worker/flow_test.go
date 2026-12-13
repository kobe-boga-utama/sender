package worker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"sender/internal/provider"
	"sender/internal/store"
)

// TestRunFlow: integrasi dari awal sampai akhir. Worker.Run berjalan sungguhan di atas SQLite:
// broadcast WA + Email → klaim → kirim (sukses, retry, gagal permanen, opt-out, bounce) → status
// broadcast → callback HTTP ke klien → shutdown bersih.
func TestRunFlow(t *testing.T) {
	// klien penerima callback
	var cbMu sync.Mutex
	var events []string
	hook := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		cbMu.Lock()
		events = append(events, r.Header.Get("X-Sender-Event"))
		cbMu.Unlock()
	}))
	defer hook.Close()

	var tempFailed sync.Once
	wa := &fakeChecker{state: map[string]string{"default": "WORKING", "sales": "WORKING", "putus": "STOPPED"}}
	wa.send = func(_ context.Context, d *store.Delivery) (string, error) {
		switch d.Address {
		case "628000":
			return "", &provider.SendError{Permanent: true, Err: errors.New("nomor tidak terdaftar")}
		case "628222": // gagal sementara sekali, lalu sukses
			failed := false
			tempFailed.Do(func() { failed = true })
			if failed {
				return "", errors.New("WAHA timeout")
			}
		case "628444":
			panic("bug provider")
		}
		return "wamid_" + d.ID, nil
	}
	email := &fakeSender{send: func(_ context.Context, d *store.Delivery) (string, error) {
		if d.Address == "hilang@x.id" {
			return "", &provider.SendError{Permanent: true, Bounce: true, Err: errors.New("550 5.1.1 user unknown")}
		}
		return "<" + d.ID + "@sender>", nil
	}}

	cfg := testCfg()
	cfg.MaxAttempts = 2
	cfg.EmailWorkers = 2
	cfg.CallbackTimeout = 5 * time.Second
	cfg.CallbackMaxAttempts = 3
	w, st, logs := newTestWorker(t, cfg, nil, email)
	w.wa = wa

	ctx := context.Background()
	now := store.Now()
	d := func(id, ch, addr, sess string) store.Delivery {
		return store.Delivery{ID: id, Channel: ch, Address: addr, Session: sess, RenderedBody: "halo", Status: "queued", NextAttemptAt: now, CreatedAt: now}
	}
	mk := func(msgID string, ds ...store.Delivery) {
		for i := range ds {
			ds[i].MessageID = msgID
		}
		m := &store.Message{ID: msgID, Source: "api", Channels: []string{"wa", "email"}, Body: "halo", Format: "text", Status: "processing", CreatedAt: now, CallbackURL: hook.URL}
		if err := st.CreateMessage(ctx, m, ds); err != nil {
			t.Fatal(err)
		}
	}
	mk("m-ok",
		d("w-ok", "wa", "628111", "default"),
		d("w-sales", "wa", "628555", "sales"),
		d("w-retry", "wa", "628222", "default"),
		d("e-ok", "email", "ok@x.id", ""))
	mk("m-mix",
		d("w-perm", "wa", "628000", "default"),
		d("w-optout", "wa", "628333", "default"),
		d("w-panic", "wa", "628444", "default"),
		d("e-bounce", "email", "hilang@x.id", ""))
	mk("m-putus", d("w-putus", "wa", "628666", "putus")) // sesi STOPPED: tidak boleh dikirim
	// opt-out masuk setelah delivery diantrekan (worker yang harus menolak)
	st.DB.Exec(`INSERT INTO optouts(channel,address,created_at,reason) VALUES('wa','628333',?,'uji')`, now)
	time.Sleep(2 * time.Millisecond)

	runCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { w.Run(runCtx); close(done) }()

	// percepat retry: jadwal ulang (backoff 30s+) dimajukan ke sekarang
	final := map[string]string{"w-ok": "sent", "w-sales": "sent", "w-retry": "sent", "e-ok": "sent",
		"w-perm": "failed", "w-optout": "skipped", "w-panic": "failed", "e-bounce": "failed"}
	deadline := time.Now().Add(15 * time.Second)
	for {
		st.DB.Exec(`UPDATE deliveries SET next_attempt_at=? WHERE status='queued' AND attempt_count>0`, store.Now())
		pending := 0
		for id, want := range final {
			if getRow(t, st, id).Status != want {
				pending++
			}
		}
		if pending == 0 {
			break
		}
		if time.Now().After(deadline) {
			for id := range final {
				t.Logf("%s: %+v", id, getRow(t, st, id))
			}
			t.Fatalf("delivery tidak mencapai status akhir. log:\n%s", logs)
		}
		time.Sleep(50 * time.Millisecond)
	}

	// detail per delivery
	if r := getRow(t, st, "w-retry"); r.Attempts != 2 || r.PID != "wamid_w-retry" {
		t.Errorf("w-retry harus sukses di percobaan ke-2: %+v", r)
	}
	if r := getRow(t, st, "w-panic"); r.Attempts != cfg.MaxAttempts || !strings.Contains(r.LastErr, "panic") {
		t.Errorf("w-panic harus gagal setelah MAX_ATTEMPTS dengan pesan panic: %+v", r)
	}
	if n := wa.count("628333"); n != 0 {
		t.Errorf("alamat opt-out tidak boleh dikirimi, dikirimi %d kali", n)
	}
	var bounce string
	st.DB.QueryRow(`SELECT COALESCE(bounce,'') FROM deliveries WHERE id='e-bounce'`).Scan(&bounce)
	if bounce != "hard" {
		t.Errorf("e-bounce harus tercatat hard bounce, dapat %q", bounce)
	}
	if !st.OptedOut(ctx, "email", "hilang@x.id") {
		t.Error("hard bounce harus membuat alamat opt-out")
	}
	// sesi STOPPED: tetap di antrean, tidak dikirim, tidak menghambat sesi lain
	if r := getRow(t, st, "w-putus"); r.Status != "queued" || r.Attempts != 0 || wa.count("628666") != 0 {
		t.Errorf("delivery sesi STOPPED harus tetap antre: %+v", r)
	}
	if wa.count("628111") != 1 || wa.count("628555") != 1 || email.count("ok@x.id") != 1 {
		t.Errorf("tiap penerima sukses harus dikirimi tepat sekali: wa=%v email=%v", wa.calls, email.calls)
	}

	// status broadcast
	for id, want := range map[string]string{"m-ok": "completed", "m-mix": "partial"} {
		m, err := st.GetMessage(ctx, id)
		if err != nil || m.Status != want {
			t.Errorf("broadcast %s: status %v, mau %s (err %v)", id, m.Status, want, err)
		}
	}

	// callback ke klien: semua event terkirim (status done), termasuk event selesainya broadcast
	deadline = time.Now().Add(10 * time.Second)
	for {
		var pend int
		st.DB.QueryRow(`SELECT COUNT(*) FROM callbacks WHERE status!='done'`).Scan(&pend)
		if pend == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d callback belum terkirim", pend)
		}
		time.Sleep(50 * time.Millisecond)
	}
	cbMu.Lock()
	got, _ := json.Marshal(events)
	cbMu.Unlock()
	for _, ev := range []string{"delivery.sent", "delivery.failed"} {
		if !strings.Contains(string(got), ev) {
			t.Errorf("event %s tidak diterima klien: %s", ev, got)
		}
	}

	// shutdown bersih
	stop()
	select {
	case <-done:
	case <-time.After(w.grace + 5*time.Second):
		t.Fatal("Run tidak berhenti setelah ctx dibatalkan")
	}
	if strings.Contains(logs.String(), "goroutine worker panic") {
		t.Errorf("panic provider harus ditangani di process, bukan merestart goroutine:\n%s", logs)
	}
}
