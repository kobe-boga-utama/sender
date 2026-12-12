package api

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"sender/internal/config"
	"sender/internal/store"
)

func testServer(t *testing.T) (*httptest.Server, *store.Store, string) {
	t.Helper()
	return testServerWith(t, nil)
}

// testServerWith: seperti testServer, dengan konfigurasi yang bisa diubah sebelum server dibuat.
func testServerWith(t *testing.T, mut func(*config.Config)) (*httptest.Server, *store.Store, string) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.DB.Close() })
	key, _, err := st.CreateAPIKey(t.Context(), "test")
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{MaxRecipient: 100, APIRateLimit: 1000, CountryCode: "62", WahaSession: "default"}
	if mut != nil {
		mut(&cfg)
	}
	srv := httptest.NewServer(New(cfg, st, nil, nil, nil, nil, slog.New(slog.DiscardHandler)).Handler())
	t.Cleanup(srv.Close)
	return srv, st, key
}

func call(t *testing.T, srv *httptest.Server, key, method, path string, body any) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, srv.URL+path, bytes.NewReader(b))
	req.Header.Set("X-Api-Key", key)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return res.StatusCode, out
}

func TestTemplateFlow(t *testing.T) {
	srv, st, key := testServer(t)

	// template wajib lengkap untuk kedua kanal
	if code, _ := call(t, srv, key, "POST", "/api/v1/templates", map[string]any{"name": "x", "body": "hai"}); code != 400 {
		t.Fatalf("tanpa subject: %d", code)
	}
	tpl := map[string]any{"name": "pesanan-dikirim", "subject": "Pesanan {{order}} dikirim",
		"body": "<p>Halo <b>{{nama}}</b>, pesanan {{order}} sudah dikirim.</p>", "format": "html"}
	code, out := call(t, srv, key, "POST", "/api/v1/templates", tpl)
	if code != 201 {
		t.Fatalf("create: %d %v", code, out)
	}
	id := out["id"].(string)
	if vars := out["variables"].([]any); len(vars) != 2 {
		t.Errorf("variables: %v", vars)
	}
	if code, _ := call(t, srv, key, "POST", "/api/v1/templates", tpl); code != 409 {
		t.Errorf("nama ganda: %d", code)
	}

	// pratinjau
	code, out = call(t, srv, key, "POST", "/api/v1/preview", map[string]any{"template_id": "pesanan-dikirim",
		"recipient": map[string]any{"name": "Budi"}})
	if code != 200 || out["wa"].(map[string]any)["body"] != "Halo *Budi*, pesanan sudah dikirim." {
		t.Errorf("preview: %d %v", code, out)
	}
	if m := out["missing"].([]any); len(m) != 1 || m[0] != "order" {
		t.Errorf("missing: %v", m)
	}

	// kirim memakai template (nama atau id) ke WA + email
	code, out = call(t, srv, key, "POST", "/api/v1/messages", map[string]any{"template_id": "pesanan-dikirim",
		"channels":   []string{"wa", "email"},
		"recipients": []map[string]any{{"name": "Budi", "phone": "08123456789", "email": "budi@x.id", "vars": map[string]string{"order": "INV-1"}}}})
	if code != 202 {
		t.Fatalf("send: %d %v", code, out)
	}
	msgID := out["message_id"].(string)
	m, _ := st.GetMessage(t.Context(), msgID)
	if m.TemplateID != id || m.Format != "html" {
		t.Errorf("message: %+v", m)
	}
	rows, err := st.DB.Query(`SELECT channel,subject,format,rendered_body FROM deliveries WHERE message_id=?`, msgID)
	if err != nil {
		t.Fatal(err)
	}
	var ds []store.Delivery
	for rows.Next() {
		var d store.Delivery
		if err := rows.Scan(&d.Channel, &d.Subject, &d.Format, &d.RenderedBody); err != nil {
			t.Fatal(err)
		}
		ds = append(ds, d)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	for _, d := range ds {
		switch d.Channel {
		case "wa":
			if d.RenderedBody != "Halo *Budi*, pesanan INV-1 sudah dikirim." || d.Format != "text" {
				t.Errorf("wa: %+v", d)
			}
		case "email":
			if d.Subject != "Pesanan INV-1 dikirim" || d.Format != "html" || d.RenderedBody != "<p>Halo <b>Budi</b>, pesanan INV-1 sudah dikirim.</p>" {
				t.Errorf("email: %+v", d)
			}
		}
	}
	if len(ds) != 2 {
		t.Errorf("deliveries: %d", len(ds))
	}

	// ubah: wa_body khusus
	tpl["wa_body"] = "Hai {{nama}} 👋 pesanan *{{order}}* OTW"
	if code, out := call(t, srv, key, "PUT", "/api/v1/templates/"+id, tpl); code != 200 || out["wa_body"] == "" {
		t.Fatalf("update: %d %v", code, out)
	}
	_, out = call(t, srv, key, "POST", "/api/v1/preview", map[string]any{"template_id": id, "channels": []string{"wa"},
		"recipient": map[string]any{"name": "Sari", "vars": map[string]string{"order": "INV-2"}}})
	if out["wa"].(map[string]any)["body"] != "Hai Sari 👋 pesanan *INV-2* OTW" || out["email"] != nil {
		t.Errorf("preview wa_body: %v", out)
	}

	// template tidak ada
	if code, _ := call(t, srv, key, "POST", "/api/v1/messages", map[string]any{"template_id": "nope", "channels": []string{"wa"},
		"recipients": []map[string]any{{"phone": "08123456789"}}}); code != 400 {
		t.Errorf("template hilang: %d", code)
	}

	if code, _ := call(t, srv, key, "DELETE", "/api/v1/templates/"+id, nil); code != 204 {
		t.Errorf("delete: %d", code)
	}
	if code, _ := call(t, srv, key, "GET", "/api/v1/templates/"+id, nil); code != 404 {
		t.Errorf("setelah delete: %d", code)
	}
	// pesan lama tetap utuh
	if m, err := st.GetMessage(t.Context(), msgID); err != nil || m.TemplateID != id {
		t.Errorf("pesan lama: %v %+v", err, m)
	}
}
