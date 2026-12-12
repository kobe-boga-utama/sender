package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"sender/internal/store"
	"sender/internal/validate"
)

type recipient struct {
	Name     string            `json:"name"`
	Phone    string            `json:"phone"`
	Email    string            `json:"email"`
	Group    string            `json:"group"`    // WA: id grup (120363…@g.us), pengganti phone
	Mentions []string          `json:"mentions"` // WA: nomor/JID yang di-mention, atau "all" (semua anggota grup)
	Vars     map[string]string `json:"vars"`

	contactID string // diisi bila penerima berasal dari buku kontak
}

type createReq struct {
	Channels    []string    `json:"channels"`
	Recipients  []recipient `json:"recipients"`
	TemplateID  string      `json:"template_id"`
	Subject     string      `json:"subject"`
	Body        string      `json:"body"`
	Format      string      `json:"format"`     // text | html (email)
	WABody      string      `json:"wa_body"`    // opsional: isi khusus WhatsApp
	WASession   string      `json:"wa_session"` // opsional: sesi WAHA pengirim; kosong = sesi bawaan
	ScheduledAt *string     `json:"scheduled_at"`
	Attachments []string    `json:"attachments"`  // id file dari POST /api/v1/files
	Contacts    *contactSel `json:"contacts"`     // opsional: penerima dari buku kontak (tags / ids)
	CallbackURL string      `json:"callback_url"` // opsional: POST status delivery/broadcast ke URL ini
}

type fieldErr struct {
	Index int    `json:"index"` // -1 = level request
	Field string `json:"field"`
	Error string `json:"error"`
}

func (s *Server) createMessage(w http.ResponseWriter, r *http.Request, c caller) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 32<<20))
	if err != nil {
		writeErr(w, 400, "body tidak terbaca", nil)
		return
	}
	var req createReq
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	if err := dec.Decode(&req); err != nil {
		writeErr(w, 400, "JSON tidak valid", err.Error())
		return
	}
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	idem := strings.TrimSpace(r.Header.Get("Idempotency-Key"))

	// FR-04: idempotensi
	if idem != "" {
		if prev, err := s.st.FindByIdem(r.Context(), idem); err == nil {
			if prev.RequestHash != hash {
				writeErr(w, 409, "Idempotency-Key sama dengan isi berbeda", nil)
				return
			}
			writeJSON(w, 202, acceptedBody(prev))
			return
		}
	}

	if len(req.Recipients) > s.cfg.MaxRecipient {
		writeErr(w, 413, "penerima melebihi batas per request", map[string]int{"max": s.cfg.MaxRecipient})
		return
	}
	var errs []fieldErr
	bad := func(i int, f, m string) { errs = append(errs, fieldErr{i, f, m}) }

	// penerima dari buku kontak ditambahkan setelah penerima eksplisit (index error melanjutkan urutan)
	fromContacts, cerrs := s.contactRecipients(r.Context(), req.Contacts)
	errs = append(errs, cerrs...)
	req.Recipients = append(req.Recipients, fromContacts...)
	if len(req.Recipients) > s.cfg.MaxRecipient {
		writeErr(w, 413, "penerima (termasuk dari kontak) melebihi batas per request", map[string]int{"max": s.cfg.MaxRecipient, "total": len(req.Recipients)})
		return
	}
	callbackURL, e := checkCallbackURL(req.CallbackURL, s.cfg.CallbackBlockPrivate)
	if e != "" {
		bad(-1, "callback_url", e)
	}

	chSet := map[string]bool{}
	for _, ch := range req.Channels {
		if ch != "wa" && ch != "email" {
			bad(-1, "channels", "channel tidak dikenal: "+ch)
		}
		chSet[ch] = true
	}
	if len(chSet) == 0 {
		bad(-1, "channels", "minimal satu channel (wa, email)")
	}
	content, tplID, cerrs := s.resolveContent(r.Context(), contentReq{req.TemplateID, req.Subject, req.Body, req.Format, req.WABody}, chSet["wa"], chSet["email"])
	for _, e := range cerrs {
		if e.Field == "body" && len(req.Attachments) > 0 {
			continue // boleh kirim file saja tanpa teks
		}
		errs = append(errs, e)
	}
	waSession := strings.TrimSpace(req.WASession)
	if chSet["wa"] {
		if waSession == "" {
			waSession = s.cfg.WahaSession
		} else if !validSessionName(waSession) {
			bad(-1, "wa_session", "nama sesi hanya boleh huruf, angka, '-', '_', '.' (maks 64)")
		} else if e := s.checkWASession(r, waSession); e != "" {
			bad(-1, "wa_session", e)
		}
	}
	files, ferrs := s.loadAttachments(r, req.Attachments, chSet["wa"], chSet["email"])
	errs = append(errs, ferrs...)
	if len(req.Recipients) == 0 {
		bad(-1, "recipients", "minimal satu penerima")
	}
	var sched time.Time
	status := "processing"
	if req.ScheduledAt != nil && *req.ScheduledAt != "" {
		t, err := time.Parse(time.RFC3339, *req.ScheduledAt)
		if err != nil {
			bad(-1, "scheduled_at", "format RFC3339 diperlukan")
		} else if t.After(time.Now().Add(5 * time.Second)) {
			sched, status = t, "scheduled"
		}
	}

	msgID := store.NewID()
	now := store.Now()
	next := now
	if !sched.IsZero() {
		next = store.TS(sched)
	}
	var ds []store.Delivery
	counts := map[string]int{"wa": 0, "email": 0, "skipped": 0}
	// satu alamat per kanal hanya dikirimi sekali: penerima eksplisit yang juga cocok dengan tag/id kontak
	// (atau tertulis dua kali) tidak mendapat pesan ganda. Yang pertama menang (penerima eksplisit dulu).
	seenAddr := map[string]bool{}
	dupes := 0

	for i, rc := range req.Recipients {
		vars := map[string]string{"nama": rc.Name, "name": rc.Name}
		for k, v := range rc.Vars {
			vars[k] = v
		}
		for _, ch := range []string{"wa", "email"} {
			if !chSet[ch] {
				continue
			}
			var addr, sess, name string
			var mentions []string
			rvars := vars
			if ch == "wa" {
				var terrs []fieldErr
				addr, mentions, name, terrs = s.waTarget(r.Context(), waSession, rc)
				for _, e := range terrs {
					bad(i, e.Field, e.Error)
				}
				if len(terrs) > 0 {
					continue
				}
				sess, rvars = waSession, waVars(vars, mentions, name)
			} else if strings.TrimSpace(rc.Email) != "" {
				var ok bool
				if addr, ok = validate.NormalizeEmail(rc.Email); !ok {
					bad(i, "email", "alamat email tidak valid")
					continue
				}
			}
			if addr != "" {
				if k := ch + "\x00" + addr; seenAddr[k] {
					dupes++
					continue
				} else {
					seenAddr[k] = true
				}
			}
			if rc.Name != "" || name == "" {
				name = rc.Name
			}
			rd := content.Render(ch, rvars)
			if len(mentions) > 0 {
				rd.Body = validate.ApplyMentions(rd.Body, mentions)
			}
			d := store.Delivery{ID: store.NewID(), MessageID: msgID, Name: name, Channel: ch, Address: addr, Session: sess, Mentions: mentions, ContactID: rc.contactID,
				Subject: rd.Subject, Format: rd.Format, RenderedBody: rd.Body, Status: "queued", NextAttemptAt: next, CreatedAt: now}
			switch {
			case addr == "":
				d.Status, d.LastError, d.NextAttemptAt = "skipped", "tanpa alamat untuk channel ini", ""
				d.Address = "-"
				counts["skipped"]++
			case s.st.OptedOut(r.Context(), ch, addr):
				d.Status, d.LastError, d.NextAttemptAt = "skipped", "opted_out", ""
				counts["skipped"]++
			default:
				counts[ch]++
			}
			ds = append(ds, d)
		}
	}
	if len(errs) > 0 {
		if len(errs) > 100 {
			errs = errs[:100]
		}
		writeErr(w, 400, "validasi gagal", errs)
		return
	}

	m := &store.Message{ID: msgID, Source: c.source, CreatedBy: c.name, Channels: req.Channels, TemplateID: tplID,
		Subject: content.Subject, Body: content.Body, WABody: content.WABody, Format: content.Format, Status: status, CreatedAt: now,
		RequestHash: hash, IdemKey: idem, Attachments: files, CallbackURL: callbackURL}
	if !sched.IsZero() {
		m.ScheduledAt = store.TS(sched)
	}
	if err := s.st.CreateMessage(r.Context(), m, ds); err != nil {
		if idem != "" && strings.Contains(err.Error(), "UNIQUE") { // request paralel dengan key yang sama
			if prev, e := s.st.FindByIdem(r.Context(), idem); e == nil && prev.RequestHash == hash {
				writeJSON(w, 202, acceptedBody(prev))
				return
			}
			writeErr(w, 409, "Idempotency-Key sama dengan isi berbeda", nil)
			return
		}
		s.log.Error("create message", "err", err)
		writeErr(w, 500, "gagal menyimpan", nil)
		return
	}
	_ = s.st.RefreshMessage(r.Context(), msgID)
	if counts["wa"]+counts["email"] == 0 {
		status = "completed" // semua penerima dilewati
	}
	s.audit(r, c, "message.create", msgID, map[string]any{"channels": req.Channels, "recipients": len(req.Recipients),
		"from_contacts": len(fromContacts), "duplicates": dupes, "deliveries": counts, "scheduled_at": m.ScheduledAt, "template_id": tplID, "callback": callbackURL != ""})
	writeJSON(w, 202, map[string]any{"message_id": msgID, "status": status, "deliveries": counts})
}

func validSessionName(n string) bool {
	if n == "" || len(n) > 64 {
		return false
	}
	for _, c := range n {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
			return false
		}
	}
	return true
}

// checkWASession memastikan sesi ada di WAHA; kosong = valid. Bila WAHA tak terjangkau,
// pesan tetap diterima (antrean menunggu sesi WORKING).
func (s *Server) checkWASession(r *http.Request, name string) string {
	if s.waha == nil || name == s.cfg.WahaSession {
		return ""
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	_, _, sess, err := s.waha.Overview(ctx)
	if err != nil {
		return ""
	}
	for _, x := range sess {
		if x.Name == name {
			return ""
		}
	}
	return "sesi WAHA tidak ditemukan: " + name
}

func acceptedBody(m *store.Message) map[string]any {
	c := map[string]int{"wa": 0, "email": 0, "skipped": 0}
	for ch, byStatus := range m.Counts {
		for st, n := range byStatus {
			if st == "skipped" {
				c["skipped"] += n
			} else {
				c[ch] += n
			}
		}
	}
	return map[string]any{"message_id": m.ID, "status": m.Status, "deliveries": c}
}

func page(r *http.Request) (limit, offset int) {
	limit, _ = strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ = strconv.Atoi(r.URL.Query().Get("offset"))
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	return limit, max(0, offset)
}

// listMessages: GET /api/v1/messages?limit=25&offset=0&status=completed,partial&from=…&to=…
// from/to: RFC3339 (mis. 2026-12-01T00:00:00+07:00) atau tanggal YYYY-MM-DD (UTC); `to` berupa tanggal = sampai akhir hari itu.
func (s *Server) listMessages(w http.ResponseWriter, r *http.Request, _ caller) {
	q := r.URL.Query()
	f := store.MessageFilter{Limit: 25}
	if n, err := strconv.Atoi(q.Get("limit")); err == nil && n > 0 {
		f.Limit = min(n, 200)
	}
	if n, err := strconv.Atoi(q.Get("offset")); err == nil && n > 0 {
		f.Offset = n
	}
	var errs []fieldErr
	for _, st := range strings.Split(q.Get("status"), ",") {
		if st = strings.TrimSpace(st); st == "" {
			continue
		}
		if !slices.Contains(store.MessageStatuses, st) {
			errs = append(errs, fieldErr{-1, "status", "status tidak dikenal: " + st + " (pilihan: " + strings.Join(store.MessageStatuses, ", ") + ")"})
			continue
		}
		f.Statuses = append(f.Statuses, st)
	}
	var err error
	if f.From, err = parseTimeParam(q.Get("from"), false); err != nil {
		errs = append(errs, fieldErr{-1, "from", err.Error()})
	}
	if f.To, err = parseTimeParam(q.Get("to"), true); err != nil {
		errs = append(errs, fieldErr{-1, "to", err.Error()})
	}
	if !f.From.IsZero() && !f.To.IsZero() && !f.From.Before(f.To) {
		errs = append(errs, fieldErr{-1, "to", "harus setelah from"})
	}
	if len(errs) > 0 {
		writeErr(w, 400, "parameter tidak valid", errs)
		return
	}
	res, err := s.st.ListMessages(r.Context(), f)
	if err != nil {
		s.log.Error("list messages", "err", err)
		writeErr(w, 500, "gagal membaca", nil)
		return
	}
	writeJSON(w, 200, map[string]any{"items": res.Items, "total": res.Total, "limit": res.Limit, "offset": res.Offset,
		"status_counts": res.StatusCounts, "retention_days": int(s.cfg.MessageTTL.Hours() / 24)})
}

// parseTimeParam: RFC3339 atau YYYY-MM-DD. Untuk batas akhir, tanggal berarti "sampai akhir hari itu".
func parseTimeParam(v string, end bool) (time.Time, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return time.Time{}, nil
	}
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t, nil
	}
	t, err := time.Parse("2006-01-02", v)
	if err != nil {
		return time.Time{}, errors.New("format waktu: RFC3339 atau YYYY-MM-DD")
	}
	if end {
		t = t.AddDate(0, 0, 1)
	}
	return t, nil
}

func (s *Server) getMessage(w http.ResponseWriter, r *http.Request, _ caller) {
	m, err := s.st.GetMessage(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "tidak ditemukan", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "gagal membaca", nil)
		return
	}
	writeJSON(w, 200, m)
}

func (s *Server) listDeliveries(w http.ResponseWriter, r *http.Request, _ caller) {
	l, o := page(r)
	q := r.URL.Query()
	items, total, err := s.st.ListDeliveries(r.Context(), r.PathValue("id"), q.Get("status"), q.Get("channel"), l, o)
	if err != nil {
		writeErr(w, 500, "gagal membaca", nil)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items, "total": total})
}

func (s *Server) cancelMessage(w http.ResponseWriter, r *http.Request, c caller) {
	id := r.PathValue("id")
	if _, err := s.st.GetMessage(r.Context(), id); err != nil {
		writeErr(w, 404, "tidak ditemukan", nil)
		return
	}
	n, err := s.st.CancelMessage(r.Context(), id)
	if err != nil {
		writeErr(w, 500, "gagal membatalkan", nil)
		return
	}
	s.audit(r, c, "message.cancel", id, map[string]int64{"cancelled": n})
	writeJSON(w, 200, map[string]any{"cancelled": n})
}

func (s *Server) retryDelivery(w http.ResponseWriter, r *http.Request, c caller) {
	mid, err := s.st.RetryDelivery(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "delivery tidak ditemukan atau bukan berstatus failed", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "gagal mengantre ulang", nil)
		return
	}
	s.audit(r, c, "delivery.retry", r.PathValue("id"), map[string]string{"message_id": mid})
	writeJSON(w, 200, map[string]bool{"queued": true})
}

func (s *Server) retryFailed(w http.ResponseWriter, r *http.Request, c caller) {
	n, err := s.st.RetryFailed(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, 500, "gagal mengantre ulang", nil)
		return
	}
	s.audit(r, c, "message.retry_failed", r.PathValue("id"), map[string]int64{"queued": n})
	writeJSON(w, 200, map[string]any{"queued": n})
}
