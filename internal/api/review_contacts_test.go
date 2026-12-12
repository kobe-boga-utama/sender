package api

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestImportTooLargeRejected(t *testing.T) {
	srv, _, key := testServer(t)
	body := []byte("name,phone\n" + strings.Repeat("Budi,0811111111\n", (20<<20)/16+10))
	if code, b := rawCall(t, srv, key, "POST", "/api/v1/contacts/import", "text/csv", body, nil); code != 413 {
		t.Fatalf("CSV > 20 MB harus 413, dapat %d %.100s", code, b)
	}
}

func TestImportErrorLineCountsFileLines(t *testing.T) {
	srv, _, key := testServer(t)
	// baris 2-3: satu record dengan field multi-baris; baris 4 rusak (nomor tidak valid)
	csv := "name,phone,note\n\"Budi\",0811111111,\"a\nb\"\nRusak,12,x\n"
	code, b := rawCall(t, srv, key, "POST", "/api/v1/contacts/import?dry_run=true", "text/csv", []byte(csv), nil)
	var out struct {
		Errors []struct{ Line int } `json:"errors"`
	}
	_ = json.Unmarshal(b, &out)
	if code != 200 || len(out.Errors) != 1 || out.Errors[0].Line != 4 {
		t.Fatalf("baris error harus 4: %d %s", code, b)
	}
}

func TestContactExportRoundTrip(t *testing.T) {
	srv, _, key := testServer(t)
	code, out := call(t, srv, key, "POST", "/api/v1/contacts", map[string]any{"name": "Budi", "phone": "0811111111", "email": "=1+1@x.co",
		"vars": map[string]string{"nama": "Pak Budi", "diskon": "-5000"}})
	if code != 201 {
		t.Fatalf("create: %d %v", code, out)
	}
	id := out["id"].(string)
	_, b := rawCall(t, srv, key, "GET", "/api/v1/contacts/export", "", nil, nil)
	csv := string(b)
	if !strings.Contains(csv, "'=1+1@x.co") || !strings.Contains(csv, "var:nama") {
		t.Fatalf("ekspor: email harus dinetralkan & kolom var:nama berawalan: %s", csv)
	}
	if code, _ := call(t, srv, key, "DELETE", "/api/v1/contacts/"+id, nil); code != 200 && code != 204 {
		t.Fatalf("hapus: %d", code)
	}
	if code, b := rawCall(t, srv, key, "POST", "/api/v1/contacts/import", "text/csv", b, nil); code != 200 || !strings.Contains(string(b), `"created":1`) {
		t.Fatalf("impor ulang: %d %s", code, b)
	}
	_, list := call(t, srv, key, "GET", "/api/v1/contacts", nil)
	items, _ := list["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("daftar: %v", list)
	}
	c := items[0].(map[string]any)
	v := c["vars"].(map[string]any)
	if c["email"] != "=1+1@x.co" || v["nama"] != "Pak Budi" || v["diskon"] != "-5000" || c["name"] != "Budi" {
		t.Fatalf("nilai berubah setelah ekspor→impor: %v", c)
	}
}

func TestBroadcastDedupeAndSkippedCallback(t *testing.T) {
	srv, st, key := testServer(t)
	call(t, srv, key, "POST", "/api/v1/contacts", map[string]any{"name": "Budi", "phone": "0811111111", "tags": []string{"pel"}})
	call(t, srv, key, "POST", "/api/v1/contacts", map[string]any{"name": "Sari", "phone": "0812222222", "tags": []string{"pel"}})
	_ = st.AddOptOut(t.Context(), "wa", "62812222222", "")

	code, out := call(t, srv, key, "POST", "/api/v1/messages", map[string]any{"channels": []string{"wa"}, "body": "Halo",
		"callback_url": "https://klien.test/hook",
		"recipients":   []any{map[string]any{"name": "Budi", "phone": "0811111111"}},
		"contacts":     map[string]any{"tags": []string{"pel"}}})
	if code != 202 {
		t.Fatalf("broadcast: %d %v", code, out)
	}
	// Budi muncul dua kali (eksplisit + tag) → satu delivery; Sari opt-out → skipped
	if d := out["deliveries"].(map[string]any); d["wa"] != 1.0 || d["skipped"] != 1.0 {
		t.Fatalf("deliveries: %v", d)
	}
	items, _, _, err := st.ListCallbacks(t.Context(), out["message_id"].(string), "", 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, c := range items {
		got[c.Event]++
	}
	if got["delivery.skipped"] != 1 {
		t.Fatalf("delivery.skipped harus terkirim untuk delivery yang dilewati saat dibuat: %v", got)
	}
}
