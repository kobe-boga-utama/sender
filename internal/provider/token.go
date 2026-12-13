package provider

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"strconv"
	"strings"
	"time"

	"sender/internal/config"
)

// SignToken membuat token unsubscribe bertanda tangan: base64(channel|address).hmac
func SignToken(secret, channel, address string) string {
	p := base64.RawURLEncoding.EncodeToString([]byte(channel + "|" + address))
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(p))
	return p + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func VerifyToken(secret, tok string) (channel, address string, ok bool) {
	payload, sig, found := strings.CutLast(tok, ".")
	if !found {
		return
	}
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(payload))
	want := base64.RawURLEncoding.EncodeToString(m.Sum(nil))
	if !hmac.Equal([]byte(want), []byte(sig)) {
		return
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return
	}
	parts := strings.SplitN(string(raw), "|", 2)
	if len(parts) != 2 {
		return
	}
	return parts[0], parts[1], true
}

// SignFileURL membuat URL unduh lampiran yang berlaku sampai exp (dipakai WAHA).
func SignFileURL(base, secret, fileID string, exp time.Time) string {
	e := strconv.FormatInt(exp.Unix(), 10)
	return strings.TrimRight(base, "/") + "/files/" + fileID + "?exp=" + e + "&sig=" + fileSig(secret, fileID, e)
}

// VerifyFileURL memeriksa tanda tangan & masa berlaku URL lampiran.
func VerifyFileURL(secret, fileID, exp, sig string) bool {
	n, err := strconv.ParseInt(exp, 10, 64)
	if err != nil || time.Now().Unix() > n {
		return false
	}
	return hmac.Equal([]byte(fileSig(secret, fileID, exp)), []byte(sig))
}

func fileSig(secret, fileID, exp string) string {
	m := hmac.New(sha256.New, []byte("file:"+secret))
	m.Write([]byte(fileID + "|" + exp))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// UnsubscribeURL: link berhenti berlangganan bertanda tangan untuk satu alamat di satu kanal.
func UnsubscribeURL(cfg config.Config, channel, address string) string {
	return strings.TrimRight(cfg.PublicURL, "/") + "/unsubscribe?t=" + SignToken(cfg.UnsubSecret, channel, address)
}
