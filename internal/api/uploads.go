package api

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"sender/internal/store"
)

// Unggahan bertahap (resumable) untuk koneksi tidak stabil / file besar:
//
//	POST   /api/v1/uploads        {name, size, mime?, sha256?} → sesi {id, offset:0, chunk_size}
//	PATCH  /api/v1/uploads/{id}   header Upload-Offset: N (+ opsional Upload-Checksum: sha256 <base64>)
//	                              body = potongan isi → {offset} ; potongan terakhir → 201 {file}
//	GET    /api/v1/uploads/{id}   → {offset} : posisi untuk melanjutkan setelah koneksi putus
//	DELETE /api/v1/uploads/{id}   batalkan
//
// Server tidak pernah menyimpan isi yang rusak: offset salah ditolak (409), potongan yang checksum-nya
// tidak cocok dibuang (422), dan file hanya jadi lampiran setelah ukuran + sha256 lengkap terverifikasi.

// UploadChunkSize: saran ukuran potongan untuk klien.
const UploadChunkSize = 8 << 20

func isHexSHA(s string) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == 32
}

func (s *Server) createUpload(w http.ResponseWriter, r *http.Request, c caller) {
	var in struct {
		Name   string `json:"name"`
		Size   int64  `json:"size"`
		Mime   string `json:"mime"`
		SHA256 string `json:"sha256"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 1<<14)).Decode(&in) != nil {
		writeErr(w, 400, "body harus JSON {name, size, mime?, sha256?}", nil)
		return
	}
	in.SHA256 = strings.TrimSpace(in.SHA256)
	switch {
	case strings.TrimSpace(in.Name) == "":
		writeErr(w, 400, "name wajib", nil)
	case in.Size <= 0:
		writeErr(w, 400, "size harus > 0", nil)
	case in.Size > s.cfg.FileMaxBytes:
		writeErr(w, 413, fmt.Sprintf("ukuran file melebihi batas %d MB", s.cfg.FileMaxBytes>>20), map[string]int64{"max_bytes": s.cfg.FileMaxBytes})
	case in.SHA256 != "" && !isHexSHA(in.SHA256):
		writeErr(w, 400, "sha256 harus 64 karakter hex", nil)
	default:
		u, err := s.st.CreateUpload(r.Context(), in.Name, in.Mime, in.Size, in.SHA256, c.name)
		if err != nil {
			s.log.Error("create upload", "err", err)
			writeErr(w, 500, "gagal membuat sesi unggahan", nil)
			return
		}
		writeJSON(w, 201, s.uploadView(r, u))
	}
}

func (s *Server) uploadView(r *http.Request, u *store.Upload) map[string]any {
	v := map[string]any{"id": u.ID, "name": u.Name, "size": u.Size, "offset": u.Offset, "sha256": u.SHA256,
		"complete": u.FileID != "", "chunk_size": UploadChunkSize, "created_at": u.CreatedAt, "updated_at": u.UpdatedAt}
	if u.FileID != "" {
		v["file"], _ = s.st.GetFile(r.Context(), u.FileID)
	}
	return v
}

// loadUpload: sesi milik pemanggil (sesi orang lain diperlakukan tidak ada).
func (s *Server) loadUpload(w http.ResponseWriter, r *http.Request, c caller) *store.Upload {
	u, err := s.st.GetUpload(r.Context(), r.PathValue("id"))
	if err == nil && u.CreatedBy != c.name {
		err = store.ErrNotFound
	}
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "sesi unggahan tidak ditemukan atau kedaluwarsa — mulai ulang unggahan", nil)
		return nil
	} else if err != nil {
		writeErr(w, 500, "gagal membaca sesi unggahan", nil)
		return nil
	}
	return u
}

func (s *Server) getUpload(w http.ResponseWriter, r *http.Request, c caller) {
	if u := s.loadUpload(w, r, c); u != nil {
		w.Header().Set("Upload-Offset", strconv.FormatInt(u.Offset, 10))
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, 200, s.uploadView(r, u))
	}
}

func (s *Server) deleteUpload(w http.ResponseWriter, r *http.Request, c caller) {
	if u := s.loadUpload(w, r, c); u != nil { // file yang sudah jadi tidak ikut terhapus (pakai DELETE /files/{id})
		_ = s.st.DeleteUpload(r.Context(), u.ID)
		w.WriteHeader(204)
	}
}

func (s *Server) patchUpload(w http.ResponseWriter, r *http.Request, c caller) {
	u := s.loadUpload(w, r, c)
	if u == nil {
		return
	}
	if u.FileID != "" { // sudah selesai (klien kehilangan respons terakhir): kembalikan hasil yang sama
		writeJSON(w, 201, s.uploadView(r, u))
		return
	}
	offset, err := strconv.ParseInt(r.Header.Get("Upload-Offset"), 10, 64)
	if err != nil || offset < 0 {
		writeErr(w, 400, "header Upload-Offset wajib (angka byte)", map[string]int64{"offset": u.Offset})
		return
	}
	var chunkSHA []byte
	if v := strings.TrimSpace(r.Header.Get("Upload-Checksum")); v != "" {
		alg, val, _ := strings.Cut(v, " ")
		b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(val))
		if !strings.EqualFold(alg, "sha256") || err != nil || len(b) != 32 {
			writeErr(w, 400, "Upload-Checksum harus berformat: sha256 <base64>", nil)
			return
		}
		chunkSHA = b
	}

	n, err := s.st.AppendUpload(r.Context(), u, offset, r.Body, chunkSHA)
	w.Header().Set("Upload-Offset", strconv.FormatInt(n, 10))
	var oe *store.OffsetError
	switch {
	case errors.As(err, &oe):
		writeErr(w, 409, oe.Error(), map[string]int64{"offset": oe.Current})
		return
	case errors.Is(err, store.ErrUploadBusy):
		writeErr(w, 409, err.Error(), map[string]int64{"offset": n})
		return
	case errors.Is(err, store.ErrNotFound):
		writeErr(w, 404, "sesi unggahan tidak ditemukan atau kedaluwarsa — mulai ulang unggahan", nil)
		return
	case errors.Is(err, store.ErrFileTooLarge):
		writeErr(w, 413, "isi melebihi ukuran yang didaftarkan", map[string]int64{"offset": n, "size": u.Size})
		return
	case errors.Is(err, store.ErrChecksum):
		writeErr(w, 422, "checksum potongan tidak cocok, kirim ulang potongan ini", map[string]int64{"offset": n})
		return
	case err != nil:
		// biasanya koneksi klien putus di tengah potongan; klien melanjutkan dari offset ini
		s.log.Warn("upload chunk terputus", "upload", u.ID, "offset", n, "err", err)
		writeErr(w, 400, "potongan tidak diterima lengkap, lanjutkan dari offset", map[string]int64{"offset": n})
		return
	}
	if n < u.Size {
		u.Offset = n
		writeJSON(w, 200, s.uploadView(r, u))
		return
	}

	_, err = s.st.FinishUpload(r.Context(), u)
	switch {
	case errors.Is(err, store.ErrChecksum):
		writeErr(w, 422, err.Error()+" — sesi dihapus, ulangi unggahan", nil)
	case err != nil:
		s.log.Error("finish upload", "upload", u.ID, "err", err)
		writeErr(w, 500, "gagal menyelesaikan unggahan", map[string]int64{"offset": n})
	default:
		writeJSON(w, 201, s.uploadView(r, u))
	}
}
