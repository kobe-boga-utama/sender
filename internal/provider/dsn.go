package provider

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"net/textproto"
	"strings"
)

// DSNBounce: satu penerima yang gagal/tertunda di laporan DSN (RFC 3464).
type DSNBounce struct {
	Address   string `json:"email"`
	Kind      string `json:"type"` // hard | soft
	Status    string `json:"status,omitempty"`
	Reason    string `json:"reason,omitempty"`
	MessageID string `json:"message_id,omitempty"` // Message-ID email asli (bila ikut dikembalikan)
}

var ErrNotDSN = errors.New("bukan laporan bounce (DSN multipart/report delivery-status)")

// ParseDSN membaca email bounce mentah (multipart/report; report-type=delivery-status) dan mengembalikan
// penerima yang gagal (Action: failed → hard bila Status 5.x.x) atau tertunda (Action: delayed / 4.x.x → soft).
func ParseDSN(raw []byte) ([]DSNBounce, error) {
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return nil, ErrNotDSN
	}
	mt, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil || !strings.HasPrefix(mt, "multipart/") || params["boundary"] == "" {
		return nil, ErrNotDSN
	}
	var status []byte
	origID := ""
	mr := multipart.NewReader(msg.Body, params["boundary"])
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, ErrNotDSN
		}
		ct, _, _ := mime.ParseMediaType(p.Header.Get("Content-Type"))
		b, _ := io.ReadAll(io.LimitReader(p, 1<<20))
		switch ct {
		case "message/delivery-status", "message/global-delivery-status":
			status = b
		case "text/rfc822-headers", "message/rfc822", "message/global-headers", "message/global":
			h, _ := textproto.NewReader(bufio.NewReader(bytes.NewReader(append(b, '\r', '\n', '\r', '\n')))).ReadMIMEHeader()
			if id := strings.TrimSpace(h.Get("Message-Id")); id != "" {
				origID = id
			}
		}
	}
	if status == nil {
		return nil, ErrNotDSN
	}
	var out []DSNBounce
	// delivery-status: blok per-message lalu blok per-recipient, dipisah baris kosong
	for _, block := range splitBlocks(status) {
		h, _ := textproto.NewReader(bufio.NewReader(bytes.NewReader(append(block, '\r', '\n', '\r', '\n')))).ReadMIMEHeader()
		rcpt := h.Get("Final-Recipient")
		if rcpt == "" {
			rcpt = h.Get("Original-Recipient")
		}
		if rcpt == "" {
			continue
		}
		if _, addr, ok := strings.Cut(rcpt, ";"); ok {
			rcpt = addr
		}
		rcpt = strings.ToLower(strings.Trim(strings.TrimSpace(rcpt), "<>"))
		action := strings.ToLower(strings.TrimSpace(h.Get("Action")))
		st := strings.TrimSpace(h.Get("Status"))
		var kind string
		switch {
		case action == "failed" && !strings.HasPrefix(st, "4"):
			kind = "hard"
		case action == "failed", action == "delayed":
			kind = "soft"
		default:
			continue // delivered / relayed / expanded
		}
		reason := strings.TrimSpace(h.Get("Diagnostic-Code"))
		if _, d, ok := strings.Cut(reason, ";"); ok {
			reason = strings.TrimSpace(d)
		}
		if reason == "" {
			reason = st
		}
		out = append(out, DSNBounce{Address: rcpt, Kind: kind, Status: st, Reason: reason, MessageID: origID})
	}
	return out, nil
}

func splitBlocks(b []byte) [][]byte {
	b = bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
	var out [][]byte
	for _, part := range bytes.Split(b, []byte("\n\n")) {
		if p := bytes.TrimSpace(part); len(p) > 0 {
			out = append(out, bytes.ReplaceAll(p, []byte("\n"), []byte("\r\n")))
		}
	}
	return out
}
