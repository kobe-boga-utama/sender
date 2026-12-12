package api

import (
	"net"
	"time"
)

// Batas percobaan login per IP: setelah loginMaxTries percobaan gagal dalam loginWindow,
// login dari IP itu ditolak (429) sampai jendelanya habis. Login berhasil mengosongkan hitungan.
const (
	loginMaxTries = 10
	loginWindow   = 15 * time.Minute
	loginMaxIPs   = 10000 // batas memori peta percobaan
)

type loginTry struct {
	n      int
	since  time.Time
	logged bool // penguncian jendela ini sudah dicatat ke audit log
}

// loginKey: IPv6 dikelompokkan per /64 (satu pelanggan biasanya memegang satu /64 utuh),
// supaya berganti alamat di dalam prefiks yang sama tidak memberi jatah percobaan baru.
func loginKey(ip string) string {
	p := net.ParseIP(ip)
	if p == nil || p.To4() != nil {
		return ip
	}
	return p.Mask(net.CIDRMask(64, 128)).String() + "/64"
}

// loginBegin memesan satu percobaan untuk ip sebelum password diperiksa, jadi request paralel
// pun tidak bisa melewati batas. ok=false = ditolak, dengan sisa waktu tunggu; first=true pada
// penolakan pertama di jendela itu (untuk audit log).
func (s *Server) loginBegin(ip string) (ok bool, wait time.Duration, first bool) {
	now := time.Now()
	key := loginKey(ip)
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	if s.loginTries == nil {
		s.loginTries = map[string]*loginTry{}
	}
	t := s.loginTries[key]
	if t != nil && now.Sub(t.since) >= loginWindow {
		t = nil
	}
	if t == nil {
		if len(s.loginTries) >= loginMaxIPs {
			s.evictLoginTries(now)
		}
		t = &loginTry{since: now}
		s.loginTries[key] = t
	}
	if t.n >= loginMaxTries {
		first, t.logged = !t.logged, true
		return false, loginWindow - now.Sub(t.since), first
	}
	t.n++
	return true, 0, false
}

// evictLoginTries memberi ruang di peta yang penuh tanpa menghapus semuanya (yang akan membuka
// kunci semua IP): buang entri kedaluwarsa, lalu bila masih penuh, entri tertua yang belum terkunci.
// IP yang sedang terkunci hanya dibuang bila semua entri terkunci.
func (s *Server) evictLoginTries(now time.Time) {
	for k, t := range s.loginTries {
		if now.Sub(t.since) >= loginWindow {
			delete(s.loginTries, k)
		}
	}
	for len(s.loginTries) >= loginMaxIPs {
		victim, victimLocked := "", true
		var at time.Time
		for k, t := range s.loginTries {
			locked := t.n >= loginMaxTries
			if victim == "" || victimLocked && !locked || locked == victimLocked && t.since.Before(at) {
				victim, victimLocked, at = k, locked, t.since
			}
		}
		delete(s.loginTries, victim)
	}
}

// loginSucceeded mengosongkan hitungan percobaan ip setelah login berhasil.
func (s *Server) loginSucceeded(ip string) {
	s.loginMu.Lock()
	delete(s.loginTries, loginKey(ip))
	s.loginMu.Unlock()
}

// weakAdminPass: password admin bawaan/contoh yang tidak boleh dipakai dari luar jaringan lokal.
func weakAdminPass(p string) bool {
	return p == "" || p == "admin" || p == "ganti-ini"
}

// localIP: loopback atau alamat privat (LAN, network Docker).
func localIP(ip string) bool {
	p := net.ParseIP(ip)
	return p != nil && (p.IsLoopback() || p.IsPrivate())
}
