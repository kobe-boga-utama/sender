package api

import (
	"net"
	"net/http"
	"strconv"
	"strings"

	"sender/internal/store"
)

// audit mencatat aksi pemanggil ke audit log. Gagal mencatat hanya ditulis ke log.
func (s *Server) audit(r *http.Request, c caller, action, target string, detail any) {
	if err := s.st.Audit(r.Context(), c.name, c.source, action, target, detail, clientIP(r)); err != nil {
		s.log.Error("audit log", "action", action, "err", err)
	}
}

// clientIP: alamat peer; X-Real-IP / X-Forwarded-For hanya dipercaya bila peer-nya proxy lokal/privat
// (nginx di docker), supaya klien langsung tidak bisa memalsukan IP di audit log.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip := net.ParseIP(host); ip != nil && (ip.IsLoopback() || ip.IsPrivate()) {
		if v := strings.TrimSpace(r.Header.Get("X-Real-IP")); v != "" && net.ParseIP(v) != nil {
			return v
		}
		if v := r.Header.Get("X-Forwarded-For"); v != "" {
			first := strings.TrimSpace(strings.Split(v, ",")[0])
			if net.ParseIP(first) != nil {
				return first
			}
		}
	}
	return host
}

// listAudit: GET /api/ui/audit?action=&actor=&source=&q=&from=&to=&limit=&offset= (khusus operator UI).
func (s *Server) listAudit(w http.ResponseWriter, r *http.Request, _ caller) {
	q := r.URL.Query()
	f := store.AuditFilter{Action: strings.TrimSpace(q.Get("action")), Actor: strings.TrimSpace(q.Get("actor")),
		Source: strings.TrimSpace(q.Get("source")), Q: q.Get("q"), Limit: 50}
	if n, err := strconv.Atoi(q.Get("limit")); err == nil && n > 0 {
		f.Limit = min(n, 500)
	}
	if n, err := strconv.Atoi(q.Get("offset")); err == nil && n > 0 {
		f.Offset = n
	}
	var errs []fieldErr
	var err error
	if f.From, err = parseTimeParam(q.Get("from"), false); err != nil {
		errs = append(errs, fieldErr{-1, "from", err.Error()})
	}
	if f.To, err = parseTimeParam(q.Get("to"), true); err != nil {
		errs = append(errs, fieldErr{-1, "to", err.Error()})
	}
	if len(errs) > 0 {
		writeErr(w, 400, "parameter tidak valid", errs)
		return
	}
	items, total, err := s.st.ListAudit(r.Context(), f)
	if err != nil {
		s.log.Error("list audit", "err", err)
		writeErr(w, 500, "gagal membaca", nil)
		return
	}
	actions, _ := s.st.AuditActions(r.Context())
	writeJSON(w, 200, map[string]any{"items": items, "total": total, "limit": f.Limit, "offset": f.Offset,
		"actions": actions, "retention_days": int(s.cfg.AuditTTL.Hours() / 24)})
}
