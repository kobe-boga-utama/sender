package provider

import (
	"context"
	"errors"
	"strings"
	"time"

	"sender/internal/store"
)

// ---------------- WhatsApp: mock (WAHA_URL kosong) ----------------

// Mock mensimulasikan WAHA: sukses, lalu ack delivered/read lewat callback.
// Nomor berakhiran "0000" gagal permanen, "9999" gagal sementara (untuk uji retry).
type Mock struct {
	Ack     func(providerID, status string)
	Session string // nama sesi bawaan (untuk daftar sesi & grup contoh)
}

func (m *Mock) Send(ctx context.Context, d *store.Delivery) (string, error) {
	switch {
	case strings.HasSuffix(d.Address, "0000"):
		return "", &SendError{Permanent: true, Err: errors.New("mock: nomor tidak terdaftar di WhatsApp")}
	case strings.HasSuffix(d.Address, "9999"):
		return "", &SendError{Err: errors.New("mock: timeout")}
	}
	id := "mock_" + store.NewID()
	if m.Ack != nil {
		go func() {
			time.Sleep(2 * time.Second)
			m.Ack(id, "delivered")
			time.Sleep(3 * time.Second)
			m.Ack(id, "read")
		}()
	}
	return id, nil
}

func (m *Mock) SessionStatus(context.Context, string) (string, error) { return "WORKING", nil }
