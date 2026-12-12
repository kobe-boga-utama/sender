package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

// File: metadata lampiran; isinya ada di disk (BlobPath).
type File struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Mime      string `json:"mime"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
	CreatedBy string `json:"created_by,omitempty"`
	CreatedAt string `json:"created_at"`
}

var (
	ErrFileTooLarge = errors.New("ukuran file melebihi batas")
	ErrFileEmpty    = errors.New("file kosong")
	ErrFileInUse    = errors.New("file dipakai broadcast")
	ErrChecksum     = errors.New("checksum tidak cocok: isi file rusak/tidak lengkap saat diunggah")
)

// BlobPath: lokasi isi file di disk.
func (s *Store) BlobPath(f *File) string { return filepath.Join(s.FilesDir, f.SHA256) }

// SaveFile menyimpan isi r ke disk secara streaming (tidak ditampung di memori),
// menghitung sha256 sambil menulis, lalu mencatat metadata. Isi > maxBytes ditolak.
// Bila wantSHA (hex) diisi dan tidak cocok dengan isi yang diterima → ErrChecksum.
// Unggahan yang terputus di tengah jalan menghasilkan error dan tidak menyisakan apa pun.
func (s *Store) SaveFile(ctx context.Context, r io.Reader, name, mimeHint, createdBy string, maxBytes int64, wantSHA string) (*File, error) {
	if err := os.MkdirAll(filepath.Join(s.FilesDir, "tmp"), 0o755); err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(filepath.Join(s.FilesDir, "tmp"), "up-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name()) // no-op setelah rename
	defer tmp.Close()

	h := sha256.New()
	head := &headBuf{max: 512}
	n, err := io.Copy(io.MultiWriter(tmp, h, head), io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if n > maxBytes {
		return nil, ErrFileTooLarge
	}
	if n == 0 {
		return nil, ErrFileEmpty
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if wantSHA != "" && !strings.EqualFold(wantSHA, sum) {
		return nil, ErrChecksum
	}
	if err := tmp.Sync(); err != nil {
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}
	return s.commitFile(ctx, tmp.Name(), name, mimeHint, createdBy, n, sum, head.b)
}

// commitFile memindahkan isi yang sudah lengkap & terverifikasi ke blob <sha256> lalu mencatat metadata.
func (s *Store) commitFile(ctx context.Context, path, name, mimeHint, createdBy string, size int64, sum string, head []byte) (*File, error) {
	f := &File{ID: NewID(), Name: CleanFileName(name), Size: size, SHA256: sum, CreatedBy: createdBy, CreatedAt: Now()}
	f.Mime = DetectMime(f.Name, mimeHint, head)
	dst := s.BlobPath(f)
	if _, err := os.Stat(dst); errors.Is(err, os.ErrNotExist) {
		if err := os.Rename(path, dst); err != nil {
			return nil, err
		}
	} // blob dengan isi sama sudah ada: cukup pakai yang lama
	_, err := s.DB.ExecContext(ctx, `INSERT INTO files(id,name,mime,size,sha256,created_by,created_at) VALUES(?,?,?,?,?,?,?)`,
		f.ID, f.Name, f.Mime, f.Size, f.SHA256, nullIf(createdBy), f.CreatedAt)
	if err != nil {
		return nil, err
	}
	return f, nil
}

type headBuf struct {
	b   []byte
	max int
}

func (h *headBuf) Write(p []byte) (int, error) {
	if r := h.max - len(h.b); r > 0 {
		h.b = append(h.b, p[:min(r, len(p))]...)
	}
	return len(p), nil
}

const fileCols = `id,name,mime,size,sha256,COALESCE(created_by,''),created_at`

func scanFile(r scanner) (*File, error) {
	var f File
	if err := r.Scan(&f.ID, &f.Name, &f.Mime, &f.Size, &f.SHA256, &f.CreatedBy, &f.CreatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &f, nil
}

func (s *Store) GetFile(ctx context.Context, id string) (*File, error) {
	return scanFile(s.DB.QueryRowContext(ctx, `SELECT `+fileCols+` FROM files WHERE id=?`, id))
}

func (s *Store) queryFiles(ctx context.Context, q string, args ...any) ([]File, error) {
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []File{}
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *f)
	}
	return out, rows.Err()
}

// MessageFiles: lampiran sebuah broadcast sesuai urutan.
func (s *Store) MessageFiles(ctx context.Context, messageID string) ([]File, error) {
	return s.queryFiles(ctx, `SELECT f.id,f.name,f.mime,f.size,f.sha256,COALESCE(f.created_by,''),f.created_at
		FROM message_files mf JOIN files f ON f.id=mf.file_id WHERE mf.message_id=? ORDER BY mf.pos`, messageID)
}

// DeleteFile menghapus file yang belum dipakai broadcast mana pun.
func (s *Store) DeleteFile(ctx context.Context, id string) error {
	f, err := s.GetFile(ctx, id)
	if err != nil {
		return err
	}
	var used int
	_ = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM message_files WHERE file_id=?`, id).Scan(&used)
	if used > 0 {
		return ErrFileInUse
	}
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM files WHERE id=?`, id); err != nil {
		return err
	}
	s.removeBlobIfUnused(ctx, f.SHA256)
	return nil
}

func (s *Store) removeBlobIfUnused(ctx context.Context, sha string) {
	var n int
	if s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM files WHERE sha256=?`, sha).Scan(&n) == nil && n == 0 {
		_ = os.Remove(filepath.Join(s.FilesDir, sha))
	}
}

// PurgeFiles menghapus file yang tidak dipakai broadcast mana pun dan lebih tua dari ttl,
// beserta sisa unggahan yang gagal di folder tmp. Mengembalikan jumlah file yang dihapus.
func (s *Store) PurgeFiles(ctx context.Context, ttl time.Duration) (int, error) {
	cut := TS(time.Now().Add(-ttl))
	rows, err := s.DB.QueryContext(ctx, `DELETE FROM files WHERE created_at<? AND id NOT IN (SELECT file_id FROM message_files) RETURNING sha256`, cut)
	if err != nil {
		return 0, fmt.Errorf("purge files: %w", err)
	}
	var shas []string
	for rows.Next() {
		var sh string
		if rows.Scan(&sh) == nil {
			shas = append(shas, sh)
		}
	}
	iterErr := rows.Err()
	rows.Close()
	// baris yang terbaca tetap dibersihkan blob-nya walau iterasi terputus
	for _, sh := range shas {
		s.removeBlobIfUnused(ctx, sh)
	}
	if ents, err := os.ReadDir(filepath.Join(s.FilesDir, "tmp")); err == nil {
		for _, e := range ents {
			if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > 24*time.Hour {
				_ = os.Remove(filepath.Join(s.FilesDir, "tmp", e.Name()))
			}
		}
	}
	upErr := s.purgeUploads(ctx, 24*time.Hour)
	if iterErr != nil {
		return len(shas), fmt.Errorf("purge files: %w", iterErr)
	}
	if upErr != nil {
		return len(shas), fmt.Errorf("purge uploads: %w", upErr)
	}
	return len(shas), nil
}

// SetPartsSent mencatat jumlah bagian pesan WA (teks/file) yang sudah terkirim.
func (s *Store) SetPartsSent(ctx context.Context, deliveryID string, n int) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE deliveries SET parts_sent=? WHERE id=? AND status='sending'`, n, deliveryID)
	return err
}

// ExtendLock memperpanjang klaim delivery (mis. untuk kirim file besar).
func (s *Store) ExtendLock(ctx context.Context, deliveryID string, d time.Duration) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE deliveries SET locked_until=? WHERE id=? AND status='sending'`, TS(time.Now().Add(d)), deliveryID)
	return err
}

// CleanFileName: nama file aman untuk header email / WhatsApp.
func CleanFileName(name string) string {
	name = filepath.Base(strings.ReplaceAll(strings.TrimSpace(name), `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '"' || r == '/' {
			return -1
		}
		return r
	}, name)
	if name == "" || name == "." || name == ".." {
		name = "file"
	}
	if r := []rune(name); len(r) > 150 {
		ext := filepath.Ext(name)
		if len([]rune(ext)) > 20 {
			ext = ""
		}
		name = string(r[:150-len([]rune(ext))]) + ext
	}
	return name
}

// jenis file kantor umum yang tidak ada di tabel MIME bawaan Go (image alpine tanpa /etc/mime.types)
var extMime = map[string]string{
	".pdf":  "application/pdf",
	".doc":  "application/msword",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xls":  "application/vnd.ms-excel",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".ppt":  "application/vnd.ms-powerpoint",
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".csv":  "text/csv",
	".txt":  "text/plain",
	".zip":  "application/zip",
	".rar":  "application/vnd.rar",
	".7z":   "application/x-7z-compressed",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".gif":  "image/gif",
	".webp": "image/webp",
	".mp4":  "video/mp4",
	".mp3":  "audio/mpeg",
	".ogg":  "audio/ogg",
}

// DetectMime: dari ekstensi nama file, lalu hint klien, lalu isi (sniff).
func DetectMime(name, hint string, head []byte) string {
	ext := strings.ToLower(filepath.Ext(name))
	if m, ok := extMime[ext]; ok {
		return m
	}
	if m := mime.TypeByExtension(ext); m != "" {
		return strings.Split(m, ";")[0]
	}
	if hint = strings.TrimSpace(strings.Split(hint, ";")[0]); hint != "" && hint != "application/octet-stream" {
		return hint
	}
	return strings.Split(http.DetectContentType(head), ";")[0]
}
