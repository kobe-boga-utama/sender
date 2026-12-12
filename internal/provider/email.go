package provider

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/smtp"
	"net/textproto"
	"regexp"
	"strings"
	"sync"
	"time"

	"sender/internal/config"
	"sender/internal/store"
	"sender/internal/validate"
)

// ---------------- Email: SMTP ----------------

type SMTP struct {
	cfg  config.Config
	From string

	mu      sync.Mutex
	checkAt time.Time
	checkOK error
}

func NewSMTP(cfg config.Config) *SMTP { return &SMTP{cfg: cfg} }

func (s *SMTP) addr() string { return net.JoinHostPort(s.cfg.SMTPHost, s.cfg.SMTPPort) }

// Encryption: mode enkripsi efektif — "ssl" (TLS langsung), "starttls" (wajib), "auto"
// (STARTTLS bila server menawarkan), atau "none".
func (s *SMTP) Encryption() (string, error) {
	switch e := s.cfg.SMTPEncryption; e {
	case "ssl", "smtps", "implicit":
		return "ssl", nil
	case "tls", "starttls":
		if s.cfg.SMTPPort == "465" { // port 465 hanya TLS langsung; "tls" di sini lazim berarti itu
			return "ssl", nil
		}
		return "starttls", nil
	case "none", "plain", "false", "off":
		return "none", nil
	case "", "auto":
		if s.cfg.SMTPPort == "465" {
			return "ssl", nil
		}
		return "auto", nil
	default:
		return "", fmt.Errorf("SMTP_ENCRYPTION %q tidak dikenal (pakai tls, ssl, atau none)", e)
	}
}

// smtpCheckTTL: hasil cek koneksi disimpan sebentar; UI & healthz memanggil Check berkali-kali
// dan login ke Gmail dkk. setiap 10 detik bisa dianggap mencurigakan.
const smtpCheckTTL = time.Minute

// Check: buka sesi SMTP penuh (TLS + AUTH) lalu QUIT, supaya salah password/enkripsi langsung terlihat.
func (s *SMTP) Check() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.checkAt.IsZero() && time.Since(s.checkAt) < smtpCheckTTL {
		return s.checkOK
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	c, err := s.dial(ctx)
	if err == nil {
		_ = c.Quit()
		c.Close()
	}
	s.checkAt, s.checkOK = time.Now(), err
	return err
}

// noteDial: kirim berhasil/gagal di tingkat koneksi memperbarui status tanpa menunggu TTL.
func (s *SMTP) noteDial(err error) {
	s.mu.Lock()
	s.checkAt, s.checkOK = time.Now(), err
	s.mu.Unlock()
}

func (s *SMTP) Send(ctx context.Context, d *store.Delivery) (string, error) {
	fromAddr, fromHdr := parseFrom(s.cfg.SMTPFrom)
	domain := fromAddr[strings.LastIndex(fromAddr, "@")+1:]
	rb := make([]byte, 12)
	_, _ = rand.Read(rb)
	msgID := fmt.Sprintf("<%s@%s>", hex.EncodeToString(rb), domain)
	if len(d.Files) > 0 && d.FilePath == nil {
		return "", &SendError{Permanent: true, Err: errNoFilePath}
	}

	c, err := s.dial(ctx)
	if ctx.Err() == nil {
		s.noteDial(err)
	}
	if err != nil {
		return "", &SendError{Err: err}
	}
	defer c.Close()
	if err := c.Mail(fromAddr); err != nil {
		return "", smtpErr(err)
	}
	if err := c.Rcpt(d.Address); err != nil {
		return "", rcptErr(err)
	}
	wc, err := c.Data()
	if err != nil {
		return "", smtpErr(err)
	}
	// isi email ditulis langsung ke koneksi SMTP: lampiran besar tidak ditampung di memori
	bw := bufio.NewWriterSize(wc, 64<<10)
	if err := s.writeMessage(bw, d, fromHdr, msgID, hex.EncodeToString(rb)); err != nil {
		_ = wc.Close()
		return "", &SendError{Err: err}
	}
	if err := bw.Flush(); err != nil {
		return "", &SendError{Err: err}
	}
	if err := wc.Close(); err != nil {
		return "", smtpErr(err)
	}
	_ = c.Quit()
	return msgID, nil
}

// dial membuka sesi SMTP sesuai SMTP_ENCRYPTION, lalu AUTH bila SMTP_USER diisi.
func (s *SMTP) dial(ctx context.Context) (*smtp.Client, error) {
	mode, err := s.Encryption()
	if err != nil {
		return nil, err
	}
	tlsCfg := &tls.Config{ServerName: s.cfg.SMTPHost, MinVersion: tls.VersionTLS12}
	nd := &net.Dialer{Timeout: 10 * time.Second}
	var conn net.Conn
	if mode == "ssl" {
		conn, err = (&tls.Dialer{NetDialer: nd, Config: tlsCfg}).DialContext(ctx, "tcp", s.addr())
	} else {
		conn, err = nd.DialContext(ctx, "tcp", s.addr())
	}
	if err != nil {
		return nil, err
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	c, err := smtp.NewClient(conn, s.cfg.SMTPHost)
	if err != nil {
		stop()
		conn.Close()
		return nil, err
	}
	fail := func(e error) (*smtp.Client, error) {
		c.Close()
		return nil, e
	}
	if mode == "starttls" || mode == "auto" {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(tlsCfg); err != nil {
				return fail(fmt.Errorf("STARTTLS gagal: %w", err))
			}
		} else if mode == "starttls" {
			return fail(errors.New("server SMTP tidak mendukung STARTTLS (SMTP_ENCRYPTION=tls); coba ssl di port 465 atau none"))
		}
	}
	if s.cfg.SMTPUser != "" {
		ok, mechs := c.Extension("AUTH")
		if !ok {
			return fail(errors.New("server SMTP tidak menawarkan AUTH; periksa SMTP_ENCRYPTION/port (Gmail: tls + 587 atau ssl + 465)"))
		}
		var auth smtp.Auth
		if hasMech(mechs, "PLAIN") || !hasMech(mechs, "LOGIN") {
			auth = smtp.PlainAuth("", s.cfg.SMTPUser, s.cfg.SMTPPass, s.cfg.SMTPHost)
		} else {
			auth = &loginAuth{user: s.cfg.SMTPUser, pass: s.cfg.SMTPPass, host: s.cfg.SMTPHost}
		}
		if err := c.Auth(auth); err != nil {
			return fail(fmt.Errorf("login SMTP gagal: %w", err))
		}
	}
	return c, nil
}

func hasMech(list, m string) bool {
	for _, x := range strings.Fields(list) {
		if strings.EqualFold(x, m) {
			return true
		}
	}
	return false
}

// loginAuth: AUTH LOGIN (Office365/Outlook dkk. yang tidak menawarkan PLAIN). Sama seperti PlainAuth,
// kredensial hanya dikirim lewat koneksi TLS (atau ke localhost).
type loginAuth struct{ user, pass, host string }

func (a *loginAuth) Start(si *smtp.ServerInfo) (string, []byte, error) {
	if !si.TLS && a.host != "localhost" && a.host != "127.0.0.1" && a.host != "::1" {
		return "", nil, errors.New("koneksi tidak terenkripsi")
	}
	if si.Name != a.host {
		return "", nil, errors.New("nama host salah")
	}
	return "LOGIN", nil, nil
}

func (a *loginAuth) Next(from []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	switch p := strings.ToLower(strings.TrimSpace(string(from))); {
	case strings.HasPrefix(p, "username"):
		return []byte(a.user), nil
	case strings.HasPrefix(p, "password"):
		return []byte(a.pass), nil
	}
	return nil, fmt.Errorf("tantangan AUTH LOGIN tidak dikenal: %q", from)
}

// smtpErr: balasan 5xx permanen, kecuali batas kirim/kuota (mis. Gmail "550 5.4.5 Daily user sending
// limit exceeded") yang hilang sendiri, jadi di-retry.
func smtpErr(err error) error {
	var te *textproto.Error
	perm := errors.As(err, &te) && te.Code >= 500
	if perm {
		m := strings.ToLower(te.Msg)
		if strings.Contains(m, "5.4.5") || strings.Contains(m, "limit exceeded") || strings.Contains(m, "quota") || strings.Contains(m, "rate limit") {
			perm = false
		}
	}
	return &SendError{Permanent: perm, Err: err}
}

// rcptErr: penolakan RCPT TO. Hanya balasan permanen yang jelas menyatakan alamat tidak ada/tidak
// valid yang dihitung hard bounce: kode status tambahan 5.1.x / 5.2.1, atau teks "user/mailbox
// unknown" dsb. Kode 550/551/553 polos TIDAK cukup — banyak 550 soal relay, SPF, spam, atau blocklist.
func rcptErr(err error) error {
	e := smtpErr(err)
	var se *SendError
	var te *textproto.Error
	if errors.As(e, &se) && se.Permanent && errors.As(err, &te) {
		se.Bounce = isMailboxReject(te.Msg)
	}
	return e
}

var mailboxRejectPhrases = []string{
	"user unknown", "unknown user", "no such user", "user not found", "unknown recipient",
	"recipient unknown", "no such recipient", "recipient not found", "invalid recipient",
	"mailbox unavailable", "mailbox not found", "no such mailbox", "mailbox does not exist",
	"unknown mailbox", "address rejected: user", "does not exist", "account disabled",
	"account has been disabled", "user doesn't exist", "user does not exist", "not a valid mailbox", "mailbox name not allowed",
}

// isMailboxReject: teks balasan RCPT menyatakan alamat/mailbox tidak ada.
func isMailboxReject(msg string) bool {
	m := strings.ToLower(msg)
	if strings.Contains(m, "5.7.") || strings.Contains(m, "relay") || strings.Contains(m, "spam") ||
		strings.Contains(m, "spf") || strings.Contains(m, "dmarc") || strings.Contains(m, "blocked") ||
		strings.Contains(m, "blacklist") || strings.Contains(m, "blocklist") || strings.Contains(m, "policy") {
		return false
	}
	if enhancedCode.MatchString(m) {
		return true
	}
	for _, p := range mailboxRejectPhrases {
		if strings.Contains(m, p) {
			return true
		}
	}
	return false
}

// enhancedCode: kode status RFC 3463 untuk alamat buruk (5.1.x) atau mailbox dinonaktifkan (5.2.1).
var enhancedCode = regexp.MustCompile(`(^|[^0-9.])5\.(1\.[0-9]{1,3}|2\.1)([^0-9]|$)`)

// writeMessage: header + isi (text/html alternatif) + lampiran.
//
//	tanpa lampiran: multipart/alternative{text, html?}
//	dengan lampiran: multipart/mixed{ multipart/alternative{...}, file1, file2, ... }
func (s *SMTP) writeMessage(b *bufio.Writer, d *store.Delivery, fromHdr, msgID, rnd string) error {
	unsub := UnsubscribeURL(s.cfg, "email", d.Address)
	text, htmlBody := d.RenderedBody, ""
	if d.Format == "html" {
		htmlBody = d.RenderedBody
		text = validate.HTMLToText(d.RenderedBody, false)
	}
	text += "\r\n\r\n--\r\nBerhenti berlangganan: " + unsub
	alt, mixed := "a_"+rnd, "m_"+rnd

	h := func(k, v string) { fmt.Fprintf(b, "%s: %s\r\n", k, v) }
	h("From", fromHdr)
	h("To", d.Address)
	h("Subject", mime.QEncoding.Encode("utf-8", d.Subject))
	h("Date", time.Now().Format(time.RFC1123Z))
	h("Message-ID", msgID)
	h("List-Unsubscribe", "<"+unsub+">")
	h("List-Unsubscribe-Post", "List-Unsubscribe=One-Click")
	h("MIME-Version", "1.0")
	if len(d.Files) > 0 {
		h("Content-Type", `multipart/mixed; boundary="`+mixed+`"`)
		fmt.Fprintf(b, "\r\n--%s\r\nContent-Type: multipart/alternative; boundary=\"%s\"\r\n", mixed, alt)
	} else {
		h("Content-Type", `multipart/alternative; boundary="`+alt+`"`)
	}
	b.WriteString("\r\n")
	part := func(ct, body string) {
		fmt.Fprintf(b, "--%s\r\nContent-Type: %s; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n", alt, ct)
		enc := base64.NewEncoder(base64.StdEncoding, &lineWrap{w: b})
		_, _ = io.WriteString(enc, body)
		_ = enc.Close()
		b.WriteString("\r\n")
	}
	part("text/plain", text)
	if htmlBody != "" {
		part("text/html", htmlBody+`<p style="font-size:12px;color:#888"><a href="`+unsub+`">Berhenti berlangganan</a></p>`)
	}
	fmt.Fprintf(b, "--%s--\r\n", alt)
	if len(d.Files) > 0 {
		for _, f := range d.Files {
			b.WriteString("\r\n")
			if err := writeAttachment(b, mixed, d.FilePath(f), f); err != nil {
				return err
			}
		}
		fmt.Fprintf(b, "--%s--\r\n", mixed)
	}
	return nil
}

func parseFrom(s string) (addr, hdr string) {
	if i := strings.Index(s, "<"); i >= 0 {
		return strings.Trim(s[i:], "<> "), s
	}
	return s, s
}
