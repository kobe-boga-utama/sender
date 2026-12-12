package api

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"sender/internal/store"
)

// checkCallbackURL: URL absolut http/https, maks 2048 karakter, tanpa fragment.
func checkCallbackURL(raw string) (string, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ""
	}
	if len(raw) > 2048 {
		return "", "maks 2048 karakter"
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Hostname() == "" {
		return "", "harus URL absolut http:// atau https://"
	}
	if u.User != nil {
		return "", "jangan menaruh kredensial di URL; verifikasi lewat header X-Sender-Signature"
	}
	u.Fragment = ""
	return u.String(), ""
}

// listCallbacks: GET /api/v1/messages/{id}/callbacks?status=pending|done|failed
func (s *Server) listCallbacks(w http.ResponseWriter, r *http.Request, _ caller) {
	id := r.PathValue("id")
	m, err := s.st.GetMessage(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "tidak ditemukan", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "gagal membaca", nil)
		return
	}
	l, o := page(r)
	items, counts, total, err := s.st.ListCallbacks(r.Context(), id, r.URL.Query().Get("status"), l, o)
	if err != nil {
		writeErr(w, 500, "gagal membaca", nil)
		return
	}
	writeJSON(w, 200, map[string]any{"callback_url": m.CallbackURL, "items": items, "total": total, "counts": counts})
}

// retryCallbacks: POST /api/v1/messages/{id}/callbacks/retry — antre ulang callback yang gagal.
func (s *Server) retryCallbacks(w http.ResponseWriter, r *http.Request, c caller) {
	id := r.PathValue("id")
	if _, err := s.st.GetMessage(r.Context(), id); err != nil {
		writeErr(w, 404, "tidak ditemukan", nil)
		return
	}
	n, err := s.st.RetryCallbacks(r.Context(), id)
	if err != nil {
		writeErr(w, 500, "gagal mengantre ulang", nil)
		return
	}
	s.audit(r, c, "callback.retry", id, map[string]int64{"queued": n})
	writeJSON(w, 200, map[string]any{"queued": n})
}
