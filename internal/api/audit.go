package api

import (
	"context"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"sender/internal/store"
)

// audit mencatat aksi pemanggil ke audit log. Gagal mencatat hanya ditulis ke log.
func (s *Server) audit(r *http.Request, c caller, action, target string, detail any) {
	if err := s.st.Audit(r.Context(), c.name, c.source, action, target, detail, s.clientIP(r)); err != nil {
		s.log.Error("audit log", "action", action, "err", err)
	}
}

// clientIP: alamat peer. X-Real-IP / X-Forwarded-For hanya dipercaya bila peer-nya ada di TRUSTED_PROXIES,
// supaya klien langsung (termasuk lewat gateway docker / LAN) tidak bisa memalsukan IP di audit log.
func (s *Server) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if s.proxies == nil || !s.proxies.trusted(net.ParseIP(host)) {
		return host
	}
	if v := strings.TrimSpace(r.Header.Get("X-Real-IP")); v != "" && net.ParseIP(v) != nil {
		return v
	}
	// X-Forwarded-For: dari kanan, lewati hop yang juga proxy tepercaya; entri paling kiri bisa dipalsukan klien.
	if v := r.Header.Get("X-Forwarded-For"); v != "" {
		parts := strings.Split(v, ",")
		for i, part := range slices.Backward(parts) {
			ip := net.ParseIP(strings.TrimSpace(part))
			if ip == nil {
				break
			}
			if !s.proxies.trusted(ip) || i == 0 {
				return ip.String()
			}
		}
	}
	return host
}

// proxySet: daftar proxy tepercaya (IP/CIDR tetap, hostname di-resolve ulang paling lama tiap 30 dtk
// karena IP container bisa berubah saat dibuat ulang).
type proxySet struct {
	nets  []*net.IPNet
	hosts []string

	mu         sync.Mutex
	resolved   []net.IP
	at         time.Time // 0 = belum pernah di-resolve
	refreshing bool
}

func newProxySet(entries []string) *proxySet {
	if len(entries) == 0 {
		return nil
	}
	p := &proxySet{}
	for _, e := range entries {
		if _, n, err := net.ParseCIDR(e); err == nil {
			p.nets = append(p.nets, n)
		} else if ip := net.ParseIP(e); ip != nil {
			bits := 128
			if ip.To4() != nil {
				ip, bits = ip.To4(), 32
			}
			p.nets = append(p.nets, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
		} else {
			p.hosts = append(p.hosts, e)
		}
	}
	return p
}

const (
	proxyResolveTTL     = 30 * time.Second
	proxyResolveTimeout = 3 * time.Second
	proxyRetryAfter     = 5 * time.Second // setelah resolve gagal, coba lagi lebih cepat dari TTL
)

func (p *proxySet) trusted(ip net.IP) bool {
	if ip == nil {
		return false
	}
	for _, n := range p.nets {
		if n.Contains(ip) {
			return true
		}
	}
	if len(p.hosts) == 0 {
		return false
	}
	p.mu.Lock()
	first, stale := p.at.IsZero(), time.Since(p.at) > proxyResolveTTL
	start := stale && !p.refreshing
	if start {
		p.refreshing = true
	}
	p.mu.Unlock()
	if start {
		if first {
			p.refresh() // sekali di awal: tanpa hasil, proxy sah pun belum dikenali
		} else {
			go p.refresh() // selanjutnya di latar belakang; request memakai hasil terakhir
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, a := range p.resolved {
		if a.Equal(ip) {
			return true
		}
	}
	return false
}

// refresh me-resolve hostname di luar lock dengan batas waktu. Bila gagal, hasil sebelumnya dipertahankan.
func (p *proxySet) refresh() {
	ctx, cancel := context.WithTimeout(context.Background(), proxyResolveTimeout)
	defer cancel()
	var ips []net.IP
	ok := true
	for _, h := range p.hosts {
		addrs, err := net.DefaultResolver.LookupIPAddr(ctx, h)
		if err != nil {
			ok = false
			continue
		}
		for _, a := range addrs {
			ips = append(ips, a.IP)
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.refreshing = false
	if len(ips) > 0 {
		p.resolved = ips
	}
	p.at = time.Now()
	if !ok || len(ips) == 0 {
		p.at = time.Now().Add(proxyRetryAfter - proxyResolveTTL)
	}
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
