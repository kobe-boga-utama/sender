package api

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sender/internal/config"
	"sender/internal/provider"
	"sender/internal/store"
)

func fileServer(t *testing.T) (*httptest.Server, *store.Store, string) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.DB.Close() })
	key, _, _ := st.CreateAPIKey(t.Context(), "test")
	cfg := config.Config{MaxRecipient: 100, APIRateLimit: 1000, CountryCode: "62", SessionSecret: "s",
		FileMaxBytes: 1 << 20, MaxAttachments: 3, WAMaxFileBytes: 600 << 10, EmailMaxAttBytes: 700 << 10, FileTTL: time.Hour}
	srv := httptest.NewServer(New(cfg, st, nil, nil, nil, nil, slog.New(slog.DiscardHandler)).Handler())
	t.Cleanup(srv.Close)
	return srv, st, key
}

func upload(t *testing.T, srv *httptest.Server, key, name string, data []byte) (int, map[string]any) {
	t.Helper()
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	_ = mw.WriteField("note", "abaikan")
	fw, _ := mw.CreateFormFile("file", name)
	fw.Write(data)
	mw.Close()
	req, _ := http.NewRequest("POST", srv.URL+"/api/v1/files", &b)
	req.Header.Set("X-Api-Key", key)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func TestFileFlow(t *testing.T) {
	srv, st, key := fileServer(t)

	// multipart
	pdf := append([]byte("%PDF-1.4\n"), bytes.Repeat([]byte("x"), 500<<10)...)
	code, f := upload(t, srv, key, "Laporan Q4.pdf", pdf)
	if code != 201 || f["mime"] != "application/pdf" || f["name"] != "Laporan Q4.pdf" || int(f["size"].(float64)) != len(pdf) {
		t.Fatalf("upload: %d %v", code, f)
	}
	id := f["id"].(string)

	// body mentah
	req, _ := http.NewRequest("POST", srv.URL+"/api/v1/files?name=foto.png", bytes.NewReader([]byte("\x89PNG\r\n\x1a\nabc")))
	req.Header.Set("X-Api-Key", key)
	res, _ := http.DefaultClient.Do(req)
	var img map[string]any
	_ = json.NewDecoder(res.Body).Decode(&img)
	res.Body.Close()
	if res.StatusCode != 201 || img["mime"] != "image/png" {
		t.Fatalf("raw upload: %d %v", res.StatusCode, img)
	}

	// terlalu besar → 413, tidak ada sisa di tmp
	if code, out := upload(t, srv, key, "besar.bin", make([]byte, 2<<20)); code != 413 {
		t.Fatalf("besar: %d %v", code, out)
	}

	// isi sama → blob dipakai bersama
	_, f2 := upload(t, srv, key, "salinan.pdf", pdf)
	if f2["sha256"] != f["sha256"] || f2["id"] == id {
		t.Fatalf("dedupe: %v", f2)
	}

	// unduh dengan Range
	req, _ = http.NewRequest("GET", srv.URL+"/api/v1/files/"+id+"/content", nil)
	req.Header.Set("X-Api-Key", key)
	req.Header.Set("Range", "bytes=0-7")
	res, _ = http.DefaultClient.Do(req)
	part, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 206 || string(part) != "%PDF-1.4" || !strings.Contains(res.Header.Get("Content-Disposition"), "Laporan%20Q4.pdf") {
		t.Fatalf("range: %d %q %s", res.StatusCode, part, res.Header.Get("Content-Disposition"))
	}

	// URL bertanda tangan (WAHA): valid / dirusak / kedaluwarsa
	u := provider.SignFileURL(srv.URL, "s", id, time.Now().Add(time.Minute))
	if res, _ := http.Get(u); res.StatusCode != 200 {
		t.Fatalf("signed: %d", res.StatusCode)
	}
	if res, _ := http.Get(u + "x"); res.StatusCode != 403 {
		t.Fatalf("signed rusak: %d", res.StatusCode)
	}
	if res, _ := http.Get(provider.SignFileURL(srv.URL, "s", id, time.Now().Add(-time.Minute))); res.StatusCode != 403 {
		t.Fatalf("signed kedaluwarsa: %d", res.StatusCode)
	}

	// broadcast: file tanpa teks boleh; batas email total 700KB (500KB+500KB ditolak)
	msg := map[string]any{"channels": []string{"wa"}, "recipients": []map[string]any{{"phone": "081234567890"}}, "attachments": []string{id, img["id"].(string)}}
	code, out := call(t, srv, key, "POST", "/api/v1/messages", msg)
	if code != 202 {
		t.Fatalf("wa + file: %d %v", code, out)
	}
	msg = map[string]any{"channels": []string{"email"}, "subject": "x", "body": "y",
		"recipients": []map[string]any{{"email": "a@b.co"}}, "attachments": []string{id, f2["id"].(string)}}
	if code, out := call(t, srv, key, "POST", "/api/v1/messages", msg); code != 400 || !strings.Contains(out["details"].([]any)[0].(map[string]any)["error"].(string), "batas email") {
		t.Fatalf("email kebesaran: %d %v", code, out)
	}
	msg["attachments"] = []string{"tidak-ada"}
	if code, _ := call(t, srv, key, "POST", "/api/v1/messages", msg); code != 400 {
		t.Fatalf("file tak dikenal: %d", code)
	}

	// detail broadcast memuat lampiran; file terpakai tidak bisa dihapus
	m, _ := st.GetMessage(t.Context(), out["message_id"].(string))
	if len(m.Attachments) != 2 || m.Attachments[0].ID != id {
		t.Fatalf("attachments: %+v", m.Attachments)
	}
	if code, _ := call(t, srv, key, "DELETE", "/api/v1/files/"+id, nil); code != 409 {
		t.Fatalf("hapus terpakai: %d", code)
	}
	if code, _ := call(t, srv, key, "DELETE", "/api/v1/files/"+f2["id"].(string), nil); code != 204 {
		t.Fatalf("hapus: %d", code)
	}

	// purge: file tak terpakai yang sudah kedaluwarsa dihapus, yang terpakai tetap
	_, f3 := upload(t, srv, key, "lupa.txt", []byte("halo"))
	st.DB.Exec(`UPDATE files SET created_at='2000-01-01T00:00:00.000Z'`)
	n, err := st.PurgeFiles(t.Context(), time.Hour)
	if err != nil || n != 1 {
		t.Fatalf("purge: %d %v", n, err)
	}
	if _, err := st.GetFile(t.Context(), f3["id"].(string)); err == nil {
		t.Fatal("file lupa masih ada")
	}
	if _, err := st.GetFile(t.Context(), id); err != nil {
		t.Fatal("file terpakai ikut terhapus")
	}
}
