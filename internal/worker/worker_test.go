package worker

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"sender/internal/config"
	"sender/internal/provider"
	"sender/internal/store"
)

// fakeSender: provider tiruan; perilaku tiap kiriman ditentukan fungsi send.
type fakeSender struct {
	mu    sync.Mutex
	calls []string    // alamat yang dikirimi, berurutan
	at    []time.Time // waktu tiap kiriman
	send  func(ctx context.Context, d *store.Delivery) (string, error)
}

func (f *fakeSender) Send(ctx context.Context, d *store.Delivery) (string, error) {
	f.mu.Lock()
	f.calls = append(f.calls, d.Address)
	f.at = append(f.at, time.Now())
	f.mu.Unlock()
	if f.send == nil {
		return "pid_" + d.ID, nil
	}
	return f.send(ctx, d)
}

func (f *fakeSender) count(addr string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, a := range f.calls {
		if a == addr {
			n++
		}
	}
	return n
}

// syncBuf: penampung log yang aman dipakai beberapa goroutine.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

func testCfg() config.Config {
	return config.Config{WahaSession: "default", ShutdownGrace: 8 * time.Second, MaxAttempts: 3, WADailyLimit: 100, EmailRate: 100, EmailWorkers: 1, CallbackWorkers: 1}
}

func newTestWorker(t *testing.T, cfg config.Config, wa, email *fakeSender) (*Worker, *store.Store, *syncBuf) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.DB.Close() })
	buf := &syncBuf{}
	log := slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	if wa == nil {
		wa = &fakeSender{}
	}
	if email == nil {
		email = &fakeSender{}
	}
	return New(cfg, st, wa, email, log), st, buf
}

// enqueue membuat satu broadcast dengan delivery queued untuk tiap alamat (id delivery = alamat).
func enqueue(t *testing.T, st *store.Store, msgID, channel string, addrs ...string) {
	t.Helper()
	now := store.Now()
	ds := make([]store.Delivery, len(addrs))
	for i, a := range addrs {
		ds[i] = store.Delivery{ID: a, MessageID: msgID, Channel: channel, Address: a, RenderedBody: "halo", Status: "queued", NextAttemptAt: now, CreatedAt: now}
		if channel == "wa" {
			ds[i].Session = "default"
		}
	}
	m := &store.Message{ID: msgID, Source: "api", Channels: []string{channel}, Body: "halo", Format: "text", Status: "processing", CreatedAt: now}
	if err := st.CreateMessage(context.Background(), m, ds); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond) // next_attempt_at harus sudah lewat saat Claim
}

type row struct {
	Status   string
	Attempts int
	PID      string
	LastErr  string
	Next     string
}

func getRow(t *testing.T, st *store.Store, id string) row {
	t.Helper()
	var r row
	err := st.DB.QueryRow(`SELECT status, attempt_count, COALESCE(provider_message_id,''), COALESCE(last_error,''), COALESCE(next_attempt_at,'')
		FROM deliveries WHERE id=?`, id).Scan(&r.Status, &r.Attempts, &r.PID, &r.LastErr, &r.Next)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// claim mengambil delivery berikutnya dari antrean, gagal bila kosong.
func claim(t *testing.T, st *store.Store, channel string) *store.Delivery {
	t.Helper()
	d, err := st.Claim(context.Background(), channel, 2*time.Minute, nil)
	if err != nil || d == nil {
		t.Fatalf("claim %s: %v %v", channel, d, err)
	}
	return d
}

// ---------------------------------------------------------------------------
// Bug 1: pencatatan hasil kirim tidak boleh hilang saat ctx dibatalkan (shutdown).

func TestSentRecordedWhenShutdownDuringSend(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	wa := &fakeSender{send: func(_ context.Context, d *store.Delivery) (string, error) {
		cancel() // SIGTERM datang tepat saat WAHA sudah menerima pesan
		return "wamid_1", nil
	}}
	w, st, _ := newTestWorker(t, testCfg(), wa, nil)
	enqueue(t, st, "m1", "wa", "628111")

	w.process(ctx, wa, claim(t, st, "wa"))

	if r := getRow(t, st, "628111"); r.Status != "sent" || r.PID != "wamid_1" {
		t.Fatalf("pesan sudah terkirim harus tercatat sent walau ctx dibatalkan, dapat %+v", r)
	}
}

func TestFailureRecordedWhenShutdownDuringSend(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	wa := &fakeSender{send: func(context.Context, *store.Delivery) (string, error) {
		cancel()
		return "", context.Canceled
	}}
	w, st, _ := newTestWorker(t, testCfg(), wa, nil)
	enqueue(t, st, "m1", "wa", "628111")

	w.process(ctx, wa, claim(t, st, "wa"))

	// gagal sementara: kembali ke antrean, tidak tertahan di 'sending' sampai lock kedaluwarsa
	if r := getRow(t, st, "628111"); r.Status != "queued" {
		t.Fatalf("delivery harus dijadwalkan ulang, dapat %+v", r)
	}
}

// ---------------------------------------------------------------------------
// Bug 2: shutdown tidak boleh langsung memotong pengiriman yang sedang berjalan.

func TestInFlightSendFinishesWithinGrace(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var parts []int
	wa := &fakeSender{send: func(sc context.Context, d *store.Delivery) (string, error) {
		cancel() // shutdown di tengah kirim WA multi-bagian
		for i := 1; i <= 3; i++ {
			select {
			case <-sc.Done():
				return "", sc.Err()
			case <-time.After(30 * time.Millisecond): // upload bagian ke-i
			}
			d.OnPart(i)
			parts = append(parts, i)
		}
		return "wamid_2", nil
	}}
	w, st, _ := newTestWorker(t, testCfg(), wa, nil)
	enqueue(t, st, "m1", "wa", "628111")
	// lampiran supaya OnPart terpasang
	f, err := st.SaveFile(context.Background(), bytes.NewReader([]byte("isi")), "a.txt", "text/plain", "t", 1<<20, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.Exec(`INSERT INTO message_files(message_id,file_id,pos) VALUES('m1',?,0)`, f.ID); err != nil {
		t.Fatal(err)
	}

	w.process(ctx, wa, claim(t, st, "wa"))

	if len(parts) != 3 {
		t.Fatalf("semua bagian harus terkirim dalam masa tenggang, terkirim %v", parts)
	}
	if r := getRow(t, st, "628111"); r.Status != "sent" {
		t.Fatalf("status %+v", r)
	}
}

func TestInFlightSendCancelledAfterGrace(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	wa := &fakeSender{send: func(sc context.Context, d *store.Delivery) (string, error) {
		cancel()
		select {
		case <-sc.Done(): // WAHA macet: harus dihentikan setelah masa tenggang
			return "", sc.Err()
		case <-time.After(5 * time.Second):
			return "terlambat", nil
		}
	}}
	w, st, _ := newTestWorker(t, testCfg(), wa, nil)
	w.grace = 50 * time.Millisecond
	enqueue(t, st, "m1", "wa", "628111")

	start := time.Now()
	w.process(ctx, wa, claim(t, st, "wa"))
	if el := time.Since(start); el > time.Second {
		t.Fatalf("kirim harus dihentikan setelah masa tenggang, butuh %v", el)
	}
	if r := getRow(t, st, "628111"); r.Status != "queued" {
		t.Fatalf("status %+v", r)
	}
}

// ---------------------------------------------------------------------------
// Bug 3: kegagalan menyiapkan lampiran harus tunduk pada MAX_ATTEMPTS; file hilang = gagal permanen.

func attachBlob(t *testing.T, st *store.Store, msgID string) *store.File {
	t.Helper()
	f, err := st.SaveFile(context.Background(), bytes.NewReader([]byte("isi")), "a.pdf", "application/pdf", "t", 1<<20, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.Exec(`INSERT INTO message_files(message_id,file_id,pos) VALUES(?,?,0)`, msgID, f.ID); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestMissingBlobFailsWithoutSending(t *testing.T) {
	email := &fakeSender{}
	w, st, _ := newTestWorker(t, testCfg(), nil, email)
	enqueue(t, st, "m1", "email", "a@b.id")
	f := attachBlob(t, st, "m1")
	if err := os.Remove(st.BlobPath(f)); err != nil {
		t.Fatal(err)
	}

	w.process(context.Background(), email, claim(t, st, "email"))

	r := getRow(t, st, "a@b.id")
	if r.Status != "failed" || !strings.Contains(r.LastErr, "a.pdf") {
		t.Fatalf("lampiran hilang harus langsung failed dengan nama file di error, dapat %+v", r)
	}
	if n := email.count("a@b.id"); n != 0 {
		t.Fatalf("provider tidak boleh dipanggil, dipanggil %d kali", n)
	}
}

func TestAttachErrorRespectsMaxAttempts(t *testing.T) {
	email := &fakeSender{}
	cfg := testCfg()
	w, st, _ := newTestWorker(t, cfg, nil, email)
	enqueue(t, st, "m1", "email", "a@b.id")
	attachBlob(t, st, "m1")
	// percobaan terakhir (Claim menaikkan attempt_count menjadi MaxAttempts)
	st.DB.Exec(`UPDATE deliveries SET attempt_count=? WHERE id='a@b.id'`, cfg.MaxAttempts-1)
	// MessageFiles gagal terus (mis. skema rusak)
	if _, err := st.DB.Exec(`ALTER TABLE message_files RENAME TO message_files_x`); err != nil {
		t.Fatal(err)
	}

	w.process(context.Background(), email, claim(t, st, "email"))

	if r := getRow(t, st, "a@b.id"); r.Status != "failed" {
		t.Fatalf("setelah MAX_ATTEMPTS harus failed, bukan diantrekan ulang selamanya: %+v", r)
	}
}

// ---------------------------------------------------------------------------
// Bug 4: Backoff harus naik eksponensial, tidak pernah negatif/panic, dan berbatas atas.

func TestBackoff(t *testing.T) {
	for attempt, want := range map[int]time.Duration{0: 30 * time.Second, 1: 30 * time.Second, 2: time.Minute, 3: 2 * time.Minute, 5: 8 * time.Minute} {
		if got := Backoff(attempt); got < want || got > want+want/10 {
			t.Errorf("Backoff(%d) = %v, mau %v..+10%%", attempt, got, want)
		}
	}
	prev := time.Duration(0)
	for attempt := 1; attempt <= 200; attempt++ {
		var got time.Duration
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("Backoff(%d) panic: %v", attempt, r)
				}
			}()
			got = Backoff(attempt)
		}()
		if got <= 0 || got > maxBackoff+maxBackoff/10 {
			t.Fatalf("Backoff(%d) = %v di luar (0, maxBackoff+10%%]", attempt, got)
		}
		if got < prev*9/10 { // jitter boleh, turun drastis tidak
			t.Fatalf("Backoff(%d) = %v turun dari %v", attempt, got, prev)
		}
		prev = got
	}
}

// ---------------------------------------------------------------------------
// Bug 5: panic di provider tidak boleh mematikan service; delivery-nya dijadwalkan ulang/gagal.

func TestProviderPanicIsRecovered(t *testing.T) {
	wa := &fakeSender{send: func(context.Context, *store.Delivery) (string, error) {
		var m map[string]int
		m["x"]++ // panic: assignment to entry in nil map
		return "", nil
	}}
	cfg := testCfg()
	w, st, logs := newTestWorker(t, cfg, wa, nil)
	enqueue(t, st, "m1", "wa", "628111", "628222")

	w.process(context.Background(), wa, claim(t, st, "wa"))
	if r := getRow(t, st, "628111"); r.Status != "queued" || !strings.Contains(r.LastErr, "panic") {
		t.Fatalf("delivery yang memicu panic harus dijadwalkan ulang, dapat %+v", r)
	}
	if !strings.Contains(logs.String(), "nil map") {
		t.Fatalf("panic harus tercatat di log beserta penyebabnya:\n%s", logs)
	}

	// percobaan terakhir yang panic: failed, bukan berputar selamanya
	st.DB.Exec(`UPDATE deliveries SET attempt_count=? WHERE id='628222'`, cfg.MaxAttempts-1)
	w.process(context.Background(), wa, claim(t, st, "wa"))
	if r := getRow(t, st, "628222"); r.Status != "failed" {
		t.Fatalf("status %+v", r)
	}
}

func TestSuperviseRestartsAfterPanic(t *testing.T) {
	w, _, logs := newTestWorker(t, testCfg(), nil, nil)
	w.restartDelay = 10 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runs := 0
	done := make(chan struct{})
	go func() {
		w.supervise(ctx, "uji", func() {
			runs++
			if runs < 3 {
				panic("boom")
			}
			// berjalan normal sampai ctx selesai
			<-ctx.Done()
		})
		close(done)
	}()
	time.Sleep(200 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("supervise harus berhenti setelah ctx selesai")
	}
	if runs != 3 {
		t.Fatalf("goroutine harus dijalankan ulang setelah panic: dijalankan %d kali", runs)
	}
	if !strings.Contains(logs.String(), "boom") || !strings.Contains(logs.String(), "uji") {
		t.Fatalf("panic harus di-log dengan nama goroutine:\n%s", logs)
	}
}

// ---------------------------------------------------------------------------
// Bug 6: workingSessions — sesi WORKING & di bawah batas harian; error DB harus terlihat di log.

func TestWorkingSessions(t *testing.T) {
	ctx := context.Background()
	cfg := testCfg()
	cfg.WADailyLimit = 2
	w, st, _ := newTestWorker(t, cfg, nil, nil)
	w.sessions = map[string]string{"default": "WORKING", "sales": "WORKING", "hr": "SCAN_QR_CODE"}

	has := func(got []string, n string) bool {
		for _, g := range got {
			if g == n {
				return true
			}
		}
		return false
	}
	got := w.workingSessions(ctx)
	if !has(got, "default") || !has(got, "") || !has(got, "sales") || has(got, "hr") {
		t.Fatalf("awal: %v", got)
	}

	// 2 terkirim lewat sales hari ini → sales mencapai batas harian
	enqueue(t, st, "m1", "wa", "6281", "6282")
	st.DB.Exec(`UPDATE deliveries SET session='sales'`)
	for range 2 {
		d := claim(t, st, "wa")
		if err := st.MarkSent(ctx, d, "p"+d.ID); err != nil {
			t.Fatal(err)
		}
	}
	if got := w.workingSessions(ctx); has(got, "sales") || !has(got, "default") {
		t.Fatalf("sales sudah mencapai batas: %v", got)
	}
}

func TestWorkingSessionsLogsDBError(t *testing.T) {
	w, st, logs := newTestWorker(t, testCfg(), nil, nil)
	w.sessions = map[string]string{"default": "WORKING"}
	st.DB.Close()
	for range 3 {
		if got := w.workingSessions(context.Background()); len(got) != 0 {
			t.Fatalf("DB error: tidak ada sesi yang boleh dikirim, dapat %v", got)
		}
	}
	if n := strings.Count(logs.String(), "batas harian"); n != 1 {
		t.Fatalf("error DB harus di-log sekali (bukan diam, bukan tiap detik), muncul %d kali:\n%s", n, logs)
	}
}

// ---------------------------------------------------------------------------
// Bug 7: kegagalan mencatat status delivery harus terlihat di log.

func TestMarkErrorsAreLogged(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"failed", &provider.SendError{Permanent: true, Err: errors.New("nomor tidak terdaftar")}},
		{"retry", errors.New("timeout")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var st *store.Store
			wa := &fakeSender{send: func(context.Context, *store.Delivery) (string, error) {
				st.DB.Close() // DB putus tepat setelah provider menjawab
				return "", tc.err
			}}
			w, s, logs := newTestWorker(t, testCfg(), wa, nil)
			st = s
			enqueue(t, st, "m1", "wa", "628111")

			w.process(context.Background(), wa, claim(t, st, "wa"))

			if !strings.Contains(logs.String(), "gagal mencatat status delivery") {
				t.Fatalf("error pencatatan harus di-log:\n%s", logs)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Bug 8: sesi diperiksa paralel; log Warn hanya untuk perubahan status, bukan deteksi awal.

type fakeChecker struct {
	fakeSender
	delay time.Duration
	mu    sync.Mutex
	state map[string]string
}

func (f *fakeChecker) SessionStatus(ctx context.Context, n string) (string, error) {
	select {
	case <-time.After(f.delay):
	case <-ctx.Done():
		return "", ctx.Err()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.state[n]; ok {
		return s, nil
	}
	return "", errors.New("sesi tidak ada")
}

func TestCheckSessionsParallel(t *testing.T) {
	chk := &fakeChecker{delay: 200 * time.Millisecond, state: map[string]string{"default": "WORKING", "s1": "WORKING", "s2": "WORKING", "s3": "SCAN_QR_CODE"}}
	w, st, logs := newTestWorker(t, testCfg(), nil, nil)
	w.wa = chk
	enqueue(t, st, "m1", "wa", "6281", "6282", "6283", "6284")
	st.DB.Exec(`UPDATE deliveries SET session=CASE id WHEN '6281' THEN 's1' WHEN '6282' THEN 's2' WHEN '6283' THEN 's3' ELSE 's4' END`)

	start := time.Now()
	w.checkSessions(context.Background(), chk)
	if el := time.Since(start); el > 500*time.Millisecond {
		t.Fatalf("5 sesi @200ms harus diperiksa paralel, butuh %v", el)
	}
	want := map[string]string{"default": "WORKING", "s1": "WORKING", "s2": "WORKING", "s3": "SCAN_QR_CODE", "s4": "UNREACHABLE"}
	for n, s := range want {
		if w.sessions[n] != s {
			t.Errorf("sesi %s = %q, mau %q", n, w.sessions[n], s)
		}
	}
	if w.WAStatus() != "WORKING" {
		t.Errorf("WAStatus %q", w.WAStatus())
	}
	if strings.Contains(logs.String(), "level=WARN") {
		t.Fatalf("deteksi awal sesi bukan peringatan:\n%s", logs)
	}

	chk.mu.Lock()
	chk.state["s1"] = "FAILED"
	chk.mu.Unlock()
	w.checkSessions(context.Background(), chk)
	if n := strings.Count(logs.String(), "level=WARN"); n != 1 || !strings.Contains(logs.String(), "to=FAILED") {
		t.Fatalf("perubahan WORKING→FAILED harus satu Warn:\n%s", logs)
	}
}

// ---------------------------------------------------------------------------
// Catatan 2: masa tenggang shutdown diambil dari config (SHUTDOWN_GRACE_SEC).

func TestGraceFromConfig(t *testing.T) {
	cfg := testCfg()
	cfg.ShutdownGrace = 42 * time.Second
	w, _, _ := newTestWorker(t, cfg, nil, nil)
	if w.grace != 42*time.Second {
		t.Fatalf("grace %v, mau 42s", w.grace)
	}
}

// ---------------------------------------------------------------------------
// Catatan 3 (refactor loop): perilaku pembatas laju harus tetap sama.

// runUntil menjalankan Worker.Run sampai cond terpenuhi (atau timeout), lalu menghentikannya.
func runUntil(t *testing.T, w *Worker, timeout time.Duration, cond func() bool) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { w.Run(ctx); close(done) }()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			cancel()
			<-done
			t.Fatal("kondisi tidak tercapai sebelum timeout")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
}

func (f *fakeSender) span() (int, time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.at) == 0 {
		return 0, 0
	}
	return len(f.at), f.at[len(f.at)-1].Sub(f.at[0])
}

func TestEmailRateLimitSharedAcrossWorkers(t *testing.T) {
	cfg := testCfg()
	cfg.EmailRate, cfg.EmailWorkers = 10, 3 // 10/detik total, bukan per worker
	email := &fakeSender{}
	w, st, _ := newTestWorker(t, cfg, nil, email)
	enqueue(t, st, "m1", "email", "a1@x.id", "a2@x.id", "a3@x.id", "a4@x.id", "a5@x.id", "a6@x.id")

	runUntil(t, w, 5*time.Second, func() bool { n, _ := email.span(); return n == 6 })

	// 6 kiriman @10/detik: jarak pertama→terakhir ≥ 5 tick = 500ms (toleransi jitter ticker)
	if _, d := email.span(); d < 450*time.Millisecond {
		t.Fatalf("laju email harus dibatasi bersama (10/detik), 6 email terkirim dalam %v", d)
	}
}

func TestWAPaceBetweenMessages(t *testing.T) {
	cfg := testCfg()
	cfg.WAMinDelay, cfg.WAMaxDelay = 150*time.Millisecond, 150*time.Millisecond
	wa := &fakeChecker{state: map[string]string{"default": "WORKING"}}
	w, st, _ := newTestWorker(t, cfg, nil, nil)
	w.wa = wa
	enqueue(t, st, "m1", "wa", "6281", "6282", "6283")

	runUntil(t, w, 5*time.Second, func() bool { n, _ := wa.span(); return n == 3 })

	if _, d := wa.span(); d < 280*time.Millisecond {
		t.Fatalf("3 pesan WA dengan jeda 150ms harus berjarak ≥300ms, dapat %v", d)
	}
}
