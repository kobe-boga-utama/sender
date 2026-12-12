package api

import (
	"net/http/httptest"
	"testing"
)

func TestClientIPTrustedProxies(t *testing.T) {
	cases := []struct {
		proxies []string
		peer    string
		hdr     map[string]string
		want    string
	}{
		// tanpa TRUSTED_PROXIES: header diabaikan walau peer privat (gateway docker)
		{nil, "172.17.0.1:5000", map[string]string{"X-Real-IP": "10.0.0.5"}, "172.17.0.1"},
		{[]string{"10.1.0.0/16"}, "172.17.0.1:5000", map[string]string{"X-Real-IP": "10.0.0.5"}, "172.17.0.1"},
		{[]string{"10.1.0.0/16"}, "10.1.2.3:5000", map[string]string{"X-Real-IP": "203.0.113.9"}, "203.0.113.9"},
		{[]string{"127.0.0.1"}, "127.0.0.1:5000", map[string]string{"X-Real-IP": "203.0.113.9"}, "203.0.113.9"},
		// XFF: entri paling kanan yang bukan proxy tepercaya, bukan entri kiri yang bisa dipalsukan
		{[]string{"10.1.0.0/16"}, "10.1.2.3:5000", map[string]string{"X-Forwarded-For": "1.2.3.4, 198.51.100.7, 10.1.9.9"}, "198.51.100.7"},
		{[]string{"localhost"}, "127.0.0.1:5000", map[string]string{"X-Real-IP": "203.0.113.9"}, "203.0.113.9"},
	}
	for i, c := range cases {
		s := &Server{proxies: newProxySet(c.proxies)}
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.peer
		for k, v := range c.hdr {
			r.Header.Set(k, v)
		}
		if got := s.clientIP(r); got != c.want {
			t.Errorf("%d: dapat %s, harus %s", i, got, c.want)
		}
	}
}

func TestCheckCallbackURLBlockPrivate(t *testing.T) {
	for _, u := range []string{"http://127.0.0.1:3000/x", "http://localhost/x", "http://10.0.0.1/", "http://[::1]/", "http://169.254.169.254/latest", "http://0.0.0.0/"} {
		if _, e := checkCallbackURL(u, true); e == "" {
			t.Errorf("%s harus ditolak", u)
		}
		if _, e := checkCallbackURL(u, false); e != "" {
			t.Errorf("%s tanpa blok: %s", u, e)
		}
	}
	if _, e := checkCallbackURL("https://klien.test/hook", true); e != "" {
		t.Errorf("URL publik: %s", e)
	}
}

func TestTruncRunes(t *testing.T) {
	if got := truncRunes("ééé", 2); got != "éé" {
		t.Fatal(got)
	}
	if got := truncRunes("a\xffb", 64); got != "ab" {
		t.Fatal(got)
	}
}
