// Package api: producer — API broadcast, webhook WAHA, unsubscribe, auth UI, dan penyajian UI.
package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"sender/internal/config"
	"sender/internal/provider"
	"sender/internal/store"
	"sender/internal/validate"
)

type Health interface {
	WAStatus() string
}

type Server struct {
	cfg     config.Config
	st      *store.Store
	log     *slog.Logger
	smtp    *provider.SMTP
	health  Health
	ui      fs.FS
	waha    *provider.Waha       // nil = mode mock
	groups  provider.GroupSource // sumber sync grup WA: WAHA, atau mock bila WAHA_URL kosong
	proxies *proxySet            // TRUSTED_PROXIES; nil = header IP klien diabaikan

	mu       sync.Mutex
	buckets  map[string]*bucket
	lastTest map[string]time.Time // cooldown tes kirim per sesi

	failMu     sync.Mutex
	failByIP   map[string]time.Time // audit login.failed terakhir per IP
	failWindow time.Time            // awal jendela 1 menit untuk batas global
	failCount  int

	loginMu    sync.Mutex
	loginTries map[string]*loginTry // percobaan login per IP (loginlimit.go)
}

// allowFailedLoginAudit: maksimal 1 catatan login.failed per IP per menit dan 20 per menit total,
// supaya login gagal beruntun (termasuk paralel) tidak membanjiri audit log.
func (s *Server) allowFailedLoginAudit(ip string) bool {
	now := time.Now()
	s.failMu.Lock()
	defer s.failMu.Unlock()
	if s.failByIP == nil || len(s.failByIP) > 10000 {
		s.failByIP = map[string]time.Time{}
	}
	if now.Sub(s.failWindow) >= time.Minute {
		s.failWindow, s.failCount = now, 0
		for k, t := range s.failByIP {
			if now.Sub(t) >= time.Minute {
				delete(s.failByIP, k)
			}
		}
	}
	if t, ok := s.failByIP[ip]; ok && now.Sub(t) < time.Minute || s.failCount >= 20 {
		return false
	}
	s.failByIP[ip] = now
	s.failCount++
	return true
}

// truncRunes memotong s menjadi maks n rune tanpa merusak karakter UTF-8 multi-byte.
func truncRunes(s string, n int) string {
	s = strings.ToValidUTF8(s, "")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

type bucket struct {
	tokens float64
	last   time.Time
}

func New(cfg config.Config, st *store.Store, smtp *provider.SMTP, waha *provider.Waha, h Health, ui fs.FS, log *slog.Logger) *Server {
	var groups provider.GroupSource = &provider.Mock{Session: cfg.WahaSession}
	if waha != nil {
		groups = waha
	}
	return &Server{cfg: cfg, st: st, smtp: smtp, waha: waha, groups: groups, health: h, ui: ui, log: log, proxies: newProxySet(cfg.TrustedProxies), buckets: map[string]*bucket{}, lastTest: map[string]time.Time{}}
}

func (s *Server) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", s.healthz)

	// API (X-Api-Key atau sesi UI)
	m.HandleFunc("POST /api/v1/messages", s.auth(s.createMessage))
	m.HandleFunc("GET /api/v1/messages", s.auth(s.listMessages))
	m.HandleFunc("GET /api/v1/messages/{id}", s.auth(s.getMessage))
	m.HandleFunc("GET /api/v1/messages/{id}/deliveries", s.auth(s.listDeliveries))
	m.HandleFunc("POST /api/v1/messages/{id}/cancel", s.auth(s.cancelMessage))
	m.HandleFunc("POST /api/v1/messages/{id}/retry-failed", s.auth(s.retryFailed))
	m.HandleFunc("POST /api/v1/deliveries/{id}/retry", s.auth(s.retryDelivery))
	m.HandleFunc("GET /api/v1/templates", s.auth(s.listTemplates))
	m.HandleFunc("POST /api/v1/templates", s.auth(s.createTemplate))
	m.HandleFunc("GET /api/v1/templates/{id}", s.auth(s.getTemplate))
	m.HandleFunc("PUT /api/v1/templates/{id}", s.auth(s.updateTemplate))
	m.HandleFunc("DELETE /api/v1/templates/{id}", s.auth(s.deleteTemplate))
	m.HandleFunc("POST /api/v1/preview", s.auth(s.preview))
	m.HandleFunc("POST /api/v1/files", s.auth(s.uploadFile))
	m.HandleFunc("GET /api/v1/files/limits", s.auth(s.fileLimits))
	m.HandleFunc("GET /api/v1/files/{id}", s.auth(s.getFile))
	m.HandleFunc("GET /api/v1/files/{id}/content", s.auth(s.fileContent))
	m.HandleFunc("DELETE /api/v1/files/{id}", s.auth(s.deleteFile))
	m.HandleFunc("POST /api/v1/uploads", s.auth(s.createUpload))
	m.HandleFunc("GET /api/v1/uploads/{id}", s.auth(s.getUpload))
	m.HandleFunc("PATCH /api/v1/uploads/{id}", s.auth(s.patchUpload))
	m.HandleFunc("DELETE /api/v1/uploads/{id}", s.auth(s.deleteUpload))
	m.HandleFunc("GET /api/v1/wa/groups", s.auth(s.listGroups))
	m.HandleFunc("POST /api/v1/wa/groups/sync", s.auth(s.syncGroups))
	m.HandleFunc("GET /api/v1/wa/groups/{id}", s.auth(s.getGroup))
	m.HandleFunc("GET /api/v1/messages/{id}/callbacks", s.auth(s.listCallbacks))
	m.HandleFunc("POST /api/v1/messages/{id}/callbacks/retry", s.auth(s.retryCallbacks))
	m.HandleFunc("GET /api/v1/contacts", s.auth(s.listContacts))
	m.HandleFunc("POST /api/v1/contacts", s.auth(s.createContact))
	m.HandleFunc("GET /api/v1/contacts/tags", s.auth(s.contactTags))
	m.HandleFunc("POST /api/v1/contacts/bulk", s.auth(s.bulkContacts))
	m.HandleFunc("POST /api/v1/contacts/import", s.auth(s.importContacts))
	m.HandleFunc("GET /api/v1/contacts/export", s.auth(s.exportContacts))
	m.HandleFunc("GET /api/v1/contacts/{id}", s.auth(s.getContact))
	m.HandleFunc("PUT /api/v1/contacts/{id}", s.auth(s.updateContact))
	m.HandleFunc("DELETE /api/v1/contacts/{id}", s.auth(s.deleteContact))
	m.HandleFunc("GET /api/v1/optouts", s.auth(s.listOptOuts))
	m.HandleFunc("POST /api/v1/optouts", s.auth(s.addOptOut))
	m.HandleFunc("DELETE /api/v1/optouts/{channel}/{address}", s.auth(s.removeOptOut))
	m.HandleFunc("GET /files/{id}", s.signedFile) // URL bertanda tangan untuk WAHA

	// auth UI
	m.HandleFunc("POST /api/ui/login", s.login)
	m.HandleFunc("POST /api/ui/logout", s.logout)
	m.HandleFunc("GET /api/ui/me", s.auth(func(w http.ResponseWriter, r *http.Request, c caller) {
		writeJSON(w, 200, map[string]string{"user": c.name, "source": c.source})
	}))

	m.HandleFunc("GET /api/ui/waha", s.auth(s.wahaOverview))
	m.HandleFunc("POST /api/ui/waha/sessions/{name}/test", s.auth(s.wahaTestSend))
	m.HandleFunc("POST /api/ui/waha/sessions", s.auth(s.uiOnly(s.wahaCreateSession)))
	m.HandleFunc("POST /api/ui/waha/sessions/{name}/start", s.auth(s.uiOnly(s.wahaStartSession)))
	m.HandleFunc("GET /api/ui/waha/sessions/{name}/qr", s.auth(s.uiOnly(s.wahaQR)))
	m.HandleFunc("DELETE /api/ui/waha/sessions/{name}", s.auth(s.uiOnly(s.wahaDeleteSession)))
	m.HandleFunc("GET /api/ui/settings", s.auth(s.uiOnly(s.getSettings)))
	m.HandleFunc("PUT /api/ui/settings", s.auth(s.uiOnly(s.putSettings)))
	m.HandleFunc("GET /api/ui/queue", s.auth(s.queueOverview))
	m.HandleFunc("GET /api/ui/email", s.auth(s.emailOverview))
	m.HandleFunc("POST /api/ui/email/test", s.auth(s.emailTestSend))
	m.HandleFunc("GET /api/ui/apikeys", s.auth(s.uiOnly(s.listAPIKeys)))
	m.HandleFunc("POST /api/ui/apikeys", s.auth(s.uiOnly(s.createAPIKey)))
	m.HandleFunc("POST /api/ui/apikeys/{id}/revoke", s.auth(s.uiOnly(s.revokeAPIKey)))
	m.HandleFunc("POST /api/ui/apikeys/{id}/reveal", s.auth(s.uiOnly(s.revealAPIKey)))
	m.HandleFunc("GET /api/ui/audit", s.auth(s.uiOnly(s.listAudit)))

	// publik / internal
	m.HandleFunc("POST /webhooks/waha", s.wahaWebhook)
	m.HandleFunc("POST /webhooks/bounce", s.bounceWebhook)
	m.HandleFunc("GET /unsubscribe", s.unsubscribe)
	m.HandleFunc("POST /unsubscribe", s.unsubscribe)

	m.Handle("/", s.spa())
	return s.logRequests(m)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string, details any) {
	writeJSON(w, code, map[string]any{"error": msg, "details": details})
}

type statusRecorder struct {
	http.ResponseWriter
	code int
}

func (r *statusRecorder) WriteHeader(c int) { r.code = c; r.ResponseWriter.WriteHeader(c) }

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t := time.Now()
		rec := &statusRecorder{ResponseWriter: w, code: 200}
		next.ServeHTTP(rec, r)
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/webhooks/") {
			s.log.Info("http", "method", r.Method, "path", r.URL.Path, "status", rec.code, "ms", time.Since(t).Milliseconds())
		}
	})
}

type caller struct{ name, source string }

type handlerFn func(http.ResponseWriter, *http.Request, caller)

func (s *Server) auth(h handlerFn) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var c caller
		if k := r.Header.Get("X-Api-Key"); k != "" {
			name, ok := s.st.APIKeyName(r.Context(), k)
			if !ok {
				writeErr(w, 401, "API key salah", nil)
				return
			}
			c = caller{name, "api"}
		} else if u, ok := s.sessionUser(r); ok {
			c = caller{u, "ui"}
		} else {
			writeErr(w, 401, "tidak terautentikasi", nil)
			return
		}
		if !s.allow(c.source + ":" + c.name) {
			w.Header().Set("Retry-After", "1")
			writeErr(w, 429, "laju request terlampaui", nil)
			return
		}
		h(w, r, c)
	}
}

// allow: token bucket per pemanggil.
func (s *Server) allow(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	rate := float64(s.cfg.APIRateLimit)
	b := s.buckets[key]
	now := time.Now()
	if b == nil {
		b = &bucket{tokens: rate, last: now}
		s.buckets[key] = b
	}
	b.tokens = min(rate, b.tokens+now.Sub(b.last).Seconds()*rate)
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

const cookieName = "sender_session"

func (s *Server) sign(v string) string {
	m := hmac.New(sha256.New, []byte(s.cfg.SessionSecret))
	m.Write([]byte(v))
	return hex.EncodeToString(m.Sum(nil))
}

func (s *Server) sessionUser(r *http.Request) (string, bool) {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return "", false
	}
	raw, sig, ok := strings.Cut(c.Value, ".")
	if !ok || !hmac.Equal([]byte(sig), []byte(s.sign(raw))) {
		return "", false
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return "", false
	}
	user, exp, ok := strings.Cut(string(b), "|")
	if n, _ := strconv.ParseInt(exp, 10, 64); !ok || time.Now().Unix() > n {
		return "", false
	}
	return user, true
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in struct{ Username, Password string }
	if json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in) != nil {
		writeErr(w, 400, "body tidak valid", nil)
		return
	}
	ip := s.clientIP(r)
	if weakAdminPass(s.cfg.AdminPass) && !localIP(ip) {
		// password bawaan/contoh: hanya boleh login dari jaringan lokal, bukan lewat internet (tunnel)
		writeErr(w, 403, "ADMIN_PASS masih bawaan; login dari luar jaringan lokal ditolak sampai ADMIN_PASS diganti", nil)
		return
	}
	if ok, wait, first := s.loginBegin(ip); !ok {
		if first {
			_ = s.st.Audit(r.Context(), "unknown", "ui", "login.locked", "",
				map[string]string{"username": truncRunes(in.Username, 64), "until": time.Now().Add(wait).Format(time.RFC3339)}, ip)
		}
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		writeErr(w, 429, fmt.Sprintf("terlalu banyak percobaan login, coba lagi dalam %d menit", int(wait.Minutes())+1), nil)
		return
	}
	okU := subtle.ConstantTimeCompare([]byte(in.Username), []byte(s.cfg.AdminUser)) == 1
	okP := subtle.ConstantTimeCompare([]byte(in.Password), []byte(s.cfg.AdminPass)) == 1
	if !okU || !okP {
		if s.allowFailedLoginAudit(ip) {
			// actor hanya username asli bila cocok (password salah); nama lain kiriman penyerang masuk
			// detail saja, supaya daftar filter actor tidak terisi sampah.
			actor := "unknown"
			if okU {
				actor = s.cfg.AdminUser
			}
			_ = s.st.Audit(r.Context(), actor, "ui", "login.failed", "", map[string]string{"username": truncRunes(in.Username, 64)}, ip)
		}
		time.Sleep(500 * time.Millisecond)
		writeErr(w, 401, "username atau password salah", nil)
		return
	}
	s.loginSucceeded(ip)
	raw := base64.RawURLEncoding.EncodeToString([]byte(in.Username + "|" + strconv.FormatInt(time.Now().Add(12*time.Hour).Unix(), 10)))
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: raw + "." + s.sign(raw), Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, Secure: strings.HasPrefix(s.cfg.PublicURL, "https://"), MaxAge: 12 * 3600})
	_ = s.st.Audit(r.Context(), in.Username, "ui", "login", "", nil, s.clientIP(r))
	writeJSON(w, 200, map[string]string{"user": in.Username})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if u, ok := s.sessionUser(r); ok {
		_ = s.st.Audit(r.Context(), u, "ui", "logout", "", nil, s.clientIP(r))
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Path: "/", MaxAge: -1, HttpOnly: true})
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"producer": "ok"}
	code := 200
	if _, err := s.st.QueueStats(r.Context()); err != nil {
		out["db"] = err.Error()
		code = 503
	}
	if q, err := s.st.QueueStats(r.Context()); err == nil {
		out["queue"] = q
	}
	if s.smtp != nil {
		if err := s.smtp.Check(); err != nil {
			out["smtp"] = "down: " + err.Error()
		} else {
			out["smtp"] = "ok"
		}
	}
	if s.health != nil {
		out["waha_session"] = s.health.WAStatus()
	}
	writeJSON(w, code, out)
}

func (s *Server) wahaWebhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeErr(w, 400, "body tidak terbaca", nil)
		return
	}
	if s.cfg.WahaSecret != "" {
		m := hmac.New(sha512.New, []byte(s.cfg.WahaSecret))
		m.Write(body)
		if !hmac.Equal([]byte(hex.EncodeToString(m.Sum(nil))), []byte(r.Header.Get("X-Webhook-Hmac"))) {
			writeErr(w, 401, "HMAC tidak cocok", nil)
			return
		}
	}
	var ev struct {
		Event   string `json:"event"`
		Payload struct {
			ID      string          `json:"id"`
			Ack     *int            `json:"ack"`
			AckName string          `json:"ackName"`
			From    string          `json:"from"`
			Body    string          `json:"body"`
			FromMe  bool            `json:"fromMe"`
			Raw     json.RawMessage `json:"-"`
		} `json:"payload"`
	}
	if json.Unmarshal(body, &ev) != nil {
		writeErr(w, 400, "JSON tidak valid", nil)
		return
	}
	p := ev.Payload
	switch ev.Event {
	case "message.ack":
		if st := ackStatus(p.Ack, p.AckName); st != "" && p.ID != "" {
			if _, err := s.st.Ack(r.Context(), p.ID, st, string(body)); err != nil {
				s.log.Error("ack", "err", err)
				writeErr(w, 500, "gagal memperbarui", nil)
				return
			}
		}
	case "message", "message.any":
		// "stop" di grup tidak dihitung: p.From = id grup, opt-out akan memblokir seluruh grup
		if !p.FromMe && !validate.IsGroupJID(p.From) && strings.EqualFold(strings.TrimSpace(p.Body), "stop") {
			if num, _, ok := strings.Cut(p.From, "@"); ok && num != "" {
				// AddOptOut selalu dipanggil (idempoten): ia juga melewati antrean yang masih queued ke nomor
				// ini, termasuk yang dibuat setelah opt-out pertama. Audit hanya untuk opt-out baru.
				already := s.st.OptedOut(r.Context(), "wa", num)
				if err := s.st.AddOptOut(r.Context(), "wa", num, store.OptOutStop); err != nil {
					s.log.Error("opt-out WA", "err", err)
				}
				if !already {
					_ = s.st.Audit(r.Context(), "public", "public", "optout.stop", "wa:"+validate.Mask(num), nil, "")
				}
				s.log.Info("opt-out WA", "from", validate.Mask(num))
			}
		}
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// ackStatus memetakan ack WAHA: -1 ERROR, 0 PENDING, 1 SERVER, 2 DEVICE, 3 READ, 4 PLAYED.
func ackStatus(ack *int, name string) string {
	if ack != nil {
		switch {
		case *ack < 0:
			return "failed"
		case *ack == 1:
			return "sent"
		case *ack == 2:
			return "delivered"
		case *ack >= 3:
			return "read"
		}
		return ""
	}
	switch strings.ToUpper(name) {
	case "ERROR":
		return "failed"
	case "SERVER":
		return "sent"
	case "DEVICE":
		return "delivered"
	case "READ", "PLAYED":
		return "read"
	}
	return ""
}

func (s *Server) unsubscribe(w http.ResponseWriter, r *http.Request) {
	ch, addr, ok := provider.VerifyToken(s.cfg.UnsubSecret, r.URL.Query().Get("t"))
	if !ok {
		http.Error(w, "Link tidak valid", 400)
		return
	}
	already := s.st.OptedOut(r.Context(), ch, addr)
	if err := s.st.AddOptOut(r.Context(), ch, addr, store.OptOutUnsubscribe); err != nil {
		http.Error(w, "Terjadi kesalahan", 500)
		return
	}
	if !already {
		_ = s.st.Audit(r.Context(), "public", "public", "optout.unsubscribe", ch+":"+validate.Mask(addr), nil, s.clientIP(r))
	}
	s.log.Info("opt-out", "channel", ch, "address", validate.Mask(addr))
	if r.Method == http.MethodPost { // RFC 8058 one-click
		w.WriteHeader(200)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, `<!doctype html><meta charset=utf-8><meta name=viewport content="width=device-width,initial-scale=1"><title>Berhenti berlangganan</title>
<body style="font-family:system-ui;display:grid;place-items:center;min-height:100vh;margin:0;background:#f8fafc;color:#0f172a">
<div style="text-align:center;max-width:24rem;padding:1rem"><h1 style="font-size:1.25rem">Anda telah berhenti berlangganan</h1>
<p style="color:#64748b">Kami tidak akan mengirim broadcast lagi ke alamat ini.</p></div></body>`)
}

func (s *Server) spa() http.Handler {
	fsrv := http.FileServer(http.FS(s.ui))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.Trim(r.URL.Path, "/") // fs.FS tidak menerima path berakhiran "/" (mis. /docs/)
		if p != "" {
			if f, err := s.ui.Open(p); err == nil {
				f.Close()
				fsrv.ServeHTTP(w, r)
				return
			}
		}
		r2 := r.Clone(context.Background())
		r2.URL.Path = "/"
		fsrv.ServeHTTP(w, r2)
	})
}

// wahaOverview: status server WAHA + daftar sesi untuk panel di UI.
func (s *Server) wahaOverview(w http.ResponseWriter, r *http.Request, _ caller) {
	out := map[string]any{"configured": s.waha != nil, "session": s.cfg.WahaSession}
	// jumlah grup & sync terakhir per sesi (dari cache SQLite, tanpa memanggil WAHA)
	groups := map[string]store.GroupSync{}
	if gs, err := s.st.GroupSyncs(r.Context()); err == nil {
		for _, g := range gs {
			groups[g.Session] = g
		}
	}
	out["groups"] = groups
	if s.waha == nil {
		out["mock"] = true
		out["reachable"] = true
		out["sessions"] = []provider.WahaSession{{Name: s.cfg.WahaSession, Status: "WORKING", Engine: "MOCK"}}
		writeJSON(w, 200, out)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	ver, eng, sess, err := s.waha.Overview(ctx)
	if err != nil {
		out["reachable"] = false
		out["error"] = err.Error()
		out["sessions"] = []provider.WahaSession{}
	} else {
		out["reachable"], out["version"], out["engine"], out["sessions"] = true, ver, eng, sess
	}
	writeJSON(w, 200, out)
}

var sessionName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

// wahaSessionOp memvalidasi nama sesi + ketersediaan WAHA, lalu menjalankan op dengan timeout.
func (s *Server) wahaSessionOp(w http.ResponseWriter, r *http.Request, name string, op func(ctx context.Context) error) bool {
	if !sessionName.MatchString(name) {
		writeErr(w, 400, "nama sesi 1–32 karakter: huruf, angka, - atau _", nil)
		return false
	}
	if s.waha == nil {
		writeErr(w, 409, "WAHA belum dikonfigurasi (mode mock)", nil)
		return false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if err := op(ctx); err != nil {
		s.log.Warn("operasi sesi WAHA gagal", "session", name, "err", err)
		writeErr(w, 502, err.Error(), nil)
		return false
	}
	return true
}

func (s *Server) wahaCreateSession(w http.ResponseWriter, r *http.Request, c caller) {
	var in struct{ Name string }
	if json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&in) != nil {
		writeErr(w, 400, "JSON tidak valid", nil)
		return
	}
	name := strings.TrimSpace(in.Name)
	if s.wahaSessionOp(w, r, name, func(ctx context.Context) error { return s.waha.CreateSession(ctx, name) }) {
		s.log.Info("sesi WAHA dibuat", "session", name, "by", c.name)
		s.audit(r, c, "waha.session_create", name, nil)
		writeJSON(w, 201, map[string]string{"name": name})
	}
}

func (s *Server) wahaStartSession(w http.ResponseWriter, r *http.Request, c caller) {
	name := r.PathValue("name")
	if s.wahaSessionOp(w, r, name, func(ctx context.Context) error { return s.waha.StartSession(ctx, name) }) {
		s.log.Info("sesi WAHA dijalankan", "session", name, "by", c.name)
		s.audit(r, c, "waha.session_start", name, nil)
		writeJSON(w, 200, map[string]string{"name": name})
	}
}

func (s *Server) wahaDeleteSession(w http.ResponseWriter, r *http.Request, c caller) {
	name := r.PathValue("name")
	if s.wahaSessionOp(w, r, name, func(ctx context.Context) error { return s.waha.DeleteSession(ctx, name) }) {
		s.log.Info("sesi WAHA dihapus", "session", name, "by", c.name)
		s.audit(r, c, "waha.session_delete", name, nil)
		_ = s.st.DeleteGroupsOf(r.Context(), name)
		writeJSON(w, 200, map[string]string{"name": name})
	}
}

// wahaQR: QR login (base64) untuk menyambungkan nomor WhatsApp ke sesi.
func (s *Server) wahaQR(w http.ResponseWriter, r *http.Request, _ caller) {
	var mime, data string
	if s.wahaSessionOp(w, r, r.PathValue("name"), func(ctx context.Context) (err error) {
		mime, data, err = s.waha.QR(ctx, r.PathValue("name"))
		return
	}) {
		writeJSON(w, 200, map[string]string{"mimetype": mime, "data": data})
	}
}

const testCooldown = 10 * time.Second

// wahaTestSend: kirim satu pesan tes langsung lewat sesi tertentu (tanpa antrean), khusus operator UI.
func (s *Server) wahaTestSend(w http.ResponseWriter, r *http.Request, c caller) {
	if c.source != "ui" {
		writeErr(w, 403, "hanya untuk operator UI", nil)
		return
	}
	session := r.PathValue("name")
	var in struct{ Phone, Text string }
	if json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in) != nil || strings.TrimSpace(in.Text) == "" {
		writeErr(w, 400, "nomor dan pesan wajib", nil)
		return
	}
	phone, ok := validate.NormalizePhone(in.Phone, s.cfg.CountryCode)
	if !ok {
		writeErr(w, 400, "bukan nomor E.164 yang valid", nil)
		return
	}
	if s.st.OptedOut(r.Context(), "wa", phone) {
		writeErr(w, 409, "nomor ini sudah berhenti berlangganan (opt-out)", nil)
		return
	}
	if !s.testAllowed(w, "wa:"+session) {
		return
	}

	var id string
	var err error
	if s.waha == nil {
		id = "mock_" + store.NewID()
	} else {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		id, err = s.waha.SendText(ctx, session, phone, in.Text)
		cancel()
	}
	if err != nil {
		s.log.Warn("tes kirim gagal", "session", session, "to", validate.Mask(phone), "by", c.name, "err", err)
		writeErr(w, 502, err.Error(), nil)
		return
	}
	s.log.Info("tes kirim", "session", session, "to", validate.Mask(phone), "by", c.name, "provider_id", id)
	s.audit(r, c, "waha.test_send", session, map[string]string{"to": validate.Mask(phone)})
	writeJSON(w, 200, map[string]string{"provider_message_id": id, "to": phone, "session": session})
}

// testAllowed menerapkan cooldown tes kirim per kunci (sesi WA / email).
func (s *Server) testAllowed(w http.ResponseWriter, key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if wait := testCooldown - time.Since(s.lastTest[key]); wait > 0 {
		writeErr(w, 429, fmt.Sprintf("tunggu %d detik sebelum tes berikutnya", int(wait.Seconds())+1), nil)
		return false
	}
	s.lastTest[key] = time.Now()
	return true
}

// queueOverview: statistik antrean (status, retry, throughput per jam, error teratas).
func (s *Server) queueOverview(w http.ResponseWriter, r *http.Request, _ caller) {
	d, err := s.st.QueueDashboard(r.Context())
	if err != nil {
		s.log.Error("queue dashboard", "err", err)
		writeErr(w, 500, "gagal membaca statistik antrean", nil)
		return
	}
	writeJSON(w, 200, d)
}

// emailOverview: status SMTP, antrean email, dan jumlah terkirim hari ini.
func (s *Server) emailOverview(w http.ResponseWriter, r *http.Request, _ caller) {
	out := map[string]any{
		"host": s.cfg.SMTPHost, "port": s.cfg.SMTPPort, "from": s.cfg.SMTPFrom,
		"auth": s.cfg.SMTPUser != "", "user": s.cfg.SMTPUser, "inbox_url": s.cfg.EmailInboxURL,
	}
	if enc, err := s.smtp.Encryption(); err == nil {
		out["encryption"] = enc
	}
	if err := s.smtp.Check(); err != nil {
		out["reachable"], out["error"] = false, err.Error()
	} else {
		out["reachable"] = true
	}
	if q, err := s.st.QueueStats(r.Context()); err == nil {
		out["queue"] = q["email"]
	}
	now := time.Now()
	if n, err := s.st.CountSentSince(r.Context(), "email", time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())); err == nil {
		out["sent_today"] = n
	}
	writeJSON(w, 200, out)
}

// emailTestSend: kirim satu email tes langsung lewat SMTP (tanpa antrean), khusus operator UI.
func (s *Server) emailTestSend(w http.ResponseWriter, r *http.Request, c caller) {
	if c.source != "ui" {
		writeErr(w, 403, "hanya untuk operator UI", nil)
		return
	}
	var in struct{ To, Subject, Text string }
	if json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&in) != nil || strings.TrimSpace(in.Text) == "" {
		writeErr(w, 400, "alamat dan pesan wajib", nil)
		return
	}
	to, ok := validate.NormalizeEmail(in.To)
	if !ok {
		writeErr(w, 400, "alamat email tidak valid", nil)
		return
	}
	if s.st.OptedOut(r.Context(), "email", to) {
		writeErr(w, 409, "alamat ini sudah berhenti berlangganan (opt-out)", nil)
		return
	}
	if strings.TrimSpace(in.Subject) == "" {
		in.Subject = "Tes email dari Sender"
	}
	if !s.testAllowed(w, "email") {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	id, err := s.smtp.Send(ctx, &store.Delivery{Channel: "email", Address: to, Subject: in.Subject, Format: "text", RenderedBody: in.Text})
	if err != nil {
		s.log.Warn("tes email gagal", "to", validate.Mask(to), "by", c.name, "err", err)
		writeErr(w, 502, err.Error(), nil)
		return
	}
	s.log.Info("tes email", "to", validate.Mask(to), "by", c.name, "message_id", id)
	s.audit(r, c, "email.test_send", "", map[string]string{"to": validate.Mask(to)})
	writeJSON(w, 200, map[string]string{"message_id": id, "to": to})
}

// uiOnly: endpoint pengelolaan yang tidak boleh dipanggil memakai API key.
func (s *Server) uiOnly(h handlerFn) handlerFn {
	return func(w http.ResponseWriter, r *http.Request, c caller) {
		if c.source != "ui" {
			writeErr(w, 403, "hanya untuk operator UI", nil)
			return
		}
		h(w, r, c)
	}
}

func (s *Server) listAPIKeys(w http.ResponseWriter, r *http.Request, _ caller) {
	keys, err := s.st.ListAPIKeys(r.Context())
	if err != nil {
		writeErr(w, 500, "gagal membaca", nil)
		return
	}
	writeJSON(w, 200, map[string]any{"items": keys})
}

func (s *Server) createAPIKey(w http.ResponseWriter, r *http.Request, c caller) {
	var in struct{ Name string }
	if json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&in) != nil {
		writeErr(w, 400, "JSON tidak valid", nil)
		return
	}
	key, k, err := s.st.CreateAPIKey(r.Context(), in.Name)
	switch {
	case errors.Is(err, store.ErrKeyNameTaken):
		writeErr(w, 409, err.Error(), nil)
		return
	case err != nil:
		writeErr(w, 400, err.Error(), nil)
		return
	}
	s.log.Info("api key dibuat", "name", k.Name, "id", k.ID, "by", c.name)
	s.audit(r, c, "apikey.create", k.Name, map[string]string{"id": k.ID})
	writeJSON(w, 201, map[string]any{"key": key, "api_key": k})
}

func (s *Server) revokeAPIKey(w http.ResponseWriter, r *http.Request, c caller) {
	k, err := s.st.RevokeAPIKey(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "API key aktif tidak ditemukan", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "gagal mencabut", nil)
		return
	}
	s.log.Info("api key dicabut & dihapus", "name", k.Name, "id", k.ID, "by", c.name)
	s.audit(r, c, "apikey.revoke", k.Name, map[string]string{"id": k.ID})
	writeJSON(w, 200, k)
}

// revealAPIKey: key utuh untuk tombol salin (POST agar tidak ter-cache / terpanggil prefetch).
func (s *Server) revealAPIKey(w http.ResponseWriter, r *http.Request, c caller) {
	key, err := s.st.RevealAPIKey(r.Context(), r.PathValue("id"))
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeErr(w, 404, "API key aktif tidak ditemukan", nil)
		return
	case errors.Is(err, store.ErrKeyNotStored):
		writeErr(w, 409, err.Error(), nil)
		return
	case err != nil:
		writeErr(w, 500, "gagal membaca", nil)
		return
	}
	s.log.Info("api key disalin", "id", r.PathValue("id"), "by", c.name)
	s.audit(r, c, "apikey.reveal", r.PathValue("id"), nil)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]string{"key": key})
}

const defaultWADailyLimit = 500

// getSettings: batas harian WA (per sesi) beserta pemakaian hari ini per sesi.
func (s *Server) getSettings(w http.ResponseWriter, r *http.Request, _ caller) {
	now := time.Now()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	used, _ := s.st.SentBySession(r.Context(), "wa", day)
	if n, ok := used[""]; ok { // delivery lama tanpa sesi = sesi bawaan
		used[s.cfg.WahaSession] += n
		delete(used, "")
	}
	writeJSON(w, 200, map[string]any{
		"wa_daily_limit": s.st.WADailyLimit(r.Context(), s.cfg.WADailyLimit),
		"default":        defaultWADailyLimit,
		"wa_sent_today":  used,
	})
}

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request, c caller) {
	var in struct {
		WADailyLimit *int `json:"wa_daily_limit"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&in) != nil || in.WADailyLimit == nil {
		writeErr(w, 400, "wa_daily_limit wajib", nil)
		return
	}
	if n := *in.WADailyLimit; n < 1 || n > 100000 {
		writeErr(w, 400, "batas harian harus 1–100000", nil)
		return
	}
	if err := s.st.SetSetting(r.Context(), store.SettingWADailyLimit, strconv.Itoa(*in.WADailyLimit)); err != nil {
		writeErr(w, 500, "gagal menyimpan", nil)
		return
	}
	s.log.Info("pengaturan diubah", "wa_daily_limit", *in.WADailyLimit, "by", c.name)
	s.audit(r, c, "settings.update", "wa_daily_limit", map[string]int{"wa_daily_limit": *in.WADailyLimit})
	s.getSettings(w, r, c)
}
