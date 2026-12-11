package provider

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sender/internal/config"
	"sender/internal/store"
)

func TestWAParts(t *testing.T) {
	files := []store.File{{Name: "a.pdf"}, {Name: "b.jpg"}}
	p := WAParts("Halo", files, false)
	if len(p) != 2 || p[0].caption != "Halo" || p[1].caption != "" || p[0].text != "" {
		t.Fatalf("pendek: %+v", p)
	}
	long := strings.Repeat("x", WACaptionMax+1)
	p = WAParts(long, files, false)
	if len(p) != 3 || p[0].text != long || p[1].caption != "" {
		t.Fatalf("panjang: %+v", p)
	}
	if p := WAParts("", files[:1], false); len(p) != 1 || p[0].caption != "" {
		t.Fatalf("tanpa teks: %+v", p)
	}
	// pesan dengan mention: teks selalu terpisah (mention hanya lewat sendText)
	if p := WAParts("Halo @628111", files, true); len(p) != 3 || p[0].text != "Halo @628111" || p[1].caption != "" {
		t.Fatalf("mention: %+v", p)
	}
	if p := WAParts("", files[:1], true); len(p) != 1 || p[0].file == nil {
		t.Fatalf("mention tanpa teks: %+v", p)
	}
}

func TestEmailWithAttachments(t *testing.T) {
	dir := t.TempDir()
	data := bytes.Repeat([]byte{0, 1, 2, 250, 'z'}, 40000) // biner, > 1 baris base64
	os.WriteFile(filepath.Join(dir, "blob"), data, 0o644)
	d := &store.Delivery{Address: "a@b.co", Subject: "Laporan", Format: "html", RenderedBody: "<p>Halo <b>Budi</b></p>",
		Files:    []store.File{{Name: "Laporan Ü.pdf", Mime: "application/pdf"}},
		FilePath: func(store.File) string { return filepath.Join(dir, "blob") }}
	s := NewSMTP(config.Config{SMTPFrom: "Sender <no@x.id>", PublicURL: "http://x", UnsubSecret: "u"})
	var buf bytes.Buffer
	bw := bufio.NewWriter(&buf)
	if err := s.writeMessage(bw, d, "Sender <no@x.id>", "<id@x.id>", "r"); err != nil {
		t.Fatal(err)
	}
	bw.Flush()
	for _, l := range strings.Split(buf.String(), "\r\n") {
		if len(l) > 998 {
			t.Fatal("baris melebihi 998 karakter")
		}
	}
	msg, err := mail.ReadMessage(&buf)
	if err != nil {
		t.Fatal(err)
	}
	mt, params, _ := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if mt != "multipart/mixed" {
		t.Fatal(mt)
	}
	mr := multipart.NewReader(msg.Body, params["boundary"])
	alt, _ := mr.NextPart()
	if at, _, _ := mime.ParseMediaType(alt.Header.Get("Content-Type")); at != "multipart/alternative" {
		t.Fatal(at)
	}
	att, err := mr.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	dec := new(mime.WordDecoder)
	_, dp, _ := mime.ParseMediaType(att.Header.Get("Content-Disposition"))
	if name, _ := dec.DecodeHeader(dp["filename"]); name != "Laporan Ü.pdf" {
		t.Fatalf("nama: %q", dp["filename"])
	}
	got, _ := io.ReadAll(att)
	raw, err := io.ReadAll(base64Reader(got))
	if err != nil || !bytes.Equal(raw, data) {
		t.Fatalf("isi lampiran berbeda (%d vs %d) %v", len(raw), len(data), err)
	}
	if _, err := mr.NextPart(); err != io.EOF {
		t.Fatal("part berlebih")
	}
}

func base64Reader(b []byte) io.Reader {
	return base64.NewDecoder(base64.StdEncoding, bytes.NewReader(b))
}
