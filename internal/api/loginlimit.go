package api

import "time"

// Batas percobaan login per IP: setelah loginMaxTries percobaan gagal dalam loginWindow,
// login dari IP itu ditolak (429) sampai jendelanya habis. Login berhasil mengosongkan hitungan.
const (
	loginMaxTries = 10
	loginWindow   = 15 * time.Minute
	loginMaxIPs   = 10000 // batas memori peta percobaan
)

type loginTry struct {
	n     int
	since time.Time
}

// loginBegin memesan satu percobaan untuk ip sebelum password diperiksa, jadi request paralel
// pun tidak bisa melewati batas. false = ditolak, dengan sisa waktu tunggu.
func (s *Server) loginBegin(ip string) (bool, time.Duration) {
	now := time.Now()
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	if s.loginTries == nil {
		s.loginTries = map[string]*loginTry{}
	}
	if len(s.loginTries) >= loginMaxIPs {
		for k, t := range s.loginTries {
			if now.Sub(t.since) >= loginWindow {
				delete(s.loginTries, k)
			}
		}
		if len(s.loginTries) >= loginMaxIPs {
			s.loginTries = map[string]*loginTry{}
		}
	}
	t := s.loginTries[ip]
	if t == nil || now.Sub(t.since) >= loginWindow {
		t = &loginTry{since: now}
		s.loginTries[ip] = t
	}
	if t.n >= loginMaxTries {
		return false, loginWindow - now.Sub(t.since)
	}
	t.n++
	return true, 0
}

// loginSucceeded mengosongkan hitungan percobaan ip setelah login berhasil.
func (s *Server) loginSucceeded(ip string) {
	s.loginMu.Lock()
	delete(s.loginTries, ip)
	s.loginMu.Unlock()
}
