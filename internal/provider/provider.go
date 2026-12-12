// Package provider: pengirim pesan ke layanan luar.
//
//	waha.go       WhatsApp lewat WAHA (pesan, sesi, QR)
//	waha_mock.go  WhatsApp tiruan untuk dev (WAHA_URL kosong)
//	attach.go     lampiran: WA (sendFile/link) dan email (MIME)
//	groups.go     grup & komunitas WhatsApp
//	email.go      Email lewat SMTP (koneksi, AUTH, kirim, klasifikasi error)
//	dsn.go        parser laporan bounce email (DSN)
//	token.go      token unsubscribe & URL file bertanda tangan
//
// File ini memuat tipe yang dipakai bersama semua layanan.
package provider

import (
	"context"

	"sender/internal/store"
)

// SendError membedakan error permanen (tidak di-retry) dan sementara.
type SendError struct {
	Permanent bool
	Bounce    bool // email: alamat penerima ditolak permanen (hard bounce) → alamat di-opt-out
	Err       error
}

func (e *SendError) Error() string { return e.Err.Error() }
func (e *SendError) Unwrap() error { return e.Err }

type Sender interface {
	Send(ctx context.Context, d *store.Delivery) (providerID string, err error)
}

// SessionChecker dipakai worker WA untuk berhenti saat sesi WAHA putus.
type SessionChecker interface {
	SessionStatus(ctx context.Context, session string) (string, error)
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
