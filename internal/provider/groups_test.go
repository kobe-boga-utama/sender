package provider

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sender/internal/config"
	"sender/internal/store"
)

func TestParseGroupsEngines(t *testing.T) {
	cases := map[string]string{
		"GOWS": `[{"JID":"120363000000000001@g.us","Name":"Tim Ops","Topic":"deskripsi","Participants":[
			{"JID":"111111111111111@lid","PhoneNumber":"6281200000001@s.whatsapp.net","IsAdmin":true,"IsSuperAdmin":true},
			{"JID":"6281200000002:7@s.whatsapp.net","IsAdmin":false},
			{"JID":"222222222222222@lid"}]}]`,
		"NOWEB": `{"120363000000000001@g.us":{"id":"120363000000000001@g.us","subject":"Tim Ops","desc":"deskripsi","participants":[
			{"id":"6281200000001@s.whatsapp.net","admin":"superadmin"},
			{"id":"6281200000002@s.whatsapp.net","admin":null},
			{"id":"222222222222222@lid"}]}}`,
		"WEBJS": `[{"id":{"server":"g.us","user":"120363000000000001","_serialized":"120363000000000001@g.us"},"name":"Tim Ops",
			"groupMetadata":{"desc":"deskripsi","participants":[
			{"id":{"_serialized":"6281200000001@c.us"},"isAdmin":true},
			{"id":{"_serialized":"6281200000002@c.us"},"isAdmin":false},
			{"id":{"_serialized":"222222222222222@lid"}}]}},
			{"id":{"_serialized":"6281299999999@c.us"},"name":"bukan grup"}]`,
	}
	for engine, raw := range cases {
		gs, err := parseGroups(json.RawMessage(raw))
		if err != nil || len(gs) != 1 {
			t.Fatalf("%s: %v %+v", engine, err, gs)
		}
		g := gs[0]
		if g.ID != "120363000000000001@g.us" || g.Name != "Tim Ops" || g.Description != "deskripsi" || g.Size != 3 {
			t.Errorf("%s: grup %+v", engine, g)
		}
		want := []store.WAParticipant{
			{ID: "6281200000001@c.us", Phone: "6281200000001", Admin: true},
			{ID: "6281200000002@c.us", Phone: "6281200000002"},
			{ID: "222222222222222@lid"},
		}
		for i, p := range want {
			if g.Participants[i] != p {
				t.Errorf("%s: anggota %d = %+v, mau %+v", engine, i, g.Participants[i], p)
			}
		}
	}
	if _, err := parseGroups(json.RawMessage(`"x"`)); err == nil {
		t.Error("format salah harus error")
	}
}

func TestParseGroupsCommunity(t *testing.T) {
	gs, err := parseGroups(json.RawMessage(`[
		{"JID":"120363000000000010@g.us","Name":"Komunitas","IsParent":true,"LinkedParentJID":""},
		{"JID":"120363000000000011@g.us","Name":"Komunitas","IsParent":false,"IsDefaultSubGroup":true,"LinkedParentJID":"120363000000000010@g.us"},
		{"JID":"120363000000000012@g.us","Name":"Sub","LinkedParentJID":"120363000000000010@g.us"},
		{"id":"120363000000000013@g.us","subject":"NOWEB","isCommunity":true},
		{"JID":"120363000000000014@g.us","Name":"Lepas","LinkedParentJID":"bukan-jid"}]`))
	if err != nil || len(gs) != 5 {
		t.Fatalf("%v %+v", err, gs)
	}
	type k struct {
		comm, ann bool
		parent    string
	}
	want := []k{{true, false, ""}, {false, true, "120363000000000010@g.us"}, {false, false, "120363000000000010@g.us"}, {true, false, ""}, {false, false, ""}}
	for i, w := range want {
		if got := (k{gs[i].Community, gs[i].Announcement, gs[i].ParentID}); got != w {
			t.Errorf("%s: %+v, mau %+v", gs[i].ID, got, w)
		}
	}
}

func TestSyncGroupsKeepsCacheOnError(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	fail, empty := false, false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/groups") {
			http.NotFound(w, r)
			return
		}
		if fail {
			http.Error(w, "session not working", 422)
			return
		}
		if empty {
			w.Write([]byte(`[]`))
			return
		}
		w.Write([]byte(`[{"id":"120363000000000001@g.us","subject":"Tim","participants":[{"id":"6281200000001@c.us"}]}]`))
	}))
	defer srv.Close()
	w := NewWaha(config.Config{WahaURL: srv.URL})

	if n, err := SyncGroups(ctx, w, st, "default"); err != nil || n != 1 {
		t.Fatalf("sync: %d %v", n, err)
	}
	fail = true
	if _, err := SyncGroups(ctx, w, st, "default"); err == nil {
		t.Fatal("sync gagal harus error")
	}
	gs, _ := st.ListGroups(ctx, "default", "")
	if len(gs) != 1 || gs[0].Name != "Tim" {
		t.Fatalf("cache lama harus tetap ada: %+v", gs)
	}
	// daftar kosong (sesi masih memuat) juga tidak boleh menghapus cache
	fail, empty = false, true
	if _, err := SyncGroups(ctx, w, st, "default"); err == nil {
		t.Fatal("daftar kosong dengan cache terisi harus error")
	}
	if gs, _ := st.ListGroups(ctx, "default", ""); len(gs) != 1 {
		t.Fatalf("cache terhapus oleh daftar kosong: %+v", gs)
	}
	// sesi tanpa cache: daftar kosong diterima apa adanya
	if n, err := SyncGroups(ctx, w, st, "lain"); err != nil || n != 0 {
		t.Fatalf("sesi baru tanpa grup: %d %v", n, err)
	}
	s, _ := st.GroupSyncOf(ctx, "default")
	if s == nil || s.Error == "" || s.SyncedAt == "" || s.Count != 1 {
		t.Fatalf("status sync: %+v", s)
	}
	g, err := st.GetGroup(ctx, "default", "120363000000000001@g.us")
	if err != nil || len(g.Participants) != 1 || g.Participants[0].Phone != "6281200000001" {
		t.Fatalf("get: %v %+v", err, g)
	}
}

func TestSendTextToGroupWithMentions(t *testing.T) {
	w, got := wahaStub(t, false)
	d := &store.Delivery{Address: "120363000000000001@g.us", RenderedBody: "Halo @6281200000001", Mentions: []string{"6281200000001@c.us"}}
	if _, err := w.Send(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	r := (*got)[0]
	if r["chatId"] != "120363000000000001@g.us" || r["_path"] != "/api/sendText" {
		t.Fatalf("payload: %+v", r)
	}
	if m, _ := r["mentions"].([]any); len(m) != 1 || m[0] != "6281200000001@c.us" {
		t.Fatalf("mentions: %+v", r["mentions"])
	}
	// nomor biasa tetap memakai @c.us, tanpa field mentions
	*got = nil
	if _, err := w.Send(context.Background(), &store.Delivery{Address: "6281200000009", RenderedBody: "x"}); err != nil {
		t.Fatal(err)
	}
	if r := (*got)[0]; r["chatId"] != "6281200000009@c.us" || r["mentions"] != nil {
		t.Fatalf("payload nomor: %+v", r)
	}
}

func TestSyncGroupsRateLimitBackoff(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	calls, limited := 0, true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if limited {
			http.Error(w, `{"statusCode":500,"exception":{"message":"2 UNKNOWN: info query returned status 429: rate-overlimit"}}`, 500)
			return
		}
		w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	w := NewWaha(config.Config{WahaURL: srv.URL})
	const sess = "rl-test"
	t.Cleanup(func() { groupLimit.ok(sess) })

	_, err = SyncGroups(ctx, w, st, sess)
	var rl *RateLimitError
	if !errors.As(err, &rl) || rl.Skipped || calls != 1 {
		t.Fatalf("429 pertama: err=%v calls=%d", err, calls)
	}
	if d := rl.RetryAfter(); d < groupBackoffMin-time.Minute || d > groupBackoffMin {
		t.Fatalf("jeda %v, mau ~%v", d, groupBackoffMin)
	}
	// selama jeda WAHA tidak dipanggil lagi (manual maupun berkala)
	limited = false
	if _, err := SyncGroups(ctx, w, st, sess); !errors.As(err, &rl) || !rl.Skipped || calls != 1 {
		t.Fatalf("saat jeda: err=%v calls=%d", err, calls)
	}
	if s, _ := st.GroupSyncOf(ctx, sess); s == nil || !strings.Contains(s.Error, "rate-overlimit") {
		t.Fatalf("status sync: %+v", s)
	}
	// jeda berlipat bila masih ditolak setelah jeda habis
	groupLimit.mu.Lock()
	groupLimit.until[sess] = time.Now()
	groupLimit.mu.Unlock()
	limited = true
	if _, err := SyncGroups(ctx, w, st, sess); !errors.As(err, &rl) || rl.RetryAfter() < 2*groupBackoffMin-time.Minute {
		t.Fatalf("jeda kedua: %v", err)
	}
	// berhasil setelah jeda: status rate limit direset
	groupLimit.mu.Lock()
	groupLimit.until[sess] = time.Now()
	groupLimit.mu.Unlock()
	limited = false
	if _, err := SyncGroups(ctx, w, st, sess); err != nil {
		t.Fatalf("setelah jeda: %v", err)
	}
	if groupLimit.check(sess) != nil || groupLimit.backoff[sess] != 0 {
		t.Fatal("status rate limit harus direset setelah berhasil")
	}
	if IsRateLimit(errors.New("waha 500: session not working")) {
		t.Fatal("error biasa bukan rate limit")
	}
}
