package api

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestGroupSyncAndMentions(t *testing.T) {
	srv, st, key := testServer(t) // WAHA nil = sumber grup mock, sesi bawaan "default"
	const grp = "120363000000000001@g.us"

	// belum sync: cache kosong, mention "all" ditolak
	code, out := call(t, srv, key, "GET", "/api/v1/wa/groups?session=default", nil)
	if code != 200 || out["total"].(float64) != 0 || out["sync"] != nil {
		t.Fatalf("list awal: %d %v", code, out)
	}
	msg := func(rc map[string]any) (int, map[string]any) {
		return call(t, srv, key, "POST", "/api/v1/messages", map[string]any{
			"channels": []string{"wa"}, "wa_session": "default", "body": "Rapat jam 9", "recipients": []any{rc}})
	}
	if code, out := msg(map[string]any{"group": grp, "mentions": []string{"all"}}); code != 400 {
		t.Fatalf("all tanpa cache harus 400: %d %v", code, out)
	}

	// sync manual, lalu cooldown
	code, out = call(t, srv, key, "POST", "/api/v1/wa/groups/sync?session=default", nil)
	if code != 200 || out["count"].(float64) != 5 {
		t.Fatalf("sync: %d %v", code, out)
	}
	if code, _ := call(t, srv, key, "POST", "/api/v1/wa/groups/sync?session=default", nil); code != 429 {
		t.Fatalf("cooldown: %d", code)
	}
	code, out = call(t, srv, key, "GET", "/api/v1/wa/groups?session=default&q=operasional", nil)
	if items, _ := out["items"].([]any); code != 200 || len(items) != 1 || items[0].(map[string]any)["size"].(float64) != 3 {
		t.Fatalf("cari: %d %v", code, out)
	}
	code, out = call(t, srv, key, "GET", "/api/v1/wa/groups/"+url.PathEscape(grp), nil)
	if p, _ := out["participants"].([]any); code != 200 || len(p) != 3 {
		t.Fatalf("detail: %d %v", code, out)
	}
	if code, _ := call(t, srv, key, "GET", "/api/v1/wa/groups/120363999999999999", nil); code != 404 {
		t.Fatalf("grup tak dikenal: %d", code)
	}

	// kirim ke grup dengan mention semua anggota + satu nomor lokal; {{mention}} menaruh token di tengah
	code, out = call(t, srv, key, "POST", "/api/v1/messages", map[string]any{
		"channels": []string{"wa", "email"}, "subject": "s", "body": "Halo {{mention}}, rapat jam 9",
		"recipients": []any{
			map[string]any{"group": "120363000000000001", "mentions": []string{"all", "081200000009"}},
			map[string]any{"name": "Budi", "phone": "081200000005", "mentions": []string{"6281200000001"}},
		}})
	if code != 202 {
		t.Fatalf("kirim: %d %v", code, out)
	}
	time.Sleep(2 * time.Millisecond)
	d, err := st.Claim(t.Context(), "wa", time.Minute, nil)
	if err != nil || d == nil {
		t.Fatal(err)
	}
	if d.Address != grp || d.Name != "Tim Operasional" || len(d.Mentions) != 4 || d.Mentions[3] != "6281200000009@c.us" {
		t.Fatalf("delivery grup: %+v", d)
	}
	if want := "Halo @6281200000001 @6281200000002 @6281200000003 @6281200000009, rapat jam 9"; d.RenderedBody != want {
		t.Fatalf("isi grup: %q", d.RenderedBody)
	}
	d, _ = st.Claim(t.Context(), "wa", time.Minute, nil)
	if d == nil || d.Address != "6281200000005" || d.RenderedBody != "Halo @6281200000001, rapat jam 9" {
		t.Fatalf("delivery nomor: %+v", d)
	}
	if _, err := st.Claim(t.Context(), "email", time.Minute, nil); err != nil {
		t.Fatal(err)
	}

	// validasi
	for _, rc := range []map[string]any{
		{"group": grp, "phone": "0812345678"},
		{"group": "bukan-grup"},
		{"phone": "0812345678", "mentions": []string{"all"}},
		{"group": grp, "mentions": []string{"budi"}},
	} {
		if code, out := msg(rc); code != 400 {
			t.Errorf("%v harus 400: %d %v", rc, code, out)
		}
	}

	// preview menampilkan mention
	code, out = call(t, srv, key, "POST", "/api/v1/preview", map[string]any{"channels": []string{"wa"}, "body": "Info",
		"recipient": map[string]any{"group": grp, "mentions": []string{"081200000004"}}})
	if wa, _ := out["wa"].(map[string]any); code != 200 || wa["body"] != "Info\n\n@6281200000004" {
		t.Fatalf("preview: %d %v", code, out)
	}
}

func TestWebhookStopInGroupIgnored(t *testing.T) {
	srv, st, key := testServer(t)
	for _, from := range []string{"120363000000000001@g.us", "6281200000007@c.us"} {
		call(t, srv, key, "POST", "/webhooks/waha", map[string]any{"event": "message", "payload": map[string]any{"from": from, "body": "STOP"}})
	}
	if st.OptedOut(t.Context(), "wa", "120363000000000001") || st.OptedOut(t.Context(), "wa", "120363000000000001@g.us") {
		t.Fatal("stop di grup tidak boleh membuat opt-out")
	}
	if !st.OptedOut(t.Context(), "wa", "6281200000007") {
		t.Fatal("stop dari chat pribadi harus opt-out")
	}
}

func TestGroupNameOptOutAndMockSession(t *testing.T) {
	srv, st, key := testServer(t)
	const grp = "120363000000000001@g.us"
	if code, _ := call(t, srv, key, "POST", "/api/v1/wa/groups/sync?session=lain", nil); code != 404 {
		t.Fatalf("mock: sesi tak dikenal harus 404, dapat %d", code)
	}
	if code, _ := call(t, srv, key, "POST", "/api/v1/wa/groups/sync", nil); code != 200 {
		t.Fatalf("sync: %d", code)
	}
	if err := st.AddOptOut(t.Context(), "wa", "6281200000002", ""); err != nil {
		t.Fatal(err)
	}
	code, out := call(t, srv, key, "POST", "/api/v1/messages", map[string]any{
		"channels": []string{"wa"}, "body": "Halo {{nama}}",
		"recipients": []any{map[string]any{"group": grp, "mentions": []string{"all", "@081200000002"}}}})
	if code != 202 {
		t.Fatalf("kirim: %d %v", code, out)
	}
	time.Sleep(2 * time.Millisecond)
	d, _ := st.Claim(t.Context(), "wa", time.Minute, nil)
	if d == nil || len(d.Mentions) != 2 || d.Mentions[0] != "6281200000001@c.us" || d.Mentions[1] != "6281200000003@c.us" {
		t.Fatalf("anggota opt-out harus dilewati: %+v", d)
	}
	if want := "Halo Tim Operasional\n\n@6281200000001 @6281200000003"; d.RenderedBody != want {
		t.Fatalf("{{nama}} grup: %q", d.RenderedBody)
	}
	code, out = call(t, srv, key, "POST", "/api/v1/preview", map[string]any{"channels": []string{"wa"}, "body": "Halo {{nama}}",
		"recipient": map[string]any{"group": grp}})
	if wa, _ := out["wa"].(map[string]any); code != 200 || wa["body"] != "Halo Tim Operasional" {
		t.Fatalf("preview: %d %v", code, out)
	}
}

func TestGroupCommunities(t *testing.T) {
	srv, st, key := testServer(t)
	if code, out := call(t, srv, key, "POST", "/api/v1/wa/groups/sync?session=default", nil); code != 200 {
		t.Fatalf("sync: %d %v", code, out)
	}
	_, out := call(t, srv, key, "GET", "/api/v1/wa/groups?session=default&q=mitra", nil)
	byID := map[string]map[string]any{}
	for _, it := range out["items"].([]any) {
		g := it.(map[string]any)
		byID[g["id"].(string)] = g
	}
	if c := byID["120363000000000010@g.us"]; c == nil || c["community"] != true {
		t.Fatalf("komunitas: %v", out)
	}
	if g := byID["120363000000000012@g.us"]; g == nil || g["parent_id"] != "120363000000000010@g.us" || g["parent_name"] != "Komunitas Mitra" || g["community"] != nil {
		t.Fatalf("grup anggota komunitas: %v", g)
	}
	if g := byID["120363000000000011@g.us"]; g == nil || g["announcement"] != true {
		t.Fatalf("grup pengumuman: %v", g)
	}
	if gs, err := st.GroupSyncs(t.Context()); err != nil || len(gs) != 1 || gs[0].Count != 5 || gs[0].Communities != 1 {
		t.Fatalf("status sync: %v %+v", err, gs)
	}

	// kirim ke induk komunitas ditolak dan menyebut grup pengumumannya
	code, out := call(t, srv, key, "POST", "/api/v1/messages", map[string]any{
		"channels": []string{"wa"}, "body": "x", "recipients": []any{map[string]any{"group": "120363000000000010@g.us"}}})
	if code != 400 || !strings.Contains(fmt.Sprint(out), "120363000000000011@g.us") {
		t.Fatalf("kirim ke komunitas harus 400: %d %v", code, out)
	}
	if code, out := call(t, srv, key, "POST", "/api/v1/messages", map[string]any{
		"channels": []string{"wa"}, "body": "x", "recipients": []any{map[string]any{"group": "120363000000000011@g.us"}}}); code != 202 {
		t.Fatalf("kirim ke grup pengumuman: %d %v", code, out)
	}
}
