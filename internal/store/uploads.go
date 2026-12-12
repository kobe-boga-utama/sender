package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Upload: sesi unggahan bertahap (resumable). Offset = byte yang sudah diterima utuh di server.
type Upload struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	MimeHint  string `json:"-"`
	Size      int64  `json:"size"`
	Offset    int64  `json:"offset"`
	SHA256    string `json:"sha256,omitempty"`
	FileID    string `json:"file_id,omitempty"` // terisi bila sudah selesai
	CreatedBy string `json:"-"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

var (
	ErrUploadBusy = errors.New("potongan lain untuk unggahan ini sedang diterima")
	ErrNotDone    = errors.New("unggahan belum lengkap")
)

// OffsetError: klien mengirim potongan dari posisi yang salah; Current = posisi yang benar.
type OffsetError struct{ Current int64 }

func (e *OffsetError) Error() string {
	return fmt.Sprintf("offset tidak cocok, lanjutkan dari %d", e.Current)
}

// kunci per sesi agar dua potongan untuk sesi yang sama tidak ditulis bersamaan
var uploadLocks sync.Map

func (s *Store) uploadPath(id string) string { return filepath.Join(s.FilesDir, "uploads", id) }

// CreateUpload membuka sesi unggahan bertahap; isi belum ada (offset 0).
func (s *Store) CreateUpload(ctx context.Context, name, mimeHint string, size int64, sha, createdBy string) (*Upload, error) {
	if err := os.MkdirAll(filepath.Join(s.FilesDir, "uploads"), 0o755); err != nil {
		return nil, err
	}
	now := Now()
	u := &Upload{ID: NewID(), Name: CleanFileName(name), MimeHint: mimeHint, Size: size, SHA256: strings.ToLower(sha),
		CreatedBy: createdBy, CreatedAt: now, UpdatedAt: now}
	fh, err := os.OpenFile(s.uploadPath(u.ID), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	fh.Close()
	_, err = s.DB.ExecContext(ctx, `INSERT INTO uploads(id,name,mime_hint,size,sha256,created_by,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)`,
		u.ID, u.Name, u.MimeHint, u.Size, u.SHA256, nullIf(createdBy), now, now)
	if err != nil {
		os.Remove(s.uploadPath(u.ID))
		return nil, err
	}
	return u, nil
}

// GetUpload: sesi beserta offset terkini (ukuran isi yang sudah tersimpan).
func (s *Store) GetUpload(ctx context.Context, id string) (*Upload, error) {
	var u Upload
	err := s.DB.QueryRowContext(ctx, `SELECT id,name,mime_hint,size,sha256,COALESCE(file_id,''),COALESCE(created_by,''),created_at,updated_at FROM uploads WHERE id=?`, id).
		Scan(&u.ID, &u.Name, &u.MimeHint, &u.Size, &u.SHA256, &u.FileID, &u.CreatedBy, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	if u.FileID != "" {
		u.Offset = u.Size
		return &u, nil
	}
	fi, err := os.Stat(s.uploadPath(id))
	if err != nil {
		return nil, ErrNotFound
	}
	u.Offset = fi.Size()
	return &u, nil
}

// AppendUpload menulis satu potongan mulai di offset. Aturan agar isi tidak pernah rusak:
//   - offset harus sama dengan yang sudah tersimpan (selain itu *OffsetError berisi posisi yang benar);
//   - bila chunkSHA (32 byte) diberikan, potongan diverifikasi; tidak cocok/terputus → dibuang seluruhnya;
//   - tanpa chunkSHA, potongan yang terputus tetap disimpan sampai byte terakhir yang diterima utuh
//     (TCP menjamin urutan), jadi klien cukup melanjutkan dari offset baru;
//   - isi melebihi ukuran yang dijanjikan → ErrFileTooLarge, potongan dibuang.
//
// Mengembalikan offset baru.
func (s *Store) AppendUpload(ctx context.Context, u *Upload, offset int64, r io.Reader, chunkSHA []byte) (int64, error) {
	mu, _ := uploadLocks.LoadOrStore(u.ID, &sync.Mutex{})
	if !mu.(*sync.Mutex).TryLock() {
		return 0, ErrUploadBusy
	}
	defer mu.(*sync.Mutex).Unlock()

	fh, err := os.OpenFile(s.uploadPath(u.ID), os.O_WRONLY, 0)
	if err != nil {
		return 0, ErrNotFound
	}
	defer fh.Close()
	fi, err := fh.Stat()
	if err != nil {
		return 0, err
	}
	cur := fi.Size()
	if offset != cur {
		return cur, &OffsetError{Current: cur}
	}
	if _, err := fh.Seek(cur, io.SeekStart); err != nil {
		return cur, err
	}
	h := sha256.New()
	n, cerr := io.Copy(io.MultiWriter(fh, h), io.LimitReader(r, u.Size-cur+1))
	rollback := func() { _ = fh.Truncate(cur) }
	switch {
	case cur+n > u.Size:
		rollback()
		return cur, ErrFileTooLarge
	case chunkSHA != nil && cerr != nil:
		rollback() // potongan tidak lengkap tidak bisa diverifikasi
		return cur, cerr
	case chunkSHA != nil && !bytes.Equal(chunkSHA, h.Sum(nil)):
		rollback()
		return cur, ErrChecksum
	}
	if err := fh.Sync(); err != nil {
		rollback()
		return cur, err
	}
	_, _ = s.DB.ExecContext(ctx, `UPDATE uploads SET updated_at=? WHERE id=?`, Now(), u.ID)
	return cur + n, cerr
}

// FinishUpload memverifikasi isi lengkap (ukuran + sha256 bila dijanjikan) lalu menjadikannya File.
// Checksum tidak cocok → sesi dihapus dan ErrChecksum (klien harus mengulang dari awal).
func (s *Store) FinishUpload(ctx context.Context, u *Upload) (*File, error) {
	mu, _ := uploadLocks.LoadOrStore(u.ID, &sync.Mutex{})
	if !mu.(*sync.Mutex).TryLock() {
		return nil, ErrUploadBusy
	}
	defer mu.(*sync.Mutex).Unlock()

	path := s.uploadPath(u.ID)
	fh, err := os.Open(path)
	if err != nil {
		return nil, ErrNotFound
	}
	h := sha256.New()
	head := &headBuf{max: 512}
	n, err := io.Copy(io.MultiWriter(h, head), fh)
	fh.Close()
	if err != nil {
		return nil, err
	}
	if n != u.Size {
		return nil, ErrNotDone
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if u.SHA256 != "" && u.SHA256 != sum {
		s.DeleteUpload(ctx, u.ID)
		return nil, ErrChecksum
	}
	f, err := s.commitFile(ctx, path, u.Name, u.MimeHint, u.CreatedBy, n, sum, head.b)
	if err != nil {
		return nil, err
	}
	os.Remove(path) // bila blob sudah ada (rename tidak terjadi)
	_, _ = s.DB.ExecContext(ctx, `UPDATE uploads SET file_id=?, updated_at=? WHERE id=?`, f.ID, Now(), u.ID)
	u.FileID, u.Offset = f.ID, u.Size
	return f, nil
}

// DeleteUpload membatalkan sesi dan membuang isi sementaranya.
func (s *Store) DeleteUpload(ctx context.Context, id string) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM uploads WHERE id=?`, id)
	if err != nil {
		return err
	}
	os.Remove(s.uploadPath(id))
	uploadLocks.Delete(id)
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// purgeUploads: sesi yang ditinggalkan (tidak disentuh selama ttl) beserta isi yatim di folder uploads.
// Bila pembacaan hasil DELETE terputus, file yang tertinggal tetap dibersihkan oleh pemindaian folder di
// bawah (sesinya sudah tidak ada di DB); error-nya dikembalikan.
func (s *Store) purgeUploads(ctx context.Context, ttl time.Duration) error {
	rows, err := s.DB.QueryContext(ctx, `DELETE FROM uploads WHERE updated_at<? RETURNING id`, TS(time.Now().Add(-ttl)))
	if err == nil {
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				os.Remove(s.uploadPath(id))
			}
		}
		err = rows.Err()
		rows.Close()
	}
	ents, dirErr := os.ReadDir(filepath.Join(s.FilesDir, "uploads"))
	if dirErr != nil {
		return err
	}
	for _, e := range ents {
		info, err := e.Info()
		if err != nil || time.Since(info.ModTime()) < ttl {
			continue
		}
		var n int
		if s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM uploads WHERE id=?`, e.Name()).Scan(&n) == nil && n == 0 {
			os.Remove(filepath.Join(s.FilesDir, "uploads", e.Name()))
		}
	}
	return err
}
