package api

import (
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"

	"sender/internal/config"
)

func postLogin(t *testing.T, url, user, pass string) int {
	t.Helper()
	res, err := http.Post(url+"/api/ui/login", "application/json",
		strings.NewReader(`{"username":"`+user+`","password":"`+pass+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

func TestLoginLimitPerIP(t *testing.T) {
	srv, _, _ := testServerWith(t, func(c *config.Config) { c.AdminUser, c.AdminPass = "admin", "rahasia" })

	// login berhasil mengosongkan hitungan
	for range loginMaxTries - 1 {
		if c := postLogin(t, srv.URL, "admin", "salah"); c != 401 {
			t.Fatalf("gagal = %d, mau 401", c)
		}
	}
	if c := postLogin(t, srv.URL, "admin", "rahasia"); c != 200 {
		t.Fatalf("benar sebelum batas = %d, mau 200", c)
	}

	// percobaan paralel tetap dibatasi: tepat loginMaxTries yang diperiksa, sisanya 429
	var mu sync.Mutex
	got := map[int]int{}
	var wg sync.WaitGroup
	for range loginMaxTries + 5 {
		wg.Go(func() {
			c := postLogin(t, srv.URL, "admin", "salah")
			mu.Lock()
			got[c]++
			mu.Unlock()
		})
	}
	wg.Wait()
	if got[401] != loginMaxTries || got[429] != 5 {
		t.Fatalf("paralel = %v, mau %d×401 dan 5×429", got, loginMaxTries)
	}

	// setelah terkunci, password benar pun ditolak sampai jendela habis
	if c := postLogin(t, srv.URL, "admin", "rahasia"); c != 429 {
		t.Fatalf("benar saat terkunci = %d, mau 429", c)
	}
}

func postLoginFrom(t *testing.T, url, ip, user, pass string) int {
	t.Helper()
	req, _ := http.NewRequest("POST", url+"/api/ui/login",
		strings.NewReader(`{"username":"`+user+`","password":"`+pass+`"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Real-IP", ip)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

func TestLoginWeakPassOnlyLocal(t *testing.T) {
	srv, _, _ := testServerWith(t, func(c *config.Config) {
		c.AdminUser, c.AdminPass, c.TrustedProxies = "admin", "admin", []string{"127.0.0.1"}
	})
	if c := postLoginFrom(t, srv.URL, "203.0.113.5", "admin", "admin"); c != 403 {
		t.Fatalf("password bawaan dari IP publik = %d, mau 403", c)
	}
	if c := postLoginFrom(t, srv.URL, "192.168.1.10", "admin", "admin"); c != 200 {
		t.Fatalf("password bawaan dari LAN = %d, mau 200", c)
	}
}

func TestLoginLockAuditedOnce(t *testing.T) {
	srv, st, _ := testServerWith(t, func(c *config.Config) {
		c.AdminUser, c.AdminPass, c.TrustedProxies = "admin", "rahasia", []string{"127.0.0.1"}
	})
	for range loginMaxTries + 3 {
		postLoginFrom(t, srv.URL, "203.0.113.7", "admin", "salah")
	}
	var n int
	if err := st.DB.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action='login.locked' AND ip='203.0.113.7'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("login.locked = %d catatan, mau 1", n)
	}
}

func TestLoginLimitEvictKeepsLocked(t *testing.T) {
	s := &Server{}
	for range loginMaxTries {
		s.loginBegin("198.51.100.1")
	}
	if ok, _, _ := s.loginBegin("198.51.100.1"); ok {
		t.Fatal("IP belum terkunci")
	}
	// peta penuh oleh IP lain: IP yang terkunci tidak boleh ikut terhapus
	for i := range loginMaxIPs + 50 {
		s.loginBegin(net.IPv4(10, byte(i>>16), byte(i>>8), byte(i)).String())
	}
	if len(s.loginTries) > loginMaxIPs {
		t.Fatalf("peta = %d entri, maks %d", len(s.loginTries), loginMaxIPs)
	}
	if ok, _, _ := s.loginBegin("198.51.100.1"); ok {
		t.Fatal("kunci IP hilang setelah peta penuh")
	}
}

func TestLoginLimitIPv6Prefix(t *testing.T) {
	s := &Server{}
	for i := range loginMaxTries {
		s.loginBegin(fmt.Sprintf("2001:db8:1:2::%x", i+1))
	}
	if ok, _, _ := s.loginBegin("2001:db8:1:2:ffff::1"); ok {
		t.Fatal("alamat lain di /64 yang sama mendapat jatah baru")
	}
	if ok, _, _ := s.loginBegin("2001:db8:1:3::1"); !ok {
		t.Fatal("/64 lain ikut terkunci")
	}
}
