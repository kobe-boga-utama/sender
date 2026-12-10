package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
)

// ErrKeyNotStored: key dibuat sebelum penyimpanan terenkripsi, atau secret berubah.
var ErrKeyNotStored = errors.New("key ini tidak tersimpan (dibuat sebelum fitur salin, atau APIKEY_SECRET berubah); buat key baru lalu cabut yang lama")

// SetKeySecret mengaktifkan penyimpanan key terenkripsi (AES-256-GCM).
func (s *Store) SetKeySecret(secret string) {
	sum := sha256.Sum256([]byte("sender-apikey:" + secret))
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		return
	}
	s.aead, _ = cipher.NewGCM(block)
}

func (s *Store) sealKey(key string) any {
	if s.aead == nil {
		return nil
	}
	nonce := make([]byte, s.aead.NonceSize())
	_, _ = rand.Read(nonce)
	return base64.StdEncoding.EncodeToString(s.aead.Seal(nonce, nonce, []byte(key), nil))
}

func (s *Store) openKey(enc string) (string, error) {
	b, err := base64.StdEncoding.DecodeString(enc)
	if s.aead == nil || err != nil || len(b) < s.aead.NonceSize() {
		return "", ErrKeyNotStored
	}
	n := s.aead.NonceSize()
	pt, err := s.aead.Open(nil, b[:n], b[n:], nil)
	if err != nil {
		return "", ErrKeyNotStored
	}
	return string(pt), nil
}

// RevealAPIKey mengembalikan key utuh milik key aktif dengan id tersebut.
func (s *Store) RevealAPIKey(ctx context.Context, id string) (string, error) {
	var enc sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT key_enc FROM api_keys WHERE id=? AND revoked_at IS NULL`, id).Scan(&enc)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	} else if err != nil {
		return "", err
	}
	if !enc.Valid {
		return "", ErrKeyNotStored
	}
	return s.openKey(enc.String)
}
