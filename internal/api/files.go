package api

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"sender/internal/provider"
	"sender/internal/store"
)

// uploadFile: POST /api/v1/files
//
//	multipart/form-data, field "file"   (UI / curl -F)
//	atau body mentah + ?name=laporan.pdf (klien API, tanpa overhead multipart)
//
// Isi di-stream ke disk; batas ukuran FILE_MAX_MB.
func (s *Server) uploadFile(w http.ResponseWriter, r *http.Request, c caller) {
	max := s.cfg.FileMaxBytes
	want := strings.TrimSpace(r.Header.Get("X-Content-SHA256")) // opsional: sha256 hex isi file, diverifikasi server
	if want != "" && !isHexSHA(want) {
		writeErr(w, 400, "X-Content-SHA256 harus 64 karakter hex", nil)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, max+1<<20) // + ruang untuk header multipart
	var f *store.File
	var err error
	ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if ct == "multipart/form-data" {
		mr, e := r.MultipartReader()
		if e != nil {
			writeErr(w, 400, "multipart tidak valid", nil)
			return
		}
		for {
			p, e := mr.NextPart()
			if e == io.EOF {
				break
			}
			if e != nil {
				err = e
				break
			}
			if p.FormName() != "file" || p.FileName() == "" {
				p.Close()
				continue
			}
			f, err = s.st.SaveFile(r.Context(), p, p.FileName(), p.Header.Get("Content-Type"), c.name, max, want)
			p.Close()
			break
		}
		if f == nil && err == nil {
			writeErr(w, 400, `field "file" wajib`, nil)
			return
		}
	} else {
		name := r.URL.Query().Get("name")
		if name == "" {
			if _, p, e := mime.ParseMediaType(r.Header.Get("Content-Disposition")); e == nil {
				name = p["filename"]
			}
		}
		if strings.TrimSpace(name) == "" {
			writeErr(w, 400, "nama file wajib (?name=... atau multipart field \"file\")", nil)
			return
		}
		f, err = s.st.SaveFile(r.Context(), r.Body, name, r.Header.Get("Content-Type"), c.name, max, want)
	}
	var mbe *http.MaxBytesError
	switch {
	case errors.Is(err, store.ErrFileTooLarge) || errors.As(err, &mbe):
		writeErr(w, 413, fmt.Sprintf("ukuran file melebihi batas %d MB", max>>20), map[string]int64{"max_bytes": max})
	case errors.Is(err, store.ErrFileEmpty):
		writeErr(w, 400, "file kosong", nil)
	case errors.Is(err, store.ErrChecksum):
		writeErr(w, 422, err.Error(), nil)
	case err != nil:
		s.log.Warn("upload file", "err", err)
		writeErr(w, 500, "gagal menyimpan file (unggahan terputus?)", nil)
	default:
		writeJSON(w, 201, f)
	}
}

// fileLimits: batas lampiran (dipakai UI untuk validasi sebelum unggah).
func (s *Server) fileLimits(w http.ResponseWriter, _ *http.Request, _ caller) {
	writeJSON(w, 200, map[string]any{
		"max_file_bytes":        s.cfg.FileMaxBytes,
		"max_attachments":       s.cfg.MaxAttachments,
		"wa_max_file_bytes":     s.cfg.WAMaxFileBytes,
		"email_max_total_bytes": s.cfg.EmailMaxAttBytes,
		"wa_caption_max":        provider.WACaptionMax,
		"wa_file_as_link":       s.cfg.WAFileAsLink,
		"file_link_days":        int(s.cfg.FileLinkTTL.Hours() / 24),
		"public_url":            s.cfg.PublicURL,
		"public_url_local":      isLocalURL(s.cfg.PublicURL),
		"unused_file_ttl_hours": int(s.cfg.FileTTL.Hours()),
	})
}

func (s *Server) getFile(w http.ResponseWriter, r *http.Request, _ caller) {
	f, err := s.st.GetFile(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "file tidak ditemukan", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "gagal membaca", nil)
		return
	}
	writeJSON(w, 200, f)
}

func (s *Server) deleteFile(w http.ResponseWriter, r *http.Request, _ caller) {
	switch err := s.st.DeleteFile(r.Context(), r.PathValue("id")); {
	case errors.Is(err, store.ErrNotFound):
		writeErr(w, 404, "file tidak ditemukan", nil)
	case errors.Is(err, store.ErrFileInUse):
		writeErr(w, 409, "file sudah dipakai broadcast, tidak bisa dihapus", nil)
	case err != nil:
		writeErr(w, 500, "gagal menghapus", nil)
	default:
		w.WriteHeader(204)
	}
}

// fileContent: GET /api/v1/files/{id}/content (login/API key).
func (s *Server) fileContent(w http.ResponseWriter, r *http.Request, _ caller) {
	s.serveFile(w, r, r.PathValue("id"))
}

// signedFile: GET /files/{id}?exp=&sig= — URL bertanda tangan untuk WAHA (tanpa login).
func (s *Server) signedFile(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id := r.PathValue("id")
	if !provider.VerifyFileURL(s.cfg.SessionSecret, id, q.Get("exp"), q.Get("sig")) {
		writeErr(w, 403, "tautan file tidak valid atau kedaluwarsa", nil)
		return
	}
	s.serveFile(w, r, id)
}

// serveFile mengirim isi file dengan dukungan Range (unduhan besar bisa dilanjutkan).
func (s *Server) serveFile(w http.ResponseWriter, r *http.Request, id string) {
	f, err := s.st.GetFile(r.Context(), id)
	if err != nil {
		writeErr(w, 404, "file tidak ditemukan", nil)
		return
	}
	fh, err := os.Open(s.st.BlobPath(f))
	if err != nil {
		writeErr(w, 404, "isi file tidak ditemukan", nil)
		return
	}
	defer fh.Close()
	disp := "attachment"
	if r.URL.Query().Get("inline") == "1" {
		disp = "inline"
	}
	w.Header().Set("Content-Type", f.Mime)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s"; filename*=UTF-8''%s`, disp, asciiName(f.Name), url.PathEscape(f.Name)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	t, _ := time.Parse("2006-01-02T15:04:05.000Z", f.CreatedAt)
	http.ServeContent(w, r, f.Name, t, fh)
}

func asciiName(n string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r > 0x7e || r == '"' || r == '\\' {
			return '_'
		}
		return r
	}, n)
}

// loadAttachments memvalidasi id lampiran untuk broadcast sesuai batas tiap kanal.
func (s *Server) loadAttachments(r *http.Request, ids []string, wa, email bool) ([]store.File, []fieldErr) {
	var errs []fieldErr
	bad := func(m string) { errs = append(errs, fieldErr{-1, "attachments", m}) }
	if len(ids) > s.cfg.MaxAttachments {
		bad(fmt.Sprintf("maksimal %d lampiran", s.cfg.MaxAttachments))
		return nil, errs
	}
	var files []store.File
	var total int64
	seen := map[string]bool{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if seen[id] {
			continue
		}
		seen[id] = true
		f, err := s.st.GetFile(r.Context(), id)
		if err != nil {
			bad("file tidak ditemukan: " + id)
			continue
		}
		if wa && f.Size > s.cfg.WAMaxFileBytes && !s.cfg.WAFileAsLink {
			bad(fmt.Sprintf("%s (%s) melebihi batas WhatsApp %d MB", f.Name, humanSize(f.Size), s.cfg.WAMaxFileBytes>>20))
		}
		total += f.Size
		files = append(files, *f)
	}
	if email && total > s.cfg.EmailMaxAttBytes {
		bad(fmt.Sprintf("total lampiran %s melebihi batas email %d MB — kirim lewat WhatsApp saja atau bagikan sebagai link", humanSize(total), s.cfg.EmailMaxAttBytes>>20))
	}
	return files, errs
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

// isLocalURL: PUBLIC_URL yang tidak bisa dibuka penerima dari luar (localhost / IP privat).
func isLocalURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return true
	}
	h := u.Hostname()
	if h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".test") {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsLinkLocalUnicast()
	}
	return false
}
