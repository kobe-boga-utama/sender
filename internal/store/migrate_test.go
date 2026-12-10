package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"regexp"
	"testing"
)

func TestMigrateIdempotent(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "m.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, st.DB); err != nil { // jalankan ulang: tidak boleh error
		t.Fatal(err)
	}
	ms, _ := loadMigrations()
	var n int
	st.DB.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&n)
	if n != len(ms) {
		t.Fatalf("schema_migrations=%d, migrasi=%d", n, len(ms))
	}
}

func TestMigrateBaselinesLegacyDB(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "legacy.db"))
	if err != nil {
		t.Fatal(err)
	}
	ms, _ := loadMigrations()
	if _, err := db.Exec(ms[0].SQL); err != nil { // tabel sudah ada tanpa schema_migrations
		t.Fatal(err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
}

func TestReset(t *testing.T) {
	ctx := context.Background()
	st, _ := Open(filepath.Join(t.TempDir(), "r.db"))
	now := Now()
	m := &Message{ID: "m1", Source: "api", Channels: []string{"wa"}, Body: "b", Format: "text", Status: "processing", CreatedAt: now}
	ds := []Delivery{{ID: "d1", MessageID: "m1", Channel: "wa", Address: "628111", RenderedBody: "b", Status: "queued", NextAttemptAt: now, CreatedAt: now}}
	if err := st.CreateMessage(ctx, m, ds); err != nil {
		t.Fatal(err)
	}
	st.AddEvent(ctx, "d1", "sent", "x")
	key, _, _ := st.CreateAPIKey(ctx, "k")
	if n, err := st.Reset(ctx); err != nil || n != 1 {
		t.Fatalf("reset: %d %v", n, err)
	}
	for _, tbl := range []string{"messages", "deliveries", "delivery_events"} {
		var c int
		st.DB.QueryRow(`SELECT COUNT(*) FROM ` + tbl).Scan(&c)
		if c != 0 {
			t.Fatalf("%s masih berisi %d baris", tbl, c)
		}
	}
	if name, _ := st.APIKeyName(ctx, key); name != "k" {
		t.Fatal("api key harus dipertahankan")
	}
}

func TestAPIKeyLifecycle(t *testing.T) {
	ctx := context.Background()
	st, _ := Open(filepath.Join(t.TempDir(), "k.db"))
	key, k, err := st.CreateAPIKey(ctx, "crm")
	if err != nil || k.Prefix != key[:11] {
		t.Fatalf("create: %v %+v", err, k)
	}
	if _, _, err := st.CreateAPIKey(ctx, "crm"); err != ErrKeyNameTaken {
		t.Fatalf("nama aktif duplikat harus ditolak, dapat %v", err)
	}
	if n, ok := st.APIKeyName(ctx, key); !ok || n != "crm" {
		t.Fatal("key aktif harus valid")
	}
	if ks, _ := st.ListAPIKeys(ctx); len(ks) != 1 || ks[0].LastUsedAt == "" {
		t.Fatalf("list/last_used: %+v", ks)
	}
	if _, err := st.RevokeAPIKey(ctx, "crm"); err != nil {
		t.Fatal(err)
	}
	if _, ok := st.APIKeyName(ctx, key); ok {
		t.Fatal("key yang dicabut harus ditolak")
	}
	if _, err := st.RevokeAPIKey(ctx, "crm"); err != ErrNotFound {
		t.Fatal("revoke kedua harus not found")
	}
	if _, _, err := st.CreateAPIKey(ctx, "crm"); err != nil { // nama boleh dipakai ulang setelah dicabut
		t.Fatal(err)
	}
	var rows int
	st.DB.QueryRow(`SELECT COUNT(*) FROM api_keys`).Scan(&rows)
	if ks, _ := st.ListAPIKeys(ctx); len(ks) != 1 || rows != 1 {
		t.Fatalf("key yang dicabut harus terhapus: list=%d rows=%d", len(ks), rows)
	}
}

func TestEnsureFirstAPIKey(t *testing.T) {
	ctx := context.Background()
	st, _ := Open(filepath.Join(t.TempDir(), "f.db"))
	key, ok, err := st.EnsureFirstAPIKey(ctx)
	if err != nil || !ok || key == "" {
		t.Fatalf("key pertama harus dibuat: %v %v", ok, err)
	}
	st.RevokeAPIKey(ctx, "default")
	if _, ok, _ := st.EnsureFirstAPIKey(ctx); ok {
		t.Fatal("key default tidak boleh dibuat ulang setelah dicabut")
	}
	if ks, _ := st.ListAPIKeys(ctx); len(ks) != 0 {
		t.Fatalf("harus kosong: %d", len(ks))
	}
}

func TestAPIKeyReveal(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "rv.db")
	st, _ := Open(path)
	_, legacy, _ := st.CreateAPIKey(ctx, "legacy") // tanpa secret: tidak tersimpan
	st.SetKeySecret("s1")
	key, k, _ := st.CreateAPIKey(ctx, "new")
	if got, err := st.RevealAPIKey(ctx, k.ID); err != nil || got != key {
		t.Fatalf("reveal: %q %v", got, err)
	}
	if _, err := st.RevealAPIKey(ctx, legacy.ID); err != ErrKeyNotStored {
		t.Fatalf("key lama harus ErrKeyNotStored, dapat %v", err)
	}
	st.SetKeySecret("s2") // secret berubah
	if _, err := st.RevealAPIKey(ctx, k.ID); err != ErrKeyNotStored {
		t.Fatalf("secret salah harus ErrKeyNotStored, dapat %v", err)
	}
	st.RevokeAPIKey(ctx, k.ID)
	if _, err := st.RevealAPIKey(ctx, k.ID); err != ErrNotFound {
		t.Fatal("key dicabut tidak boleh bisa disalin")
	}
}

// Database lama berisi id ULID: migrasi 0011 mengubahnya ke UUID v4 dan menjaga semua referensi.
func TestMigrateULIDToUUID(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "u.db")+"?_pragma=foreign_keys(1)&_txlock=immediate")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	ms, _ := loadMigrations()
	if _, err := db.Exec(`CREATE TABLE schema_migrations (version TEXT PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for _, m := range ms {
		if m.Version >= "0011" {
			break
		}
		if _, err := db.Exec(m.SQL); err != nil {
			t.Fatal(m.Version, err)
		}
		db.Exec(`INSERT INTO schema_migrations VALUES(?, 'x')`, m.Version)
	}
	const (
		mid  = "01KTESTMESSAGE0000000000AA"
		did  = "01KTESTDELIVERY000000000AA"
		eid  = "01KTESTEVENT00000000000AAA"
		fid  = "01KTESTFILE000000000000AAA"
		tid  = "01KTESTTEMPLATE0000000AAAA"
		kid  = "01KTESTAPIKEY00000000000AA"
		uid  = "01KTESTUPLOADDONE00000AAAA"
		uidp = "01KTESTUPLOADPARTIAL00AAAA" // belum selesai: tetap
		keep = "already-a-custom-id"
	)
	for _, q := range []string{
		`INSERT INTO templates(id,name,body,created_at,updated_at) VALUES('` + tid + `','t','b','x','x')`,
		`INSERT INTO messages(id,source,channels,template_id,status,created_at) VALUES('` + mid + `','api','["wa"]','` + tid + `','processing','x')`,
		`INSERT INTO messages(id,source,channels,status,created_at) VALUES('` + keep + `','api','["wa"]','completed','x')`,
		`INSERT INTO deliveries(id,message_id,channel,address,rendered_body,status,created_at) VALUES('` + did + `','` + mid + `','wa','628','b','queued','x')`,
		`INSERT INTO delivery_events(id,delivery_id,kind,created_at) VALUES('` + eid + `','` + did + `','sent','x')`,
		`INSERT INTO files(id,name,mime,size,sha256,created_at) VALUES('` + fid + `','a.txt','text/plain',1,'abc','x')`,
		`INSERT INTO message_files(message_id,file_id,pos) VALUES('` + mid + `','` + fid + `',0)`,
		`INSERT INTO api_keys(id,name,key_hash,created_at) VALUES('` + kid + `','k','h','x')`,
		`INSERT INTO uploads(id,name,size,file_id,created_at,updated_at) VALUES('` + uid + `','a',1,'` + fid + `','x','x')`,
		`INSERT INTO uploads(id,name,size,created_at,updated_at) VALUES('` + uidp + `','b',1,'x','x')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}

	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	re := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	one := func(q string) string {
		var s string
		if err := db.QueryRow(q).Scan(&s); err != nil {
			t.Fatal(q, err)
		}
		return s
	}
	newMid := one(`SELECT id FROM messages WHERE source='api' AND status='processing'`)
	newDid := one(`SELECT id FROM deliveries`)
	newFid := one(`SELECT id FROM files`)
	newTid := one(`SELECT id FROM templates`)
	for name, id := range map[string]string{"message": newMid, "delivery": newDid, "file": newFid, "template": newTid,
		"event": one(`SELECT id FROM delivery_events`), "apikey": one(`SELECT id FROM api_keys`),
		"upload": one(`SELECT id FROM uploads WHERE file_id IS NOT NULL`)} {
		if !re.MatchString(id) {
			t.Errorf("%s: %q bukan UUID v4", name, id)
		}
	}
	// referensi mengikuti
	checks := map[string]string{
		`SELECT message_id FROM deliveries`:                          newMid,
		`SELECT delivery_id FROM delivery_events`:                    newDid,
		`SELECT message_id FROM message_files`:                       newMid,
		`SELECT file_id FROM message_files`:                          newFid,
		`SELECT file_id FROM uploads WHERE file_id IS NOT NULL`:      newFid,
		`SELECT template_id FROM messages WHERE id='` + newMid + `'`: newTid,
	}
	for q, want := range checks {
		if got := one(q); got != want {
			t.Errorf("%s = %q, mau %q", q, got, want)
		}
	}
	// yang bukan ULID / belum selesai tidak disentuh
	if one(`SELECT id FROM messages WHERE status='completed'`) != keep {
		t.Error("id non-ULID tidak boleh berubah")
	}
	if one(`SELECT id FROM uploads WHERE file_id IS NULL`) != uidp {
		t.Error("upload yang belum selesai tidak boleh berubah")
	}
	rows, _ := db.Query(`PRAGMA foreign_key_check`)
	if rows.Next() {
		t.Error("foreign key tidak konsisten setelah migrasi")
	}
	rows.Close()
}
