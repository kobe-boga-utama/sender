package api

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"strconv"
	"strings"
	"time"

	"sender/internal/provider"
	"sender/internal/store"
	"sender/internal/validate"
)

// cooldown sync manual per sesi: melindungi WAHA dari klik/klien yang berulang.
const groupSyncCooldown = 15 * time.Second

// groupSession: parameter ?session= (kosong = sesi bawaan).
func (s *Server) groupSession(w http.ResponseWriter, r *http.Request) (string, bool) {
	name := strings.TrimSpace(r.URL.Query().Get("session"))
	if name == "" {
		name = s.cfg.WahaSession
	}
	if !validSessionName(name) {
		writeErr(w, 400, "nama sesi tidak valid", nil)
		return "", false
	}
	return name, true
}

// listGroups: GET /api/v1/wa/groups?session=&q= — dibaca dari cache SQLite, tidak memanggil WAHA.
func (s *Server) listGroups(w http.ResponseWriter, r *http.Request, _ caller) {
	sess, ok := s.groupSession(w, r)
	if !ok {
		return
	}
	items, err := s.st.ListGroups(r.Context(), sess, r.URL.Query().Get("q"))
	if err != nil {
		s.log.Error("list groups", "err", err)
		writeErr(w, 500, "gagal membaca", nil)
		return
	}
	sync, _ := s.st.GroupSyncOf(r.Context(), sess)
	writeJSON(w, 200, map[string]any{"session": sess, "items": items, "total": len(items), "sync": sync,
		"auto_sync_minutes": int(s.cfg.WAGroupSync.Minutes())})
}

// getGroup: GET /api/v1/wa/groups/{id}?session= — satu grup beserta anggotanya (dari cache).
func (s *Server) getGroup(w http.ResponseWriter, r *http.Request, _ caller) {
	sess, ok := s.groupSession(w, r)
	if !ok {
		return
	}
	id, ok := validate.NormalizeGroup(r.PathValue("id"))
	if !ok {
		writeErr(w, 400, "id grup tidak valid", nil)
		return
	}
	g, err := s.st.GetGroup(r.Context(), sess, id)
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, 404, "grup tidak ada di cache sesi "+sess+" (sync grup bila baru bergabung)", nil)
		return
	} else if err != nil {
		writeErr(w, 500, "gagal membaca", nil)
		return
	}
	writeJSON(w, 200, g)
}

// syncGroups: POST /api/v1/wa/groups/sync?session= — ambil ulang grup dari WAHA sekarang.
func (s *Server) syncGroups(w http.ResponseWriter, r *http.Request, c caller) {
	sess, ok := s.groupSession(w, r)
	if !ok {
		return
	}
	s.mu.Lock()
	key := "groups:" + sess
	if wait := groupSyncCooldown - time.Since(s.lastTest[key]); wait > 0 {
		s.mu.Unlock()
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		writeErr(w, 429, "sync grup baru saja dijalankan, coba lagi sebentar", nil)
		return
	}
	if m, mock := s.groups.(*provider.Mock); mock && m.Session != "" && sess != m.Session {
		s.mu.Unlock()
		writeErr(w, 404, "sesi "+sess+" tidak ada (mode mock hanya punya sesi "+m.Session+")", nil)
		return
	}
	s.lastTest[key] = time.Now()
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	n, err := provider.SyncGroups(ctx, s.groups, s.st, sess)
	sync, _ := s.st.GroupSyncOf(r.Context(), sess)
	if rl := (*provider.RateLimitError)(nil); errors.As(err, &rl) {
		// cooldown tetap berlaku: mengulang saat dibatasi hanya memperpanjang blokir WhatsApp
		s.log.Warn("sync grup manual ditunda: rate limit WhatsApp", "session", sess, "by", c.name, "until", rl.Until)
		w.Header().Set("Retry-After", strconv.Itoa(int(rl.RetryAfter().Seconds())+1))
		writeErr(w, 429, rl.Error(), map[string]any{"sync": sync})
		return
	}
	if err != nil {
		// gagal tidak memakai jatah cooldown: pengguna boleh langsung mencoba lagi
		s.mu.Lock()
		delete(s.lastTest, key)
		s.mu.Unlock()
		s.log.Warn("sync grup manual gagal", "session", sess, "by", c.name, "err", err)
		writeErr(w, 502, "sync grup gagal: "+err.Error(), map[string]any{"sync": sync})
		return
	}
	s.log.Info("sync grup manual", "session", sess, "groups", n, "by", c.name)
	s.audit(r, c, "wa.groups_sync", sess, map[string]int{"groups": n})
	writeJSON(w, 200, map[string]any{"session": sess, "count": n, "sync": sync})
}

// waTarget menentukan alamat WA penerima (nomor atau grup) dan JID yang di-mention.
// "all" di mentions = semua anggota grup menurut cache. name = nama grup dari cache (bila ada).
// Nomor yang sudah opt-out (STOP) tidak ikut di-mention.
func (s *Server) waTarget(ctx context.Context, session string, rc recipient) (addr string, mentions []string, name string, errs []fieldErr) {
	bad := func(f, m string) { errs = append(errs, fieldErr{-1, f, m}) }
	group := strings.TrimSpace(rc.Group)
	if group != "" {
		if strings.TrimSpace(rc.Phone) != "" {
			bad("group", "isi salah satu: phone atau group")
			return
		}
		var ok bool
		if addr, ok = validate.NormalizeGroup(group); !ok {
			bad("group", "id grup tidak valid (contoh 120363…@g.us)")
			return
		}
	} else if strings.TrimSpace(rc.Phone) != "" {
		var ok bool
		if addr, ok = validate.NormalizePhone(rc.Phone, s.cfg.CountryCode); !ok {
			bad("phone", "bukan nomor E.164 yang valid")
			return
		}
	}
	var cached *store.WAGroup
	if addr != "" && validate.IsGroupJID(addr) {
		if g, err := s.st.GetGroup(ctx, session, addr); err == nil {
			cached, name = g, g.Name
		}
	}
	if cached != nil && cached.Community {
		// WhatsApp menolak pesan ke grup induk komunitas; pengumuman dikirim lewat grup pengumumannya
		msg := addr + " adalah komunitas, bukan grup: kirim ke grup di dalamnya"
		if ann := s.communityAnnouncement(ctx, session, addr); ann != "" {
			msg += " (grup pengumuman: " + ann + ")"
		}
		bad("group", msg)
		return
	}
	seen := map[string]bool{}
	add := func(j string) {
		if validate.IsUserJID(j) && s.st.OptedOut(ctx, "wa", validate.JIDUser(j)) {
			seen[j] = true
			return
		}
		if !seen[j] {
			seen[j] = true
			mentions = append(mentions, j)
		}
	}
	for _, m := range rc.Mentions {
		m = strings.TrimSpace(m)
		switch {
		case m == "":
		case strings.EqualFold(m, validate.MentionAll):
			if addr == "" || !validate.IsGroupJID(addr) {
				bad("mentions", `"all" hanya untuk penerima grup`)
			} else if cached == nil {
				bad("mentions", "grup "+addr+" belum ada di cache sesi "+session+": sync grup dulu (POST /api/v1/wa/groups/sync)")
			} else {
				for _, p := range cached.Participants {
					if p.Phone != "" && s.st.OptedOut(ctx, "wa", p.Phone) {
						continue // anggota ber-LID: nomor dari cache dipakai untuk cek opt-out
					}
					add(p.ID)
				}
			}
		default:
			if j, ok := validate.NormalizeMention(m, s.cfg.CountryCode); ok {
				add(j)
			} else {
				bad("mentions", "mention tidak valid: "+m)
			}
		}
	}
	return
}

// communityAnnouncement: id grup pengumuman komunitas (dari cache), kosong bila tidak diketahui.
func (s *Server) communityAnnouncement(ctx context.Context, session, community string) string {
	gs, err := s.st.ListGroups(ctx, session, "")
	if err != nil {
		return ""
	}
	for _, g := range gs {
		if g.ParentID == community && g.Announcement {
			return g.ID
		}
	}
	return ""
}

// waVars: variabel untuk render WA; {{mention}} = daftar "@nomor" yang di-mention,
// {{nama}}/{{name}} = name (mis. nama grup dari cache) bila penerima tidak memberi nama.
func waVars(vars map[string]string, mentions []string, name string) map[string]string {
	fillName := name != "" && strings.TrimSpace(vars["nama"]) == "" && strings.TrimSpace(vars["name"]) == ""
	if len(mentions) == 0 && !fillName {
		return vars
	}
	out := make(map[string]string, len(vars)+1)
	maps.Copy(out, vars)
	if fillName {
		out["nama"], out["name"] = name, name
	}
	if _, set := out["mention"]; !set && len(mentions) > 0 {
		out["mention"] = validate.MentionText(mentions)
	}
	return out
}
