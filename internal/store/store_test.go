package store

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOutboxFlow(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	now := Now()
	m := &Message{ID: "m1", Source: "api", Channels: []string{"wa"}, Body: "b", Format: "text", Status: "processing", CreatedAt: now}
	ds := []Delivery{{ID: "d1", MessageID: "m1", Channel: "wa", Address: "628111", RenderedBody: "b", Status: "queued", NextAttemptAt: now, CreatedAt: now}}
	if err := st.CreateMessage(ctx, m, ds); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	d, err := st.Claim(ctx, "wa", time.Minute, nil)
	if err != nil || d == nil || d.AttemptCount != 1 {
		t.Fatalf("claim: %v %+v", err, d)
	}
	if again, _ := st.Claim(ctx, "wa", time.Minute, nil); again != nil {
		t.Fatal("delivery yang sedang diklaim tidak boleh diklaim dua kali")
	}
	if err := st.MarkSent(ctx, d, "wamid_ABC"); err != nil {
		t.Fatal(err)
	}
	// ack dengan id panjang ala WAHA, lalu ack mundur harus diabaikan
	if ok, err := st.Ack(ctx, "true_628111@c.us_ABC", "read", "{}"); err != nil || !ok {
		t.Fatalf("ack read: %v %v", ok, err)
	}
	st.Ack(ctx, "wamid_ABC", "delivered", "{}")
	got, _, _ := st.ListDeliveries(ctx, "m1", "", "", 10, 0)
	if got[0].Status != "read" || got[0].DeliveredAt == "" {
		t.Fatalf("status %+v", got[0])
	}
	msg, _ := st.GetMessage(ctx, "m1")
	if msg.Status != "completed" {
		t.Fatalf("message status %s", msg.Status)
	}
}

func TestExpiredLockReclaimed(t *testing.T) {
	ctx := context.Background()
	st, _ := Open(filepath.Join(t.TempDir(), "t.db"))
	now := Now()
	st.CreateMessage(ctx, &Message{ID: "m", Source: "api", Channels: []string{"email"}, Format: "text", Status: "processing", CreatedAt: now},
		[]Delivery{{ID: "d", MessageID: "m", Channel: "email", Address: "a@b.id", RenderedBody: "x", Status: "queued", NextAttemptAt: now, CreatedAt: now}})
	time.Sleep(2 * time.Millisecond)
	if d, _ := st.Claim(ctx, "email", time.Millisecond, nil); d == nil {
		t.Fatal("claim awal")
	}
	time.Sleep(5 * time.Millisecond)
	if d, _ := st.Claim(ctx, "email", time.Minute, nil); d == nil || d.AttemptCount != 2 {
		t.Fatalf("klaim kedaluwarsa harus bisa diambil ulang: %+v", d)
	}
}

func TestClaimBySession(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	now := Now()
	m := &Message{ID: "m1", Source: "api", Channels: []string{"wa"}, Body: "b", Format: "text", Status: "processing", CreatedAt: now}
	ds := []Delivery{
		{ID: "d1", MessageID: "m1", Channel: "wa", Address: "628111", Session: "hr", RenderedBody: "b", Status: "queued", NextAttemptAt: now, CreatedAt: now},
		{ID: "d2", MessageID: "m1", Channel: "wa", Address: "628222", Session: "sales", RenderedBody: "b", Status: "queued", NextAttemptAt: now, CreatedAt: now},
	}
	if err := st.CreateMessage(ctx, m, ds); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	if d, _ := st.Claim(ctx, "wa", time.Minute, []string{}); d != nil {
		t.Fatal("tanpa sesi aktif tidak boleh ada klaim")
	}
	d, err := st.Claim(ctx, "wa", time.Minute, []string{"sales"})
	if err != nil || d == nil || d.ID != "d2" || d.Session != "sales" {
		t.Fatalf("claim sales: %v %+v", err, d)
	}
	if d, _ := st.Claim(ctx, "wa", time.Minute, []string{"sales"}); d != nil {
		t.Fatal("d1 milik sesi hr")
	}
	if p, _ := st.PendingSessions(ctx); len(p) != 2 {
		t.Fatalf("pending %v", p)
	}
}

func TestSentBySession(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	now := Now()
	m := &Message{ID: "m1", Source: "api", Channels: []string{"wa"}, Body: "b", Format: "text", Status: "processing", CreatedAt: now}
	var ds []Delivery
	for i, s := range []string{"hr", "hr", "sales"} {
		ds = append(ds, Delivery{ID: "d" + string(rune('1'+i)), MessageID: "m1", Channel: "wa", Address: "62811" + string(rune('1'+i)), Session: s, RenderedBody: "b", Status: "queued", NextAttemptAt: now, CreatedAt: now})
	}
	if err := st.CreateMessage(ctx, m, ds); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	for range ds {
		d, _ := st.Claim(ctx, "wa", time.Minute, nil)
		if err := st.MarkSent(ctx, d, "p"+d.ID); err != nil {
			t.Fatal(err)
		}
	}
	got, err := st.SentBySession(ctx, "wa", time.Now().Add(-time.Hour))
	if err != nil || got["hr"] != 2 || got["sales"] != 1 {
		t.Fatalf("got %v %v", got, err)
	}
}

// ack di grup memakai id "true_<grup>@g.us_<msgid>_<pengirim>": segmen terakhir sama untuk semua pesan
// dari akun itu, jadi tidak boleh dipakai untuk mencocokkan delivery lain.
func TestAckGroupMessageIDs(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	now := Now()
	m := &Message{ID: "m1", Source: "api", Channels: []string{"wa"}, Body: "b", Format: "text", Status: "processing", CreatedAt: now}
	ds := []Delivery{
		{ID: "d1", MessageID: "m1", Channel: "wa", Address: "120363000000000001@g.us", RenderedBody: "b", Status: "queued", NextAttemptAt: now, CreatedAt: now},
		{ID: "d2", MessageID: "m1", Channel: "wa", Address: "120363000000000002@g.us", RenderedBody: "b", Status: "queued", NextAttemptAt: now, CreatedAt: now},
	}
	if err := st.CreateMessage(ctx, m, ds); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	d1, _ := st.Claim(ctx, "wa", time.Minute, nil)
	d2, _ := st.Claim(ctx, "wa", time.Minute, nil)
	if d1 == nil || d2 == nil {
		t.Fatal("claim")
	}
	st.MarkSent(ctx, d1, "true_120363000000000001@g.us_AAA_628999@c.us")
	st.MarkSent(ctx, d2, "CCC")

	if ok, _ := st.Ack(ctx, "true_120363000000000009@g.us_BBB_628999@c.us", "read", "{}"); ok {
		t.Fatal("ack pesan lain dari akun yang sama tidak boleh cocok")
	}
	if ok, _ := st.Ack(ctx, "true_120363000000000002@g.us_CCC_628999@c.us", "delivered", "{}"); !ok {
		t.Fatal("id pendek harus cocok dengan id panjang grup")
	}
	if ok, _ := st.Ack(ctx, "AAA", "delivered", "{}"); !ok {
		t.Fatal("id pendek harus cocok dengan id panjang yang tersimpan")
	}
	got, _, _ := st.ListDeliveries(ctx, "m1", "", "", 10, 0)
	for _, d := range got {
		if d.Status != "delivered" {
			t.Fatalf("status %s: %s", d.ID, d.Status)
		}
	}
	if ackShortID("wamid_ABC") != "ABC" || ackShortID("true_628111@c.us_ABC") != "ABC" {
		t.Fatal("ackShortID")
	}
}

// SentBySession dipanggil worker WA di setiap putaran: harus memakai index, bukan memindai semua delivery.
func TestSentBySessionUsesIndex(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.DB.Close()
	rows, err := st.DB.Query(`EXPLAIN QUERY PLAN SELECT session, COUNT(*) FROM deliveries WHERE channel=? AND sent_at>=? GROUP BY session`, "wa", Now())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	plan := ""
	for rows.Next() {
		cols, _ := rows.Columns()
		vals := make([]any, len(cols))
		for i := range vals {
			vals[i] = new(any)
		}
		if err := rows.Scan(vals...); err != nil {
			t.Fatal(err)
		}
		plan += fmt.Sprint(*vals[len(vals)-1].(*any)) + "\n"
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan, "idx_deliveries_sent") {
		t.Fatalf("query harus memakai idx_deliveries_sent, plan:\n%s", plan)
	}
}

func TestAckShortID(t *testing.T) {
	for in, want := range map[string]string{
		"wamid_ABC": "ABC", "true_628111@c.us_ABC": "ABC", "a_b_c": "c",
		"ABC": "ABC", "x@c.us": "x@c.us", "akhir_": "",
	} {
		if got := ackShortID(in); got != want {
			t.Errorf("ackShortID(%q) = %q, mau %q", in, got, want)
		}
	}
}
