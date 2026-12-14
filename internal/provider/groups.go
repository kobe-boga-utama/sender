package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"sender/internal/store"
	"sender/internal/validate"
)

// GroupSource mengambil daftar grup (beserta anggota) sebuah sesi langsung dari WhatsApp.
type GroupSource interface {
	Groups(ctx context.Context, session string) ([]store.WAGroup, error)
}

// SessionLister daftar sesi yang ada (untuk sync grup berkala).
type SessionLister interface {
	Sessions(ctx context.Context) ([]WahaSession, error)
}

// SyncGroups mengambil grup sesi dari WhatsApp lalu mengganti cache di SQLite.
// Bila gagal, cache lama dipertahankan dan error dicatat.
// Sync manual dan berkala berbagi status rate limit per sesi, jadi saat WhatsApp menolak dengan
// rate-overlimit tidak ada yang memanggil WAHA lagi sampai jeda habis.
func SyncGroups(ctx context.Context, src GroupSource, st *store.Store, session string) (int, error) {
	if err := groupLimit.check(session); err != nil {
		return 0, err
	}
	gs, err := src.Groups(ctx, session)
	if err != nil {
		if IsRateLimit(err) {
			rl := groupLimit.hit(session, err)
			_ = st.RecordGroupSyncError(context.WithoutCancel(ctx), session, rl.Error())
			return 0, rl
		}
		_ = st.RecordGroupSyncError(context.WithoutCancel(ctx), session, err.Error())
		return 0, err
	}
	groupLimit.ok(session)
	if len(gs) == 0 {
		// sesi yang baru tersambung bisa membalas [] selagi data masih dimuat: jangan hapus cache yang ada
		if old, err := st.ListGroups(ctx, session, ""); err == nil && len(old) > 0 {
			err := fmt.Errorf("WAHA mengembalikan 0 grup (sesi mungkin masih memuat); cache %d grup dipertahankan", len(old))
			_ = st.RecordGroupSyncError(context.WithoutCancel(ctx), session, err.Error())
			return 0, err
		}
	}
	if err := st.ReplaceGroups(ctx, session, gs); err != nil {
		return 0, err
	}
	return len(gs), nil
}

// Jeda setelah WhatsApp membalas rate-overlimit: mulai groupBackoffMin, berlipat dua tiap kali
// masih ditolak, maksimal groupBackoffMax. Kembali ke awal setelah sync berhasil.
const (
	groupBackoffMin = 15 * time.Minute
	groupBackoffMax = 2 * time.Hour
)

// RateLimitError: sync grup ditunda karena WhatsApp membatasi permintaan info grup.
type RateLimitError struct {
	Until time.Time
	Err   error
	// Skipped: WAHA tidak dipanggil karena sesi masih dalam masa jeda.
	Skipped bool
}

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("WhatsApp membatasi permintaan grup (rate-overlimit); sync ditunda sampai %s",
		e.Until.Local().Format("15:04"))
}

func (e *RateLimitError) Unwrap() error { return e.Err }

// RetryAfter: sisa waktu tunggu.
func (e *RateLimitError) RetryAfter() time.Duration { return max(0, time.Until(e.Until)) }

// IsRateLimit: error dari WhatsApp/WAHA karena permintaan terlalu sering. WAHA meneruskan
// penolakan WhatsApp sebagai 500 berisi "status 429: rate-overlimit".
func IsRateLimit(err error) bool {
	if err == nil {
		return false
	}
	var rl *RateLimitError
	if errors.As(err, &rl) {
		return true
	}
	m := strings.ToLower(err.Error())
	return strings.Contains(m, "rate-overlimit") || strings.Contains(m, "status 429") || strings.HasPrefix(m, "waha 429")
}

type groupLimiter struct {
	mu      sync.Mutex
	until   map[string]time.Time
	backoff map[string]time.Duration
	last    map[string]error
}

var groupLimit = &groupLimiter{until: map[string]time.Time{}, backoff: map[string]time.Duration{}, last: map[string]error{}}

func (l *groupLimiter) check(session string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if u := l.until[session]; time.Now().Before(u) {
		return &RateLimitError{Until: u, Err: l.last[session], Skipped: true}
	}
	return nil
}

func (l *groupLimiter) hit(session string, err error) *RateLimitError {
	l.mu.Lock()
	defer l.mu.Unlock()
	d := min(groupBackoffMax, max(groupBackoffMin, 2*l.backoff[session]))
	l.backoff[session] = d
	l.until[session] = time.Now().Add(d)
	l.last[session] = err
	return &RateLimitError{Until: l.until[session], Err: err}
}

func (l *groupLimiter) ok(session string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.until, session)
	delete(l.backoff, session)
	delete(l.last, session)
}

// Groups: GET /api/{session}/groups. Bentuk respons WAHA berbeda per engine (GOWS, NOWEB, WEBJS),
// jadi dibaca secara longgar; lihat parseGroups.
func (w *Waha) Groups(ctx context.Context, session string) ([]store.WAGroup, error) {
	var raw json.RawMessage
	if _, err := w.doN(ctx, "GET", "/api/"+url.PathEscape(session)+"/groups", nil, &raw, 64<<20); err != nil {
		return nil, err
	}
	return parseGroups(raw)
}

// Sessions: semua sesi WAHA beserta statusnya.
func (w *Waha) Sessions(ctx context.Context) ([]WahaSession, error) {
	_, _, s, err := w.Overview(ctx)
	return s, err
}

// parseGroups membaca array grup, atau objek {id: grup} (NOWEB).
func parseGroups(raw json.RawMessage) ([]store.WAGroup, error) {
	var items []map[string]any
	if err := json.Unmarshal(raw, &items); err != nil {
		var byID map[string]map[string]any
		if json.Unmarshal(raw, &byID) != nil {
			return nil, fmt.Errorf("waha: format daftar grup tidak dikenal: %w", err)
		}
		for _, v := range byID {
			items = append(items, v)
		}
	}
	out := make([]store.WAGroup, 0, len(items))
	seen := map[string]bool{}
	for _, it := range items {
		g := parseGroup(it)
		if g.ID == "" || seen[g.ID] {
			continue
		}
		seen[g.ID] = true
		out = append(out, g)
	}
	return out, nil
}

func parseGroup(m map[string]any) store.WAGroup {
	var g store.WAGroup
	g.ID = jid(field(m, "id", "jid"))
	if g.ID == "" || !validate.IsGroupJID(g.ID) {
		return store.WAGroup{}
	}
	g.Name = str(field(m, "subject", "name"))
	g.Description = str(field(m, "desc", "description", "topic"))
	// komunitas: GOWS IsParent/LinkedParentJID/IsDefaultSubGroup, NOWEB isCommunity/linkedParent/isCommunityAnnounce,
	// WEBJS groupMetadata.isParentGroup/parentGroup
	g.Community = truthy(field(m, "isParent", "isCommunity", "isParentGroup"))
	g.ParentID = jid(field(m, "linkedParentJID", "linkedParent", "parentGroup"))
	g.Announcement = truthy(field(m, "isDefaultSubGroup", "isCommunityAnnounce"))
	parts, _ := field(m, "participants").([]any)
	if meta, ok := field(m, "groupMetadata").(map[string]any); ok { // WEBJS
		g.Community = g.Community || truthy(field(meta, "isParentGroup", "isCommunity"))
		if g.ParentID == "" {
			g.ParentID = jid(field(meta, "parentGroup", "linkedParent"))
		}
		g.Announcement = g.Announcement || truthy(field(meta, "defaultSubgroup", "isCommunityAnnounce"))
		if g.Name == "" {
			g.Name = str(field(meta, "subject", "name"))
		}
		if g.Description == "" {
			g.Description = str(field(meta, "desc", "description"))
		}
		if len(parts) == 0 {
			parts, _ = field(meta, "participants").([]any)
		}
	}
	if !validate.IsGroupJID(g.ParentID) || g.ParentID == g.ID {
		g.ParentID = ""
	}
	for _, p := range parts {
		pm, ok := p.(map[string]any)
		if !ok {
			continue
		}
		if wp, ok := parseParticipant(pm); ok {
			g.Participants = append(g.Participants, wp)
		}
	}
	g.Size = len(g.Participants)
	if n, ok := field(m, "size", "participantsCount").(float64); ok && int(n) > g.Size {
		g.Size = int(n)
	}
	return g
}

// parseParticipant: GOWS {JID, PhoneNumber, LID, IsAdmin, IsSuperAdmin},
// NOWEB {id, admin: "admin"|"superadmin"|null}, WEBJS {id: {_serialized}, isAdmin, isSuperAdmin}.
func parseParticipant(m map[string]any) (store.WAParticipant, bool) {
	var p store.WAParticipant
	ids := []string{jid(field(m, "phoneNumber")), jid(field(m, "id")), jid(field(m, "jid")), jid(field(m, "lid"))}
	for _, id := range ids { // utamakan nomor telepon; LID hanya bila nomor tidak diketahui
		if id == "" {
			continue
		}
		if j, ok := validate.NormalizeMention(id, ""); ok {
			if strings.HasSuffix(j, "@c.us") {
				p.ID, p.Phone = j, validate.JIDUser(j)
				break
			}
			if p.ID == "" {
				p.ID = j
			}
		}
	}
	if p.ID == "" {
		return p, false
	}
	for _, k := range []string{"isAdmin", "isSuperAdmin"} {
		if b, _ := field(m, k).(bool); b {
			p.Admin = true
		}
	}
	if r := strings.ToLower(str(field(m, "admin", "role"))); r == "admin" || r == "superadmin" {
		p.Admin = true
	}
	return p, true
}

// field: nilai kunci pertama yang ada, tanpa membedakan huruf besar/kecil.
func field(m map[string]any, keys ...string) any {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			return v
		}
		for mk, v := range m {
			if v != nil && strings.EqualFold(mk, k) {
				return v
			}
		}
	}
	return nil
}

func truthy(v any) bool {
	b, _ := v.(bool)
	return b
}

func str(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

// jid: "x@y" atau {"_serialized": "x@y"} / {"user": "x", "server": "y"}.
func jid(v any) string {
	switch t := v.(type) {
	case string:
		t = strings.ToLower(strings.TrimSpace(t))
		if user, srv, ok := strings.Cut(t, "@"); ok {
			if u, _, dev := strings.Cut(user, ":"); dev { // 628…:12@s.whatsapp.net (id perangkat)
				t = u + "@" + srv
			}
		}
		return t
	case map[string]any:
		if s := str(field(t, "_serialized")); s != "" {
			return strings.ToLower(s)
		}
		if u, s := str(field(t, "user")), str(field(t, "server")); u != "" && s != "" {
			return strings.ToLower(u + "@" + s)
		}
	}
	return ""
}

// Groups mock: grup & komunitas contoh agar fitur grup & mention bisa dicoba tanpa WAHA.
func (m *Mock) Groups(_ context.Context, session string) ([]store.WAGroup, error) {
	if session == "" {
		return nil, errors.New("mock: sesi kosong")
	}
	if m.Session != "" && session != m.Session {
		return nil, fmt.Errorf("mock: sesi %q tidak ada", session)
	}
	p := func(phone string, admin bool) store.WAParticipant {
		return store.WAParticipant{ID: phone + "@c.us", Phone: phone, Admin: admin}
	}
	return []store.WAGroup{
		{ID: "120363000000000001@g.us", Name: "Tim Operasional", Description: "Grup contoh (mock)",
			Participants: []store.WAParticipant{p("6281200000001", true), p("6281200000002", false), p("6281200000003", false)}},
		{ID: "120363000000000002@g.us", Name: "Info Pelanggan",
			Participants: []store.WAParticipant{p("6281200000001", true), p("6281200000004", false)}},
		{ID: "120363000000000010@g.us", Name: "Komunitas Mitra", Description: "Komunitas contoh (mock)", Community: true,
			Participants: []store.WAParticipant{p("6281200000001", true)}},
		{ID: "120363000000000011@g.us", Name: "Komunitas Mitra", ParentID: "120363000000000010@g.us", Announcement: true,
			Participants: []store.WAParticipant{p("6281200000001", true), p("6281200000005", false), p("6281200000006", false)}},
		{ID: "120363000000000012@g.us", Name: "Mitra Jawa Timur", ParentID: "120363000000000010@g.us",
			Participants: []store.WAParticipant{p("6281200000001", true), p("6281200000005", false)}},
	}, nil
}

// Sessions mock: hanya sesi bawaan, selalu WORKING.
func (m *Mock) Sessions(context.Context) ([]WahaSession, error) {
	return []WahaSession{{Name: m.Session, Status: "WORKING", Engine: "MOCK"}}, nil
}
