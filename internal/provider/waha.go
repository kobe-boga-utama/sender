package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"sender/internal/config"
	"sender/internal/store"
)

// ---------------- WhatsApp: WAHA ----------------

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
