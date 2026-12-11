package provider

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"strings"
	"time"

	"sender/internal/store"
)

// ---------------- WhatsApp: pesan berlampiran ----------------

// WACaptionMax: batas caption media WhatsApp; teks lebih panjang dikirim sebagai pesan teks tersendiri.
const WACaptionMax = 1024

// gambar dikirim sebagai foto (tampil langsung di chat); selebihnya sebagai dokumen (kualitas utuh).
const waImageMax = 16 << 20

type waPart struct {
	text    string
	file    *store.File
	caption string
}

// WAParts menyusun urutan bagian pesan WA: teks menjadi caption file pertama bila muat,
// bila terlalu panjang (atau tidak ada file) dikirim sebagai pesan teks. textFirst memaksa
// teks dikirim tersendiri (pesan dengan mention: mention hanya dikirim lewat sendText).
func WAParts(body string, files []store.File, textFirst bool) []waPart {
	body = strings.TrimSpace(body)
	if len(files) == 0 {
		return []waPart{{text: body}}
	}
	var parts []waPart
	caption := body
	if len([]rune(body)) > WACaptionMax || (textFirst && body != "") {
		parts = append(parts, waPart{text: body})
		caption = ""
	}
	for i := range files {
		p := waPart{file: &files[i]}
		if i == 0 {
			p.caption = caption
		}
		parts = append(parts, p)
	}
	return parts
}

// WALinkText: daftar link unduhan untuk lampiran yang terlalu besar dikirim lewat WhatsApp.
func WALinkText(files []store.File, url func(store.File) string) string {
	if len(files) == 0 || url == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("📎 *Unduh lampiran:*")
	for _, f := range files {
		fmt.Fprintf(&b, "\n%s (%s)\n%s", f.Name, HumanSize(f.Size), url(f))
	}
	return b.String()
}

// waBody: isi pesan WA + link lampiran besar (bila ada).
func waBody(d *store.Delivery) string {
	body := strings.TrimSpace(d.RenderedBody)
	if lt := WALinkText(d.Links, d.LinkURL); lt != "" {
		if body != "" {
			body += "\n\n"
		}
		body += lt
	}
	return body
}

// HumanSize: 1.5 MB, 820 KB, 12 B.
func HumanSize(n int64) string {
	switch {
	case n >= 1<<20:
		return strings.Replace(strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/(1<<20)), ".0"), ".", ",", 1) + " MB"
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", (n+512)>>10)
	}
	return fmt.Sprintf("%d B", n)
}

// errFileTimeout: WAHA tidak menjawab pengiriman file dalam batas waktu. Status sebenarnya tidak
// diketahui (bisa jadi masih diproses), jadi TIDAK di-retry otomatis agar penerima tidak dapat file dobel.
func errFileTimeout(f *store.File, err error) error {
	return &SendError{Permanent: true, Err: fmt.Errorf(
		"lampiran %s: WhatsApp tidak menyelesaikan pengiriman file dalam batas waktu (koneksi server ke server media WhatsApp lambat/terputus?). "+
			"Tidak dikirim ulang otomatis agar tidak dobel — cek chat penerima, lalu kirim ulang manual bila perlu: %w", f.Name, err)}
}

func waEndpoint(f *store.File) string {
	if (f.Mime == "image/jpeg" || f.Mime == "image/png") && f.Size <= waImageMax {
		return "/api/sendImage"
	}
	return "/api/sendFile"
}

// sendWithFiles mengirim bagian-bagian pesan berurutan, melanjutkan dari d.PartsSent
// (bagian yang sudah terkirim pada percobaan sebelumnya tidak dikirim ulang).
func (w *Waha) sendWithFiles(ctx context.Context, d *store.Delivery) (string, error) {
	parts := WAParts(waBody(d), d.Files, len(d.Mentions) > 0)
	chatID := ChatID(d.Address)
	var last string
	for i := d.PartsSent; i < len(parts); i++ {
		p := parts[i]
		var id string
		var err error
		if p.file == nil {
			id, err = w.post(ctx, "/api/sendText", textPayload(w.sessionOf(d), chatID, p.text, d.Mentions))
		} else {
			file := map[string]any{"mimetype": p.file.Mime, "filename": p.file.Name}
			if d.FileURL != nil {
				file["url"] = d.FileURL(*p.file) // WAHA mengunduh sendiri: file besar tidak lewat memori/JSON
			} else {
				if d.FilePath == nil {
					return "", &SendError{Permanent: true, Err: errNoFilePath}
				}
				data, e := os.ReadFile(d.FilePath(*p.file))
				if e != nil {
					return "", &SendError{Err: fmt.Errorf("baca lampiran %s: %w", p.file.Name, e)}
				}
				file["data"] = base64.StdEncoding.EncodeToString(data)
			}
			payload := map[string]any{"session": w.sessionOf(d), "chatId": chatID, "file": file}
			if p.caption != "" {
				payload["caption"] = p.caption
			}
			id, err = w.post(ctx, waEndpoint(p.file), payload)
			if errors.Is(err, context.DeadlineExceeded) {
				err = errFileTimeout(p.file, err)
			} else if err != nil {
				err = fmt.Errorf("lampiran %s: %w", p.file.Name, err)
			}
		}
		if err != nil {
			return "", err
		}
		last = id
		if d.OnPart != nil {
			d.OnPart(i + 1)
		}
		if i+1 < len(parts) {
			select { // jeda singkat antar bagian agar urutan di chat terjaga
			case <-time.After(1500 * time.Millisecond):
			case <-ctx.Done():
				return "", &SendError{Err: ctx.Err()}
			}
		}
	}
	if last == "" { // semua bagian sudah terkirim di percobaan sebelumnya
		last = "parts_" + d.ID
	}
	return last, nil
}

// ---------------- Email: lampiran MIME (streaming) ----------------

// writeAttachment menulis satu part lampiran base64 langsung dari disk (tidak ditampung di memori).
func writeAttachment(w *bufio.Writer, boundary, path string, f store.File) error {
	src, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("baca lampiran %s: %w", f.Name, err)
	}
	defer src.Close()
	name := mime.QEncoding.Encode("utf-8", f.Name)
	fmt.Fprintf(w, "--%s\r\nContent-Type: %s; name=\"%s\"\r\nContent-Disposition: attachment; filename=\"%s\"\r\nContent-Transfer-Encoding: base64\r\n\r\n",
		boundary, f.Mime, name, name)
	enc := base64.NewEncoder(base64.StdEncoding, &lineWrap{w: w})
	if _, err := io.Copy(enc, src); err != nil {
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	_, err = w.WriteString("\r\n")
	return err
}

// lineWrap memecah base64 per 76 karakter (RFC 2045).
type lineWrap struct {
	w io.Writer
	n int
}

func (l *lineWrap) Write(p []byte) (int, error) {
	total := len(p)
	for len(p) > 0 {
		k := min(76-l.n, len(p))
		if _, err := l.w.Write(p[:k]); err != nil {
			return 0, err
		}
		p, l.n = p[k:], l.n+k
		if l.n == 76 {
			if _, err := io.WriteString(l.w, "\r\n"); err != nil {
				return 0, err
			}
			l.n = 0
		}
	}
	return total, nil
}

var errNoFilePath = errors.New("lokasi lampiran tidak diketahui")
