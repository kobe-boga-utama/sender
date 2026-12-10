package provider

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"sender/internal/config"
	"sender/internal/store"
)

// wahaStub mencatat request; sendFile bisa dibuat menggantung (meniru GOWS yang macet).
func wahaStub(t *testing.T, hangFile bool) (*Waha, *[]map[string]any) {
	var mu sync.Mutex
	var got []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		m["_path"] = r.URL.Path
		mu.Lock()
		got = append(got, m)
		mu.Unlock()
		if hangFile && r.URL.Path == "/api/sendFile" {
			<-r.Context().Done()
			return
		}
		w.Write([]byte(`{"id":"true_x@c.us_` + r.URL.Path + `"}`))
	}))
	t.Cleanup(srv.Close)
	return NewWaha(config.Config{WahaURL: srv.URL, WahaSession: "default"}), &got
}

func TestWALinks(t *testing.T) {
	big := store.File{ID: "F1", Name: "video.mp4", Size: 50 << 20}
	url := func(f store.File) string { return "https://kirim.contoh.id/files/" + f.ID + "?sig=x" }

	// hanya link: satu pesan teks berisi isi + link
	wa, got := wahaStub(t, false)
	d := &store.Delivery{ID: "D1", Address: "628123", RenderedBody: "Halo Budi", Links: []store.File{big}, LinkURL: url}
	if _, err := wa.Send(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	if len(*got) != 1 || (*got)[0]["_path"] != "/api/sendText" {
		t.Fatalf("harus 1 teks: %v", *got)
	}
	txt := (*got)[0]["text"].(string)
	if !strings.HasPrefix(txt, "Halo Budi\n\n📎 *Unduh lampiran:*\nvideo.mp4 (50 MB)\nhttps://kirim.contoh.id/files/F1") {
		t.Fatalf("teks: %q", txt)
	}

	// campuran: file kecil tetap lampiran, caption-nya membawa link file besar
	wa, got = wahaStub(t, false)
	d = &store.Delivery{ID: "D2", Address: "628123", RenderedBody: "Halo", Files: []store.File{{ID: "F2", Name: "a.pdf", Mime: "application/pdf", Size: 10}},
		FileURL: func(f store.File) string { return "http://producer/files/" + f.ID }, Links: []store.File{big}, LinkURL: url}
	if _, err := wa.Send(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	if len(*got) != 1 || (*got)[0]["_path"] != "/api/sendFile" || !strings.Contains((*got)[0]["caption"].(string), "video.mp4 (50 MB)") {
		t.Fatalf("campuran: %v", *got)
	}
}

func TestWAFileTimeoutNotRetried(t *testing.T) {
	wa, _ := wahaStub(t, true)
	d := &store.Delivery{ID: "D3", Address: "628123", RenderedBody: "Halo",
		Files: []store.File{{ID: "F", Name: "besar.zip", Mime: "application/zip", Size: 1}}, FileURL: func(store.File) string { return "http://x" }}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, err := wa.Send(ctx, d)
	var se *SendError
	if !errors.As(err, &se) || !se.Permanent || !strings.Contains(err.Error(), "Tidak dikirim ulang otomatis") {
		t.Fatalf("timeout harus permanen: %v", err)
	}
}

func TestHumanSize(t *testing.T) {
	for n, want := range map[int64]string{12: "12 B", 2048: "2 KB", 1 << 20: "1 MB", 3*(1<<20) + (1 << 19): "3,5 MB"} {
		if got := HumanSize(n); got != want {
			t.Errorf("%d: %s != %s", n, got, want)
		}
	}
}
