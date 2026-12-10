package store

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"
)

func TestListFilterAndPurge(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	day := func(n int) string { return TS(time.Now().AddDate(0, 0, -n)) }
	// m-a (paling lama) … m-f (baru) menurut created_at
	mk := func(id, status, dstatus string, ageDays int) {
		c := day(ageDays)
		m := &Message{ID: id, Source: "api", Channels: []string{"wa"}, Body: "b", Format: "text", Status: status, CreatedAt: c}
		ds := []Delivery{{ID: "d" + id, MessageID: id, Channel: "wa", Address: "628", RenderedBody: "b", Status: dstatus, NextAttemptAt: c, CreatedAt: c}}
		if err := st.CreateMessage(ctx, m, ds); err != nil {
			t.Fatal(err)
		}
		st.DB.Exec(`UPDATE messages SET status=? WHERE id=?`, status, id)
		st.AddEvent(ctx, "d"+id, "sent", "x")
	}
	mk("m-a", "completed", "delivered", 10)
	mk("m-b", "partial", "failed", 9)
	mk("m-c", "cancelled", "cancelled", 8)
	mk("m-d", "processing", "queued", 8) // masih antre: tidak boleh dihapus walau tua
	mk("m-e", "completed", "read", 3)
	mk("m-f", "scheduled", "queued", 0)

	// lampiran pada pesan lama
	f, err := st.SaveFile(ctx, bytes.NewReader([]byte("isi lampiran")), "a.txt", "", "", 1<<20, "")
	if err != nil {
		t.Fatal(err)
	}
	st.DB.Exec(`INSERT INTO message_files(message_id,file_id,pos) VALUES('m-a',?,0)`, f.ID)
	st.DB.Exec(`UPDATE files SET created_at=? WHERE id=?`, day(10), f.ID)

	l, err := st.ListMessages(ctx, MessageFilter{Limit: 2})
	if err != nil || l.Total != 6 || len(l.Items) != 2 || l.Items[0].ID != "m-f" {
		t.Fatalf("halaman 1: %v %+v", err, l)
	}
	l, _ = st.ListMessages(ctx, MessageFilter{Limit: 2, Offset: 4})
	if len(l.Items) != 2 || l.Items[1].ID != "m-a" {
		t.Fatalf("halaman 3: %+v", l.Items)
	}
	l, _ = st.ListMessages(ctx, MessageFilter{Limit: 25, Statuses: []string{"completed", "partial"}})
	if l.Total != 3 || l.StatusCounts["completed"] != 2 || l.StatusCounts["scheduled"] != 1 {
		t.Fatalf("status: %+v", l)
	}
	l, _ = st.ListMessages(ctx, MessageFilter{Limit: 25, From: time.Now().AddDate(0, 0, -9).Add(-time.Hour), To: time.Now().AddDate(0, 0, -2)})
	if l.Total != 4 || l.StatusCounts["completed"] != 1 { // m-b, m-c, m-d, m-e
		t.Fatalf("rentang: %+v", l)
	}

	// retensi 7 hari: m-a, m-b, m-c terhapus; m-d (antre), m-e (baru), m-f tetap
	n, err := st.PurgeMessages(ctx, time.Now().AddDate(0, 0, -7), 2) // batch kecil: uji perulangan
	if err != nil || n != 3 {
		t.Fatalf("purge: %d %v", n, err)
	}
	l, _ = st.ListMessages(ctx, MessageFilter{Limit: 25})
	if l.Total != 3 {
		t.Fatalf("sisa: %+v", l.Items)
	}
	var dn, en, mf int
	st.DB.QueryRow(`SELECT COUNT(*) FROM deliveries`).Scan(&dn)
	st.DB.QueryRow(`SELECT COUNT(*) FROM delivery_events`).Scan(&en)
	st.DB.QueryRow(`SELECT COUNT(*) FROM message_files`).Scan(&mf)
	if dn != 3 || en != 3 || mf != 0 {
		t.Fatalf("deliveries=%d events=%d message_files=%d", dn, en, mf)
	}
	// lampiran yang kini yatim ikut dibersihkan
	if k, _ := st.PurgeFiles(ctx, 24*time.Hour); k != 1 {
		t.Fatalf("purge files: %d", k)
	}
	if _, err := os.Stat(st.BlobPath(f)); !os.IsNotExist(err) {
		t.Fatal("blob lampiran harus terhapus")
	}
}

func TestNewIDIsUUIDv4(t *testing.T) {
	re := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	seen := map[string]bool{}
	for i := 0; i < 1000; i++ {
		id := NewID()
		if !re.MatchString(id) || seen[id] {
			t.Fatalf("bukan UUID v4 unik: %q", id)
		}
		seen[id] = true
	}
}
