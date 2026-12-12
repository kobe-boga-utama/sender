package worker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"sender/internal/store"
)

func TestPostCallbackSigned(t *testing.T) {
	var got http.Header
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		body, _ = io.ReadAll(r.Body)
		w.WriteHeader(204)
	}))
	defer srv.Close()
	c := &store.Callback{ID: "cb1", URL: srv.URL, Event: "delivery.sent", Payload: json.RawMessage(`{"event":"delivery.sent"}`)}
	code, err := PostCallback(context.Background(), newCallbackClient(5*time.Second, false), "rahasia", c)
	if err != nil || code != 204 {
		t.Fatalf("post: %d %v", code, err)
	}
	if got.Get("X-Sender-Event") != "delivery.sent" || got.Get("X-Sender-Callback-Id") != "cb1" || string(body) != `{"event":"delivery.sent"}` {
		t.Fatalf("header/body: %v %s", got, body)
	}
	if want := SignCallback("rahasia", got.Get("X-Sender-Timestamp"), body); got.Get("X-Sender-Signature") != want {
		t.Fatalf("signature %q != %q", got.Get("X-Sender-Signature"), want)
	}
}

func TestPostCallbackErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://contoh.test/", http.StatusFound)
	}))
	defer srv.Close()
	c := &store.Callback{ID: "cb", URL: srv.URL, Event: "x", Payload: json.RawMessage(`{}`)}
	// redirect tidak diikuti: dianggap gagal
	if code, err := PostCallback(context.Background(), newCallbackClient(5*time.Second, false), "", c); err == nil || code != 302 {
		t.Fatalf("redirect: %d %v", code, err)
	}
	// CALLBACK_BLOCK_PRIVATE: 127.0.0.1 ditolak saat dial
	if _, err := PostCallback(context.Background(), newCallbackClient(5*time.Second, true), "", c); !errors.Is(err, errPrivateAddr) {
		t.Fatalf("blok privat: %v", err)
	}
}

func TestCallbackBackoff(t *testing.T) {
	if CallbackBackoff(1) != 10*time.Second || CallbackBackoff(3) != 40*time.Second || CallbackBackoff(50) != time.Hour {
		t.Fatal("backoff")
	}
}
