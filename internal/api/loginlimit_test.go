package api

import (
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
