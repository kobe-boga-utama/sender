package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"sender/internal/config"
)

func rawCall(t *testing.T, srv *httptest.Server, key, method, path, ctype string, body []byte, hdr map[string]string) (int, []byte) {
	t.Helper()
	req, _ := http.NewRequest(method, srv.URL+path, bytes.NewReader(body))
	if key != "" {
		req.Header.Set("X-Api-Key", key)
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, b
}

func TestContactsAPIAndBroadcastByTag(t *testing.T) {
	srv, st, key := testServer(t)

	code, out := call(t, srv, key, "POST", "/api/v1/contacts", map[string]any{"name": "Budi", "phone": "0811111111", "email": "Budi@Contoh.id",
		"vars": map[string]string{"kota": "Bandung"}, "tags": []string{"Pelanggan", "VIP"}})
	if code != 201 || out["phone"] != "62811111111" || out["email"] != "budi@contoh.id" {
		t.Fatalf("create: %d %v", code, out)
	}
	budi := out["id"].(string)
	if code, _ := call(t, srv, key, "POST", "/api/v1/contacts", map[string]any{"name": "x", "phone": "0811111111"}); code != 409 {
		t.Fatalf("nomor ganda harus 409: %d", code)
	}
	if code, _ := call(t, srv, key, "POST", "/api/v1/contacts", map[string]any{"name": "x"}); code != 400 {
		t.Fatalf("tanpa nomor/email harus 400: %d", code)
	}

	// impor CSV: pemisah ';', kolom tak dikenal menjadi variabel, tag tambahan dari query
	csv := "\xef\xbb\xbfNama;Nomor;Email;Tags;order\n" +
		"Sari;0812222222;;pelanggan;INV-2\n" +
		"Budi Baru;;budi@contoh.id;;INV-1\n" +
		"Rusak;12;;;\n" +
		";;;;\n"
	code, b := rawCall(t, srv, key, "POST", "/api/v1/contacts/import?tags=promo", "text/csv", []byte(csv), nil)
	var imp map[string]any
	_ = json.Unmarshal(b, &imp)
	if code != 200 || imp["created"] != 1.0 || imp["updated"] != 1.0 || len(imp["errors"].([]any)) != 1 {
		t.Fatalf("impor: %d %s", code, b)
	}
	if e := imp["errors"].([]any)[0].(map[string]any); e["line"] != 4.0 {
		t.Fatalf("baris error: %v", e)
	}
	_, out = call(t, srv, key, "GET", "/api/v1/contacts/"+budi, nil)
	if out["name"] != "Budi Baru" || out["vars"].(map[string]any)["order"] != "INV-1" || len(out["tags"].([]any)) != 3 {
		t.Fatalf("upsert budi: %v", out)
	}
	_, out = call(t, srv, key, "GET", "/api/v1/contacts/tags", nil)
	if out["contacts"] != 2.0 || len(out["items"].([]any)) != 3 {
		t.Fatalf("tags: %v", out)
	}

	// ekspor: formula injection dinetralkan
	call(t, srv, key, "PUT", "/api/v1/contacts/"+budi, map[string]any{"name": "=HYPERLINK()", "phone": "0811111111", "tags": []string{"vip"}})
	code, b = rawCall(t, srv, key, "GET", "/api/v1/contacts/export?tag=vip", "", nil, nil)
	if code != 200 || !strings.Contains(string(b), "'=HYPERLINK()") || strings.Count(string(b), "\n") != 2 {
		t.Fatalf("ekspor: %d %s", code, b)
	}

	// broadcast ke tag: penerima eksplisit + kontak (tanpa duplikat), contact_id tersimpan, opt-out tetap dilewati
	_ = st.AddOptOut(t.Context(), "wa", "62812222222", "")
	code, out = call(t, srv, key, "POST", "/api/v1/messages", map[string]any{"channels": []string{"wa"}, "body": "Halo {{nama}} {{order}}",
		"recipients": []any{map[string]any{"name": "Tamu", "phone": "0813333333"}},
		"contacts":   map[string]any{"tags": []string{"pelanggan", "vip"}, "ids": []string{budi}}})
	if code != 202 {
		t.Fatalf("broadcast tag: %d %v", code, out)
	}
	if d := out["deliveries"].(map[string]any); d["wa"] != 2.0 || d["skipped"] != 1.0 {
		t.Fatalf("deliveries: %v", d)
	}
	ds, _, _ := st.ListDeliveries(t.Context(), out["message_id"].(string), "", "", 10, 0)
	withContact := 0
	for _, d := range ds {
		if d.ContactID != "" {
			withContact++
		}
	}
	if len(ds) != 3 || withContact != 2 {
		t.Fatalf("delivery dari kontak: %+v", ds)
	}
	if code, out := call(t, srv, key, "POST", "/api/v1/messages", map[string]any{"channels": []string{"wa"}, "body": "x",
		"contacts": map[string]any{"tags": []string{"tidak-ada"}}}); code != 400 {
		t.Fatalf("tag tanpa kontak harus 400: %d %v", code, out)
	}

	// bulk
	code, out = call(t, srv, key, "POST", "/api/v1/contacts/bulk", map[string]any{"ids": []string{budi}, "action": "delete"})
	if code != 200 || out["affected"] != 1.0 {
		t.Fatalf("bulk delete: %d %v", code, out)
	}
}

func TestCallbackURLValidationAndList(t *testing.T) {
	srv, _, key := testServer(t)
	for _, u := range []string{"ftp://x.test/", "/relatif", "https://user:pass@x.test/"} {
		if code, _ := call(t, srv, key, "POST", "/api/v1/messages", map[string]any{"channels": []string{"wa"}, "body": "x",
			"callback_url": u, "recipients": []any{map[string]any{"phone": "0811111111"}}}); code != 400 {
			t.Fatalf("callback_url %q harus 400: %d", u, code)
		}
	}
	code, out := call(t, srv, key, "POST", "/api/v1/messages", map[string]any{"channels": []string{"wa"}, "body": "x",
		"callback_url": "https://klien.test/hook#x", "recipients": []any{map[string]any{"phone": "0811111111"}}})
	if code != 202 {
		t.Fatalf("create: %d %v", code, out)
	}
	id := out["message_id"].(string)
	_, out = call(t, srv, key, "GET", "/api/v1/messages/"+id, nil)
	if out["callback_url"] != "https://klien.test/hook" {
		t.Fatalf("callback_url tersimpan: %v", out)
	}
	code, out = call(t, srv, key, "GET", "/api/v1/messages/"+id+"/callbacks", nil)
	if code != 200 || out["total"] != 0.0 || out["callback_url"] != "https://klien.test/hook" {
		t.Fatalf("list callbacks: %d %v", code, out)
	}
}

func TestBounceWebhookAndOptOuts(t *testing.T) {
	srv, st, key := testServerWith(t, func(c *config.Config) { c.BounceSecret = "tok" })
	if code, _ := rawCall(t, srv, "", "POST", "/webhooks/bounce", "application/json", []byte(`{"email":"a@b.id"}`), nil); code != 401 {
		t.Fatalf("tanpa token: %d", code)
	}
	// token di query string tidak diterima (tercatat di access log)
	if code, _ := rawCall(t, srv, "", "POST", "/webhooks/bounce?token=tok", "application/json", []byte(`{"email":"a@b.id"}`), nil); code != 401 {
		t.Fatalf("token query harus ditolak: %d", code)
	}
	code, b := rawCall(t, srv, "", "POST", "/webhooks/bounce", "application/json",
		[]byte(`[{"email":"Salah@Contoh.id","type":"hard","reason":"5.1.1"},{"email":"penuh@contoh.id","type":"soft"}]`), map[string]string{"Authorization": "Bearer tok"})
	if code != 200 || !strings.Contains(string(b), `"processed":2`) {
		t.Fatalf("webhook json: %d %s", code, b)
	}
	if !st.OptedOut(t.Context(), "email", "salah@contoh.id") || st.OptedOut(t.Context(), "email", "penuh@contoh.id") {
		t.Fatal("hard bounce harus opt-out, soft tidak")
	}
	if code, b := rawCall(t, srv, "", "POST", "/webhooks/bounce", "message/rfc822", []byte("Subject: x\r\n\r\nhalo"), map[string]string{"X-Webhook-Token": "tok"}); code != 400 {
		t.Fatalf("bukan DSN harus 400: %d %s", code, b)
	}

	_, out := call(t, srv, key, "GET", "/api/v1/optouts?channel=email&reason=bounce", nil)
	if out["total"] != 1.0 {
		t.Fatalf("list optouts: %v", out)
	}
	if code, _ := call(t, srv, key, "POST", "/api/v1/optouts", map[string]any{"channel": "wa", "address": "0811111111"}); code != 201 {
		t.Fatalf("tambah opt-out: %d", code)
	}
	if !st.OptedOut(t.Context(), "wa", "62811111111") {
		t.Fatal("opt-out manual")
	}
	if code, _ := call(t, srv, key, "DELETE", "/api/v1/optouts/email/salah@contoh.id", nil); code != 204 {
		t.Fatalf("hapus opt-out: %d", code)
	}
	if code, _ := call(t, srv, key, "DELETE", "/api/v1/optouts/email/salah@contoh.id", nil); code != 404 {
		t.Fatalf("hapus lagi harus 404: %d", code)
	}

	// webhook nonaktif tanpa secret
	srv2, _, _ := testServer(t)
	if code, _ := rawCall(t, srv2, "", "POST", "/webhooks/bounce", "application/json", []byte(`{}`), nil); code != 404 {
		t.Fatalf("tanpa secret harus 404: %d", code)
	}
}

func TestAuditAPI(t *testing.T) {
	srv, _, key := testServerWith(t, func(c *config.Config) {
		c.AdminUser, c.AdminPass, c.SessionSecret, c.AuditTTL = "admin", "rahasia", "s", 90*24*time.Hour
	})
	// aksi lewat API key tercatat
	call(t, srv, key, "POST", "/api/v1/templates", map[string]any{"name": "t1", "subject": "s", "body": "b"})
	// audit hanya untuk operator UI
	if code, _ := call(t, srv, key, "GET", "/api/ui/audit", nil); code != 403 {
		t.Fatalf("API key tidak boleh membaca audit: %d", code)
	}
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar}
	post := func(body string) int {
		res, err := cl.Post(srv.URL+"/api/ui/login", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if post(`{"username":"admin","password":"salah"}`) != 401 || post(`{"username":"admin","password":"rahasia"}`) != 200 {
		t.Fatal("login")
	}
	res, err := cl.Get(srv.URL + "/api/ui/audit?limit=10")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out struct {
		Items []struct{ Actor, Source, Action, Target string }
		Total int
	}
	_ = json.NewDecoder(res.Body).Decode(&out)
	if res.StatusCode != 200 || out.Total != 3 {
		t.Fatalf("audit: %d %+v", res.StatusCode, out)
	}
	if a := out.Items[0]; a.Action != "login" || a.Actor != "admin" {
		t.Fatalf("terbaru = login: %+v", a)
	}
	if a := out.Items[2]; a.Action != "template.create" || a.Source != "api" || a.Actor != "test" || a.Target != "t1" {
		t.Fatalf("template.create: %+v", a)
	}
}
