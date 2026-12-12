package api

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"sender/internal/provider"
	"sender/internal/store"
	"sender/internal/validate"
)

// ---------- opt-out ----------

var optOutReasons = []string{store.OptOutUnsubscribe, store.OptOutStop, store.OptOutBounce, store.OptOutManual}

// normalizeAddress: alamat per kanal (nomor E.164 tanpa '+', email huruf kecil).
func (s *Server) normalizeAddress(channel, addr string) (string, bool) {
	switch channel {
	case "wa":
		return validate.NormalizePhone(addr, s.cfg.CountryCode)
	case "email":
		return validate.NormalizeEmail(addr)
	}
	return "", false
}

// listOptOuts: GET /api/v1/optouts?channel=&reason=&q=&limit=&offset=
func (s *Server) listOptOuts(w http.ResponseWriter, r *http.Request, _ caller) {
	l, o := page(r)
	q := r.URL.Query()
	items, total, err := s.st.ListOptOuts(r.Context(), q.Get("channel"), q.Get("reason"), q.Get("q"), l, o)
	if err != nil {
		writeErr(w, 500, "gagal membaca", nil)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items, "total": total})
}

// addOptOut: POST /api/v1/optouts {channel, address} — blokir alamat secara manual.
func (s *Server) addOptOut(w http.ResponseWriter, r *http.Request, c caller) {
	var in struct{ Channel, Address string }
	if json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&in) != nil {
		writeErr(w, 400, "JSON tidak valid", nil)
		return
	}
	addr, ok := s.normalizeAddress(in.Channel, in.Address)
	if !ok {
		writeErr(w, 400, "channel (wa|email) dan alamat yang valid wajib", nil)
		return
	}
	if err := s.st.AddOptOut(r.Context(), in.Channel, addr, store.OptOutManual); err != nil {
		writeErr(w, 500, "gagal menyimpan", nil)
		return
	}
	s.audit(r, c, "optout.add", in.Channel+":"+validate.Mask(addr), nil)
	writeJSON(w, 201, map[string]string{"channel": in.Channel, "address": addr})
}

// removeOptOut: DELETE /api/v1/optouts/{channel}/{address} — alamat boleh dikirimi lagi.
func (s *Server) removeOptOut(w http.ResponseWriter, r *http.Request, c caller) {
	ch := r.PathValue("channel")
	addr, ok := s.normalizeAddress(ch, r.PathValue("address"))
	if !ok {
		writeErr(w, 400, "alamat tidak valid", nil)
		return
	}
	if err := s.st.RemoveOptOut(r.Context(), ch, addr); errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "alamat tidak ada di daftar opt-out", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "gagal menghapus", nil)
		return
	}
	s.audit(r, c, "optout.remove", ch+":"+validate.Mask(addr), nil)
	w.WriteHeader(http.StatusNoContent)
}

// ---------- webhook bounce ----------

// bounceWebhook: POST /webhooks/bounce — laporan bounce email asinkron.
//
// Auth: header X-Webhook-Token, "Authorization: Bearer <token>", atau Basic auth (password = token) =
// BOUNCE_WEBHOOK_SECRET; kosong = webhook nonaktif (404). Token di query string (?token=) sengaja tidak
// diterima karena ikut tercatat di access log proxy.
// Body:
//   - JSON: {"email","type":"hard|soft","reason","message_id"}, array-nya, atau {"bounces":[…]}
//   - email bounce mentah (DSN, multipart/report) — mis. diteruskan dari mailbox Return-Path lewat pipe.
func (s *Server) bounceWebhook(w http.ResponseWriter, r *http.Request) {
	if s.cfg.BounceSecret == "" {
		writeErr(w, 404, "webhook bounce nonaktif (BOUNCE_WEBHOOK_SECRET kosong)", nil)
		return
	}
	tok := r.Header.Get("X-Webhook-Token")
	if tok == "" {
		if _, p, ok := r.BasicAuth(); ok {
			tok = p
		} else if a := r.Header.Get("Authorization"); len(a) > 7 && strings.EqualFold(a[:7], "bearer ") {
			tok = strings.TrimSpace(a[7:])
		}
	}
	if subtle.ConstantTimeCompare([]byte(tok), []byte(s.cfg.BounceSecret)) != 1 {
		writeErr(w, 401, "token webhook salah", nil)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 10<<20))
	if err != nil {
		writeErr(w, 400, "body tidak terbaca", nil)
		return
	}
	var items []provider.DSNBounce
	if t := bytes.TrimSpace(body); len(t) > 0 && (t[0] == '{' || t[0] == '[') {
		items, err = parseBounceJSON(t)
	} else {
		items, err = provider.ParseDSN(body)
	}
	if err != nil {
		writeErr(w, 400, err.Error(), nil)
		return
	}
	out := []*store.BounceResult{}
	for _, b := range items {
		addr, ok := validate.NormalizeEmail(b.Address)
		if !ok && strings.TrimSpace(b.MessageID) == "" {
			continue
		}
		res, err := s.st.RecordBounce(r.Context(), store.Bounce{MessageID: b.MessageID, Address: addr, Kind: b.Kind, Reason: b.Reason})
		if err != nil {
			s.log.Error("catat bounce", "err", err)
			writeErr(w, 500, "gagal mencatat bounce", nil)
			return
		}
		out = append(out, res)
		if res.Suppressed {
			_ = s.st.Audit(r.Context(), "system", "system", "optout.bounce", validate.Mask(res.Address),
				map[string]string{"delivery_id": res.DeliveryID, "reason": b.Reason}, s.clientIP(r))
		}
		s.log.Info("bounce", "kind", res.Kind, "to", validate.Mask(res.Address), "delivery", res.DeliveryID)
	}
	writeJSON(w, 200, map[string]any{"processed": len(out), "items": out})
}

func parseBounceJSON(b []byte) ([]provider.DSNBounce, error) {
	var items []provider.DSNBounce
	if b[0] == '[' {
		if err := json.Unmarshal(b, &items); err != nil {
			return nil, errors.New("JSON tidak valid")
		}
	} else {
		var one struct {
			provider.DSNBounce
			Bounces []provider.DSNBounce `json:"bounces"`
		}
		if err := json.Unmarshal(b, &one); err != nil {
			return nil, errors.New("JSON tidak valid")
		}
		items = one.Bounces
		if len(items) == 0 {
			items = []provider.DSNBounce{one.DSNBounce}
		}
	}
	for i := range items {
		if items[i].Kind != "soft" {
			items[i].Kind = "hard"
		}
	}
	return items, nil
}
