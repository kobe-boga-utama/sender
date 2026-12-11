// Package provider: pengirim ke WAHA (WhatsApp), SMTP (Mailpit/provider), dan mock WA untuk dev.
package provider

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/smtp"
	"net/textproto"
	"net/url"
	"strings"
	"time"

	"sender/internal/config"
	"sender/internal/store"
	"sender/internal/validate"
)

// SendError membedakan error permanen (tidak di-retry) dan sementara.
type SendError struct {
	Permanent bool
	Err       error
}

func (e *SendError) Error() string { return e.Err.Error() }
func (e *SendError) Unwrap() error { return e.Err }

type Sender interface {
	Send(ctx context.Context, d *store.Delivery) (providerID string, err error)
}

// SessionChecker dipakai worker WA untuk berhenti saat sesi WAHA putus.
type SessionChecker interface {
	SessionStatus(ctx context.Context, session string) (string, error)
}

// ---------------- WAHA ----------------

type Waha struct {
	cfg  config.Config
	http *http.Client
}

func NewWaha(cfg config.Config) *Waha {
	// tanpa Timeout klien: batas waktu diatur lewat ctx (kirim file besar butuh lebih dari 30 detik)
	return &Waha{cfg: cfg, http: &http.Client{}}
}

func (w *Waha) do(ctx context.Context, method, path string, body any, out any) (int, error) {
	return w.doN(ctx, method, path, body, out, 1<<20)
}

// doN seperti do dengan batas ukuran respons limit byte (daftar grup beserta anggotanya bisa besar).
func (w *Waha) doN(ctx context.Context, method, path string, body any, out any, limit int64) (int, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
	}
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(w.cfg.WahaURL, "/")+path, rd)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if w.cfg.WahaAPIKey != "" {
		req.Header.Set("X-Api-Key", w.cfg.WahaAPIKey)
	}
	resp, err := w.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if int64(len(b)) > limit && resp.StatusCode < 300 {
		return resp.StatusCode, fmt.Errorf("waha: respons melebihi %d MB", limit>>20)
	}
	if resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("waha %d: %s", resp.StatusCode, truncate(string(b), 200))
	}
	if out != nil {
		return resp.StatusCode, json.Unmarshal(b, out)
	}
	return resp.StatusCode, nil
}

func (w *Waha) Send(ctx context.Context, d *store.Delivery) (string, error) {
	if len(d.Files) > 0 || len(d.Links) > 0 {
		return w.sendWithFiles(ctx, d)
	}
	return w.post(ctx, "/api/sendText", textPayload(w.sessionOf(d), ChatID(d.Address), d.RenderedBody, d.Mentions))
}

// ChatID: alamat delivery WA -> chat id WAHA. Nomor (digit) menjadi "…@c.us"; id grup ("…@g.us") dipakai apa adanya.
func ChatID(address string) string {
	if strings.Contains(address, "@") {
		return address
	}
	return address + "@c.us"
}

func textPayload(session, chatID, text string, mentions []string) map[string]any {
	p := map[string]any{"session": session, "chatId": chatID, "text": text}
	if len(mentions) > 0 {
		p["mentions"] = mentions
	}
	return p
}

// sessionOf memilih sesi WAHA untuk delivery; kosong = sesi bawaan.
func (w *Waha) sessionOf(d *store.Delivery) string {
	if d.Session != "" {
		return d.Session
	}
	return w.cfg.WahaSession
}

// SendText mengirim teks lewat sesi tertentu; phone berupa digit E.164 tanpa "+".
func (w *Waha) SendText(ctx context.Context, session, phone, text string) (string, error) {
	return w.post(ctx, "/api/sendText", textPayload(session, ChatID(phone), text, nil))
}

// post mengirim satu pesan (teks/file) ke WAHA dan mengembalikan id pesan WhatsApp.
func (w *Waha) post(ctx context.Context, path string, payload any) (string, error) {
	var res struct {
		ID json.RawMessage `json:"id"`
	}
	code, err := w.do(ctx, "POST", path, payload, &res)
	if err != nil {
		// 4xx (kecuali 408/429) = permanen, mis. nomor tidak terdaftar di WhatsApp
		perm := code >= 400 && code < 500 && code != 408 && code != 429
		// WAHA (GOWS) membalas 500 untuk nomor yang tidak terdaftar di WhatsApp: retry tidak akan berhasil
		if notOnWhatsApp(err.Error()) {
			perm = true
			err = fmt.Errorf("nomor tidak terdaftar di WhatsApp: %w", err)
		}
		return "", &SendError{Permanent: perm, Err: err}
	}
	id := strings.Trim(string(res.ID), `"`)
	var obj struct {
		Serialized string `json:"_serialized"`
		ID         string `json:"id"`
	}
	if json.Unmarshal(res.ID, &obj) == nil && (obj.Serialized != "" || obj.ID != "") {
		id = obj.Serialized
		if id == "" {
			id = obj.ID
		}
	}
	if id == "" || id == "null" {
		return "", &SendError{Err: errors.New("waha: respons tanpa id pesan")}
	}
	return id, nil
}

func notOnWhatsApp(msg string) bool {
	m := strings.ToLower(msg)
	for _, k := range []string{"not on whatsapp", "no lid found", "not registered"} {
		if strings.Contains(m, k) {
			return true
		}
	}
	return false
}

func (w *Waha) SessionStatus(ctx context.Context, session string) (string, error) {
	var res struct {
		Status string `json:"status"`
	}
	if _, err := w.do(ctx, "GET", "/api/sessions/"+url.PathEscape(session), nil, &res); err != nil {
		return "", err
	}
	return res.Status, nil
}

// CreateSession membuat sesi baru dan langsung menjalankannya (status akan menjadi SCAN_QR_CODE).
func (w *Waha) CreateSession(ctx context.Context, name string) error {
	_, err := w.do(ctx, "POST", "/api/sessions", map[string]any{"name": name, "start": true}, nil)
	return err
}

// StartSession menjalankan sesi yang STOPPED/FAILED supaya QR bisa di-scan.
func (w *Waha) StartSession(ctx context.Context, name string) error {
	_, err := w.do(ctx, "POST", "/api/sessions/"+url.PathEscape(name)+"/start", nil, nil)
	return err
}

// DeleteSession menghentikan dan menghapus sesi (termasuk data loginnya).
func (w *Waha) DeleteSession(ctx context.Context, name string) error {
	_, err := w.do(ctx, "DELETE", "/api/sessions/"+url.PathEscape(name), nil, nil)
	return err
}

// QR mengambil gambar QR login sesi (base64) saat status SCAN_QR_CODE.
func (w *Waha) QR(ctx context.Context, name string) (mime, data string, err error) {
	var res struct {
		Mimetype string `json:"mimetype"`
		Data     string `json:"data"`
	}
	if _, err = w.do(ctx, "GET", "/api/"+url.PathEscape(name)+"/auth/qr", nil, &res); err != nil {
		return
	}
	return res.Mimetype, res.Data, nil
}

// WahaSession ringkasan sesi untuk ditampilkan di UI.
type WahaSession struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Engine string `json:"engine"`
	Me     string `json:"me"` // nama/nomor akun yang tersambung
}

// Overview mengambil versi server dan daftar sesi (termasuk yang STOPPED).
func (w *Waha) Overview(ctx context.Context) (version, engine string, sessions []WahaSession, err error) {
	var v struct {
		Version string `json:"version"`
		Engine  string `json:"engine"`
		Tier    string `json:"tier"`
	}
	if _, err = w.do(ctx, "GET", "/api/server/version", nil, &v); err != nil {
		return
	}
	version, engine = v.Version, v.Engine
	if v.Tier != "" {
		version += " (" + v.Tier + ")"
	}
	var raw []struct {
		Name   string `json:"name"`
		Status string `json:"status"`
		Me     *struct {
			ID       string `json:"id"`
			PushName string `json:"pushName"`
		} `json:"me"`
		Engine struct {
			Engine string `json:"engine"`
		} `json:"engine"`
	}
	if _, err = w.do(ctx, "GET", "/api/sessions?all=true", nil, &raw); err != nil {
		return
	}
	sessions = []WahaSession{}
	for _, r := range raw {
		s := WahaSession{Name: r.Name, Status: r.Status, Engine: r.Engine.Engine}
		if r.Me != nil {
			s.Me = r.Me.PushName
			if id, _, ok := strings.Cut(r.Me.ID, "@"); ok {
				if s.Me != "" {
					s.Me += " · "
				}
				s.Me += id
			}
		}
		sessions = append(sessions, s)
	}
	return
}

// ---------------- Mock WA (WAHA_URL kosong) ----------------

// Mock mensimulasikan WAHA: sukses, lalu ack delivered/read lewat callback.
// Nomor berakhiran "0000" gagal permanen, "9999" gagal sementara (untuk uji retry).
type Mock struct {
	Ack     func(providerID, status string)
	Session string // nama sesi bawaan (untuk daftar sesi & grup contoh)
}

func (m *Mock) Send(ctx context.Context, d *store.Delivery) (string, error) {
	switch {
	case strings.HasSuffix(d.Address, "0000"):
		return "", &SendError{Permanent: true, Err: errors.New("mock: nomor tidak terdaftar di WhatsApp")}
	case strings.HasSuffix(d.Address, "9999"):
		return "", &SendError{Err: errors.New("mock: timeout")}
	}
	id := "mock_" + store.NewID()
	if m.Ack != nil {
		go func() {
			time.Sleep(2 * time.Second)
			m.Ack(id, "delivered")
			time.Sleep(3 * time.Second)
			m.Ack(id, "read")
		}()
	}
	return id, nil
}

func (m *Mock) SessionStatus(context.Context, string) (string, error) { return "WORKING", nil }

// ---------------- SMTP ----------------

type SMTP struct {
	cfg  config.Config
	From string
}

func NewSMTP(cfg config.Config) *SMTP { return &SMTP{cfg: cfg} }

func (s *SMTP) addr() string { return net.JoinHostPort(s.cfg.SMTPHost, s.cfg.SMTPPort) }

func (s *SMTP) Check() error {
	c, err := net.DialTimeout("tcp", s.addr(), 3*time.Second)
	if err != nil {
		return err
	}
	return c.Close()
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
	if err != nil {
		return "", &SendError{Err: err}
	}
	defer c.Close()
	if err := c.Mail(fromAddr); err != nil {
		return "", smtpErr(err)
	}
	if err := c.Rcpt(d.Address); err != nil {
		return "", smtpErr(err)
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

// dial membuka sesi SMTP: TLS langsung untuk port 465, STARTTLS bila didukung server, lalu AUTH.
func (s *SMTP) dial(ctx context.Context) (*smtp.Client, error) {
	var conn net.Conn
	var err error
	nd := &net.Dialer{Timeout: 10 * time.Second}
	if s.cfg.SMTPPort == "465" {
		conn, err = (&tls.Dialer{NetDialer: nd, Config: &tls.Config{ServerName: s.cfg.SMTPHost}}).DialContext(ctx, "tcp", s.addr())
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
	if ok, _ := c.Extension("STARTTLS"); ok && s.cfg.SMTPPort != "465" {
		if err := c.StartTLS(&tls.Config{ServerName: s.cfg.SMTPHost}); err != nil {
			c.Close()
			return nil, err
		}
	}
	if s.cfg.SMTPUser != "" {
		if ok, _ := c.Extension("AUTH"); ok {
			if err := c.Auth(smtp.PlainAuth("", s.cfg.SMTPUser, s.cfg.SMTPPass, s.cfg.SMTPHost)); err != nil {
				c.Close()
				return nil, err
			}
		}
	}
	return c, nil
}

func smtpErr(err error) error {
	var te *textproto.Error
	return &SendError{Permanent: errors.As(err, &te) && te.Code >= 500, Err: err}
}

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

// ---------------- unsubscribe token ----------------

func UnsubscribeURL(cfg config.Config, channel, address string) string {
	return strings.TrimRight(cfg.PublicURL, "/") + "/unsubscribe?t=" + SignToken(cfg.UnsubSecret, channel, address)
}

func parseFrom(s string) (addr, hdr string) {
	if i := strings.Index(s, "<"); i >= 0 {
		return strings.Trim(s[i:], "<> "), s
	}
	return s, s
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
