package provider

import (
	"context"
	"encoding/base64"
	"errors"
	"net"
	"net/textproto"
	"strings"
	"sync"
	"testing"
	"time"

	"sender/internal/config"
	"sender/internal/store"
)

// fakeSMTP: server SMTP minimal tanpa TLS untuk menguji alur dial/AUTH/kirim.
type fakeSMTP struct {
	ln    net.Listener
	exts  []string // baris EHLO tambahan, mis. "AUTH LOGIN", "STARTTLS"
	user  string
	pass  string
	mu    sync.Mutex
	authd string // mekanisme yang berhasil
	rcpt  []string
	data  string
}

func newFakeSMTP(t *testing.T, exts ...string) *fakeSMTP {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeSMTP{ln: ln, exts: exts, user: "akun@contoh.id", pass: "rahasia"}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(c)
		}
	}()
	return f
}

func (f *fakeSMTP) port() string { return strings.Split(f.ln.Addr().String(), ":")[1] }

func (f *fakeSMTP) serve(c net.Conn) {
	defer c.Close()
	tp := textproto.NewConn(c)
	_ = tp.PrintfLine("220 fake ESMTP")
	dec := func(s string) string { b, _ := base64.StdEncoding.DecodeString(s); return string(b) }
	for {
		l, err := tp.ReadLine()
		if err != nil {
			return
		}
		cmd := strings.ToUpper(strings.Fields(l + " x")[0])
		switch cmd {
		case "EHLO":
			lines := append([]string{"fake"}, f.exts...)
			for i, x := range lines {
				sep := "-"
				if i == len(lines)-1 {
					sep = " "
				}
				_ = tp.PrintfLine("250%s%s", sep, x)
			}
		case "AUTH":
			parts := strings.Fields(l)
			ok := false
			switch strings.ToUpper(parts[1]) {
			case "PLAIN":
				p := strings.Split(dec(parts[2]), "\x00")
				ok = len(p) == 3 && p[1] == f.user && p[2] == f.pass
			case "LOGIN":
				_ = tp.PrintfLine("334 %s", base64.StdEncoding.EncodeToString([]byte("Username:")))
				u, _ := tp.ReadLine()
				_ = tp.PrintfLine("334 %s", base64.StdEncoding.EncodeToString([]byte("Password:")))
				pw, _ := tp.ReadLine()
				ok = dec(u) == f.user && dec(pw) == f.pass
			}
			if !ok {
				_ = tp.PrintfLine("535 5.7.8 Username and Password not accepted")
				continue
			}
			f.mu.Lock()
			f.authd = strings.ToUpper(parts[1])
			f.mu.Unlock()
			_ = tp.PrintfLine("235 2.7.0 Accepted")
		case "MAIL":
			_ = tp.PrintfLine("250 OK")
		case "RCPT":
			if strings.Contains(l, "kuota@") {
				_ = tp.PrintfLine("550 5.4.5 Daily user sending limit exceeded")
				continue
			}
			if strings.Contains(l, "tidakada@") {
				_ = tp.PrintfLine("550 5.1.1 The email account does not exist")
				continue
			}
			f.mu.Lock()
			f.rcpt = append(f.rcpt, l)
			f.mu.Unlock()
			_ = tp.PrintfLine("250 OK")
		case "DATA":
			_ = tp.PrintfLine("354 go")
			b, _ := tp.ReadDotBytes()
			f.mu.Lock()
			f.data = string(b)
			f.mu.Unlock()
			_ = tp.PrintfLine("250 queued")
		case "QUIT":
			_ = tp.PrintfLine("221 bye")
			return
		default:
			_ = tp.PrintfLine("250 OK")
		}
	}
}

func smtpCfg(f *fakeSMTP, enc, user, pass string) config.Config {
	return config.Config{SMTPHost: "127.0.0.1", SMTPPort: f.port(), SMTPEncryption: enc, SMTPUser: user, SMTPPass: pass,
		SMTPFrom: "Sender <akun@contoh.id>", PublicURL: "http://x", UnsubSecret: "s"}
}

func sendTo(s *SMTP, to string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := s.Send(ctx, &store.Delivery{Channel: "email", Address: to, Subject: "Tes", Format: "text", RenderedBody: "Halo"})
	return err
}

func TestSMTPAuthMechanisms(t *testing.T) {
	for _, mech := range []string{"PLAIN", "LOGIN"} {
		f := newFakeSMTP(t, "AUTH "+mech)
		s := NewSMTP(smtpCfg(f, "none", "akun@contoh.id", "rahasia"))
		if err := s.Check(); err != nil {
			t.Fatalf("%s: check: %v", mech, err)
		}
		if err := sendTo(s, "a@contoh.id"); err != nil {
			t.Fatalf("%s: kirim: %v", mech, err)
		}
		if f.authd != mech || len(f.rcpt) != 1 || !strings.Contains(f.data, "Subject: Tes") {
			t.Fatalf("%s: auth=%q rcpt=%v", mech, f.authd, f.rcpt)
		}
	}
}

func TestSMTPDialErrors(t *testing.T) {
	cases := []struct {
		name, enc, user, pass string
		exts                  []string
		want                  string
	}{
		{"password salah", "none", "akun@contoh.id", "salah", []string{"AUTH PLAIN LOGIN"}, "login SMTP gagal"},
		{"AUTH tidak ditawarkan", "none", "akun@contoh.id", "rahasia", nil, "tidak menawarkan AUTH"},
		{"STARTTLS wajib", "tls", "", "", nil, "tidak mendukung STARTTLS"},
		{"enkripsi tak dikenal", "aes", "", "", nil, "tidak dikenal"},
	}
	for _, c := range cases {
		f := newFakeSMTP(t, c.exts...)
		s := NewSMTP(smtpCfg(f, c.enc, c.user, c.pass))
		err := s.Check()
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	// tanpa user & tanpa enkripsi (Mailpit): langsung kirim
	f := newFakeSMTP(t)
	if err := sendTo(NewSMTP(smtpCfg(f, "", "", "")), "a@contoh.id"); err != nil {
		t.Fatal(err)
	}
}

func TestSMTPErrorClass(t *testing.T) {
	f := newFakeSMTP(t)
	s := NewSMTP(smtpCfg(f, "none", "", ""))
	var se *SendError
	if err := sendTo(s, "kuota@contoh.id"); !errors.As(err, &se) || se.Permanent {
		t.Errorf("kuota harian harus sementara: %v", err)
	}
	if err := sendTo(s, "tidakada@contoh.id"); !errors.As(err, &se) || !se.Permanent {
		t.Errorf("alamat tidak ada harus permanen: %v", err)
	}
}

func TestSMTPEncryptionMode(t *testing.T) {
	cases := []struct{ enc, port, want string }{
		{"tls", "587", "starttls"}, {"starttls", "587", "starttls"}, {"tls", "465", "ssl"}, {"ssl", "465", "ssl"},
		{"", "465", "ssl"}, {"", "1025", "auto"}, {"none", "1025", "none"},
	}
	for _, c := range cases {
		got, err := NewSMTP(config.Config{SMTPEncryption: c.enc, SMTPPort: c.port}).Encryption()
		if err != nil || got != c.want {
			t.Errorf("%q:%s = %q %v, mau %q", c.enc, c.port, got, err, c.want)
		}
	}
}
