package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.DB.Close() })
	return st
}

func newMsg(t *testing.T, st *Store, id, callback string, ds ...Delivery) {
	t.Helper()
	now := Now()
	for i := range ds {
		ds[i].MessageID, ds[i].Status, ds[i].NextAttemptAt, ds[i].CreatedAt, ds[i].RenderedBody = id, "queued", now, now, "x"
	}
	m := &Message{ID: id, Source: "api", Channels: []string{"wa", "email"}, Body: "x", Format: "text", Status: "processing", CreatedAt: now, CallbackURL: callback}
	if err := st.CreateMessage(context.Background(), m, ds); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
}

func TestCallbacksEnqueued(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	newMsg(t, st, "m1", "https://klien.test/hook", Delivery{ID: "d1", Channel: "wa", Address: "628111", ContactID: "c1"})
	newMsg(t, st, "m2", "", Delivery{ID: "d2", Channel: "wa", Address: "628222"})

	for _, ch := range []string{"wa", "wa"} {
		d, _ := st.Claim(ctx, ch, time.Minute, nil)
		if d == nil {
			t.Fatal("claim")
		}
		if err := st.MarkSent(ctx, d, "wamid_"+d.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.Ack(ctx, "wamid_d1", "read", "{}"); err != nil {
		t.Fatal(err)
	}
	st.Ack(ctx, "wamid_d1", "delivered", "{}") // mundur: tidak ada event

	items, counts, total, err := st.ListCallbacks(ctx, "m1", "", 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	// delivery.sent, delivery.read, message.completed
	if total != 3 || counts["pending"] != 3 {
		t.Fatalf("callbacks: total=%d counts=%v", total, counts)
	}
	events := map[string]json.RawMessage{}
	for _, c := range items {
		events[c.Event] = c.Payload
	}
	var p map[string]any
	if err := json.Unmarshal(events["delivery.read"], &p); err != nil || p["status"] != "read" || p["delivery_id"] != "d1" || p["contact_id"] != "c1" || p["read_at"] == "" {
		t.Fatalf("payload read: %v %s", err, events["delivery.read"])
	}
	if err := json.Unmarshal(events["message.completed"], &p); err != nil || p["status"] != "completed" {
		t.Fatalf("payload message: %s", events["message.completed"])
	}
	if _, _, n, _ := st.ListCallbacks(ctx, "m2", "", 50, 0); n != 0 {
		t.Fatal("broadcast tanpa callback_url tidak boleh punya callback")
	}

	// claim → retry → gagal permanen → retry manual
	c, err := st.ClaimCallback(ctx, time.Minute)
	if err != nil || c == nil || c.AttemptCount != 1 || c.URL != "https://klien.test/hook" {
		t.Fatalf("claim callback: %v %+v", err, c)
	}
	// urutan per broadcast: selama callback pertama masih pending (sedang dikirim), event berikutnya tertahan
	if c2, err := st.ClaimCallback(ctx, time.Minute); err != nil || c2 != nil {
		t.Fatalf("callback berikutnya harus menunggu yang lebih awal: %v %+v", err, c2)
	}
	if err := st.MarkCallbackRetry(ctx, c.ID, 500, "HTTP 500", time.Now(), true); err != nil {
		t.Fatal(err)
	}
	if n, _ := st.RetryCallbacks(ctx, "m1"); n != 1 {
		t.Fatalf("retry callbacks: %d", n)
	}
	var order []string
	for {
		c, _ := st.ClaimCallback(ctx, time.Minute)
		if c == nil {
			break
		}
		order = append(order, c.Event)
		_ = st.MarkCallbackDone(ctx, c.ID, 204)
	}
	if strings.Join(order, ",") != "delivery.sent,message.completed,delivery.read" { // urutan dibuat
		t.Fatalf("urutan callback: %v", order)
	}
	if _, counts, _, _ := st.ListCallbacks(ctx, "m1", "", 50, 0); counts["done"] != 3 {
		t.Fatalf("semua callback harus done: %v", counts)
	}

	// retensi broadcast ikut menghapus callback
	if n, err := st.PurgeMessages(ctx, time.Now().Add(time.Hour), 10); err != nil || n != 2 {
		t.Fatalf("purge: %d %v", n, err)
	}
	var left int
	st.DB.QueryRow(`SELECT COUNT(*) FROM callbacks`).Scan(&left)
	if left != 0 {
		t.Fatalf("callback tersisa %d", left)
	}
}

func TestBounce(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	newMsg(t, st, "m1", "https://klien.test/hook",
		Delivery{ID: "e1", Channel: "email", Address: "salah@contoh.id"},
		Delivery{ID: "e2", Channel: "email", Address: "penuh@contoh.id"})
	newMsg(t, st, "m2", "", Delivery{ID: "e3", Channel: "email", Address: "salah@contoh.id"})

	byAddr := map[string]*Delivery{}
	for i := 0; i < 2; i++ {
		x, _ := st.Claim(ctx, "email", time.Minute, nil)
		if x == nil || x.MessageID != "m1" {
			t.Fatalf("claim %d: %+v", i, x)
		}
		id := map[string]string{"salah@contoh.id": "<abc@sender.test>", "penuh@contoh.id": "<def@sender.test>"}[x.Address]
		if err := st.MarkSent(ctx, x, id); err != nil {
			t.Fatal(err)
		}
		byAddr[x.Address] = x
	}
	d, d2 := byAddr["salah@contoh.id"], byAddr["penuh@contoh.id"]

	// hard bounce lewat Message-ID → failed + opt-out + delivery antre lain ke alamat itu dilewati
	res, err := st.RecordBounce(ctx, Bounce{MessageID: "abc@sender.test", Kind: "hard", Reason: "5.1.1 user unknown"})
	if err != nil || res.DeliveryID != d.ID || !res.Suppressed || res.Address != d.Address {
		t.Fatalf("hard bounce: %v %+v", err, res)
	}
	// hard bounce menjadi failed → delivery.failed juga dikirim (selain delivery.bounced)
	cbs, _, _, _ := st.ListCallbacks(ctx, "m1", "", 50, 0)
	ev := map[string]int{}
	for _, c := range cbs {
		if c.DeliveryID == d.ID {
			ev[c.Event]++
		}
	}
	if ev["delivery.failed"] != 1 || ev["delivery.bounced"] != 1 {
		t.Fatalf("event hard bounce: %v", ev)
	}
	// soft bounce lewat alamat: status tetap sent
	if res, err := st.RecordBounce(ctx, Bounce{Address: d2.Address, Kind: "soft"}); err != nil || res.DeliveryID != d2.ID || res.Suppressed {
		t.Fatalf("soft bounce: %v %+v", err, res)
	}
	got := map[string]Delivery{}
	for _, mid := range []string{"m1", "m2"} {
		ds, _, _ := st.ListDeliveries(ctx, mid, "", "", 10, 0)
		for _, x := range ds {
			got[x.ID] = x
		}
	}
	if x := got[d.ID]; x.Status != "failed" || x.Bounce != "hard" || x.BouncedAt == "" {
		t.Fatalf("hard: %+v", x)
	}
	if x := got[d2.ID]; x.Status != "sent" || x.Bounce != "soft" {
		t.Fatalf("soft: %+v", x)
	}
	if x := got["e3"]; x.Status != "skipped" || x.LastError != "opted_out" {
		t.Fatalf("antrean ke alamat bounce harus dilewati: %+v", x)
	}
	if !st.OptedOut(ctx, "email", "salah@contoh.id") || st.OptedOut(ctx, "email", "penuh@contoh.id") {
		t.Fatal("hanya hard bounce yang opt-out")
	}
	items, _, _ := st.ListOptOuts(ctx, "email", OptOutBounce, "", 10, 0)
	if len(items) != 1 || items[0].Address != "salah@contoh.id" {
		t.Fatalf("opt-out bounce: %+v", items)
	}
	if m, _ := st.GetMessage(ctx, "m1"); m.Status != "partial" {
		t.Fatalf("broadcast dengan hard bounce = partial, dapat %s", m.Status)
	}
	if err := st.RemoveOptOut(ctx, "email", "salah@contoh.id"); err != nil || st.OptedOut(ctx, "email", "salah@contoh.id") {
		t.Fatalf("hapus opt-out: %v", err)
	}
	// alamat dengan >1 email terkirim dalam 30 hari dan tanpa Message-ID: ambigu → hanya opt-out
	newMsg(t, st, "m3", "", Delivery{ID: "e4", Channel: "email", Address: "dua@contoh.id"})
	newMsg(t, st, "m4", "", Delivery{ID: "e5", Channel: "email", Address: "dua@contoh.id"})
	for i := 0; i < 2; i++ {
		x, _ := st.Claim(ctx, "email", time.Minute, nil)
		if x == nil || x.Address != "dua@contoh.id" {
			t.Fatalf("claim dua %d: %+v", i, x)
		}
		if err := st.MarkSent(ctx, x, ""); err != nil {
			t.Fatal(err)
		}
	}
	if res, err := st.RecordBounce(ctx, Bounce{Address: "dua@contoh.id", Kind: "hard"}); err != nil || res.DeliveryID != "" || !res.Suppressed {
		t.Fatalf("bounce ambigu: %v %+v", err, res)
	}
	for _, mid := range []string{"m3", "m4"} {
		if ds, _, _ := st.ListDeliveries(ctx, mid, "", "", 10, 0); len(ds) != 1 || ds[0].Status != "sent" || ds[0].Bounce != "" {
			t.Fatalf("bounce ambigu tidak boleh mengubah delivery %s: %+v", mid, ds)
		}
	}
	// alamat tak dikenal: tetap disuppress walau delivery-nya tidak ada
	if res, err := st.RecordBounce(ctx, Bounce{Address: "lain@contoh.id"}); err != nil || res.DeliveryID != "" || !res.Suppressed {
		t.Fatalf("bounce tanpa delivery: %v %+v", err, res)
	}
}

func TestContactsImportAndFilter(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	c := &Contact{Name: "Budi", Phone: "628111", Email: "budi@contoh.id", Vars: map[string]string{"kota": "Bandung"}, Tags: []string{"pelanggan", "vip"}}
	if err := st.CreateContact(ctx, c); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateContact(ctx, &Contact{Name: "Dobel", Phone: "628111"}); err != ErrContactDuplicate {
		t.Fatalf("nomor ganda: %v", err)
	}
	res, err := st.ImportContacts(ctx, []ImportRow{
		{Line: 2, Name: "Budi S", Email: "budi@contoh.id", Vars: map[string]string{"order": "INV-1"}, Tags: []string{"impor"}},
		{Line: 3, Name: "Sari", Phone: "628222", Tags: []string{"pelanggan"}},
		{Line: 4, Phone: "628222", Email: "budi@contoh.id"}, // nomor milik Sari, email milik Budi
	}, "test")
	if err != nil || res.Created != 1 || res.Updated != 1 || len(res.Errors) != 1 || res.Errors[0].Line != 4 {
		t.Fatalf("impor: %v %+v", err, res)
	}
	got, _ := st.GetContact(ctx, c.ID)
	if got.Name != "Budi S" || got.Phone != "628111" || got.Vars["kota"] != "Bandung" || got.Vars["order"] != "INV-1" || len(got.Tags) != 3 {
		t.Fatalf("upsert: %+v", got)
	}
	if cs, total, _ := st.ListContacts(ctx, ContactFilter{Tags: []string{"pelanggan"}}); total != 2 || len(cs) != 2 {
		t.Fatalf("tag any: %d", total)
	}
	if _, total, _ := st.ListContacts(ctx, ContactFilter{Tags: []string{"pelanggan", "vip"}, Match: "all"}); total != 1 {
		t.Fatalf("tag all: %d", total)
	}
	if _, total, _ := st.ListContacts(ctx, ContactFilter{Q: "sar"}); total != 1 {
		t.Fatalf("cari: %d", total)
	}
	if n, _ := st.TagContacts(ctx, []string{c.ID, "tidak-ada"}, []string{"baru"}, []string{"vip"}); n != 1 {
		t.Fatalf("tag massal: %d", n)
	}
	tags, _ := st.ContactTags(ctx)
	want := map[string]int{"baru": 1, "impor": 1, "pelanggan": 2}
	if len(tags) != len(want) {
		t.Fatalf("tags: %+v", tags)
	}
	for _, tc := range tags {
		if want[tc.Tag] != tc.Count {
			t.Fatalf("tags: %+v", tags)
		}
	}
	if n, _ := st.DeleteContacts(ctx, []string{c.ID}); n != 1 {
		t.Fatal("hapus")
	}
	var orphan int
	st.DB.QueryRow(`SELECT COUNT(*) FROM contact_tags WHERE contact_id=?`, c.ID).Scan(&orphan)
	if orphan != 0 {
		t.Fatal("tag kontak terhapus harus ikut terhapus")
	}
	if tg, ok := NormalizeTag("  Pelanggan   VIP "); !ok || tg != "pelanggan vip" {
		t.Fatalf("normalize tag: %q %v", tg, ok)
	}
	if _, ok := NormalizeTag("<script>"); ok {
		t.Fatal("tag tidak valid harus ditolak")
	}
}

func TestAuditLog(t *testing.T) {
	ctx := context.Background()
	st := openTest(t)
	_ = st.Audit(ctx, "admin", "ui", "apikey.create", "crm", map[string]string{"id": "k1"}, "10.0.0.1")
	_ = st.Audit(ctx, "crm", "api", "message.create", "m1", nil, "")
	_ = st.Audit(ctx, "admin", "ui", "apikey.revoke", "crm", nil, "")
	items, total, err := st.ListAudit(ctx, AuditFilter{Action: "apikey.", Limit: 10})
	if err != nil || total != 2 || items[0].Action != "apikey.revoke" || items[1].IP != "10.0.0.1" || string(items[1].Detail) != `{"id":"k1"}` {
		t.Fatalf("audit prefiks: %v %d %+v", err, total, items)
	}
	if _, total, _ := st.ListAudit(ctx, AuditFilter{Source: "api", Limit: 10}); total != 1 {
		t.Fatalf("filter source: %d", total)
	}
	if _, total, _ := st.ListAudit(ctx, AuditFilter{Q: "k1", Limit: 10}); total != 1 {
		t.Fatalf("cari detail: %d", total)
	}
	if acts, _ := st.AuditActions(ctx); len(acts) != 3 {
		t.Fatalf("actions: %v", acts)
	}
	if n, _ := st.PurgeAudit(ctx, time.Now().Add(time.Hour)); n != 3 {
		t.Fatalf("purge audit: %d", n)
	}
}
