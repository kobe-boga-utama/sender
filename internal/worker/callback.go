package worker

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"syscall"
	"time"

	"sender/internal/store"
)

// SignCallback: tanda tangan header X-Sender-Signature = "sha256=" + hex(HMAC-SHA256(secret, timestamp + "." + body)).
func SignCallback(secret, timestamp string, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(timestamp))
	m.Write([]byte{'.'})
	m.Write(body)
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

// CallbackBackoff: 10s, 20s, 40s, … maksimal 1 jam.
func CallbackBackoff(attempt int) time.Duration {
	d := 10 * time.Second << min(max(0, attempt-1), 9)
	return min(d, time.Hour)
}

var errPrivateAddr = errors.New("alamat callback privat/loopback diblokir (CALLBACK_BLOCK_PRIVATE)")

// newCallbackClient: tanpa mengikuti redirect; bila blockPrivate, IP tujuan diperiksa saat dial
// (setelah resolusi DNS) supaya DNS rebinding tidak bisa melewati pemeriksaan.
func newCallbackClient(timeout time.Duration, blockPrivate bool) *http.Client {
	d := &net.Dialer{Timeout: 5 * time.Second}
	if blockPrivate {
		d.Control = func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
				ip.IsUnspecified() || ip.IsMulticast() {
				return errPrivateAddr
			}
			return nil
		}
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = d.DialContext
	tr.Proxy = nil
	return &http.Client{
		Timeout:       timeout,
		Transport:     tr,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// callbackLoop: mengirim event status ke callback_url broadcast (outbox tabel callbacks).
func (w *Worker) callbackLoop(ctx context.Context, client *http.Client) {
	for ctx.Err() == nil {
		c, err := w.st.ClaimCallback(ctx, w.cfg.CallbackTimeout+time.Minute)
		if err != nil {
			w.log.Error("claim callback gagal", "err", err)
			sleep(ctx, 2*time.Second)
			continue
		}
		if c == nil {
			sleep(ctx, time.Second)
			continue
		}
		w.sendCallback(ctx, client, c)
	}
}

func (w *Worker) sendCallback(ctx context.Context, client *http.Client, c *store.Callback) {
	code, err := PostCallback(ctx, client, w.cfg.CallbackSecret, c)
	if err == nil {
		_ = w.st.MarkCallbackDone(ctx, c.ID, code)
		return
	}
	final := c.AttemptCount >= w.cfg.CallbackMaxAttempts || code == http.StatusGone || errors.Is(err, errPrivateAddr)
	_ = w.st.MarkCallbackRetry(ctx, c.ID, code, err.Error(), time.Now().Add(CallbackBackoff(c.AttemptCount)), final)
	w.log.Warn("callback gagal", "message", c.MessageID, "event", c.Event, "attempt", c.AttemptCount, "code", code, "final", final, "err", err)
}

// PostCallback mengirim satu event. Sukses = balasan 2xx.
func PostCallback(ctx context.Context, client *http.Client, secret string, c *store.Callback) (int, error) {
	body := []byte(c.Payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Sender-Callback/1")
	req.Header.Set("X-Sender-Event", c.Event)
	req.Header.Set("X-Sender-Callback-Id", c.ID)
	req.Header.Set("X-Sender-Timestamp", ts)
	if secret != "" {
		req.Header.Set("X-Sender-Signature", SignCallback(secret, ts, body))
	}
	res, err := client.Do(req)
	if err != nil {
		if errors.Is(err, errPrivateAddr) {
			return 0, errPrivateAddr
		}
		return 0, err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return res.StatusCode, fmt.Errorf("callback dibalas HTTP %d", res.StatusCode)
	}
	return res.StatusCode, nil
}
