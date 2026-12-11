package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// WAParticipant anggota grup WhatsApp.
type WAParticipant struct {
	ID    string `json:"id"`              // JID yang dipakai untuk mention (628…@c.us atau …@lid)
	Phone string `json:"phone,omitempty"` // nomor (bila diketahui)
	Admin bool   `json:"admin,omitempty"`
}

// WAGroup grup WhatsApp dari cache sesi WAHA.
type WAGroup struct {
	Session      string          `json:"session"`
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Description  string          `json:"description,omitempty"`
	Size         int             `json:"size"`
	Participants []WAParticipant `json:"participants,omitempty"`
	SyncedAt     string          `json:"synced_at"`
	// Community: komunitas (grup induk) — tidak bisa dikirimi pesan, hanya grup di dalamnya.
	Community bool `json:"community,omitempty"`
	// ParentID/ParentName: komunitas tempat grup ini tergabung (kosong = grup lepas).
	ParentID   string `json:"parent_id,omitempty"`
	ParentName string `json:"parent_name,omitempty"`
	// Announcement: grup pengumuman bawaan komunitas.
	Announcement bool `json:"announcement,omitempty"`
}

// GroupSync status sync grup terakhir per sesi.
type GroupSync struct {
	Session     string `json:"session"`
	SyncedAt    string `json:"synced_at,omitempty"` // terakhir berhasil
	AttemptedAt string `json:"attempted_at"`
	Error       string `json:"error,omitempty"`
	Count       int    `json:"count"`       // semua item cache (grup + komunitas)
	Communities int    `json:"communities"` // berapa di antaranya komunitas
}

// ReplaceGroups mengganti seluruh cache grup sesi dengan hasil sync terbaru.
func (s *Store) ReplaceGroups(ctx context.Context, session string, groups []WAGroup) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM wa_groups WHERE session=?`, session); err != nil {
		return err
	}
	ins, err := tx.PrepareContext(ctx, `INSERT INTO wa_groups(session,id,name,description,size,participants,synced_at,community,parent_id,announcement) VALUES(?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(session,id) DO UPDATE SET name=excluded.name, description=excluded.description, size=excluded.size, participants=excluded.participants,
		community=excluded.community, parent_id=excluded.parent_id, announcement=excluded.announcement`)
	if err != nil {
		return err
	}
	defer ins.Close()
	now := Now()
	for _, g := range groups {
		p := g.Participants
		if p == nil {
			p = []WAParticipant{}
		}
		pj, _ := json.Marshal(p)
		size := max(g.Size, len(g.Participants))
		if _, err := ins.ExecContext(ctx, session, g.ID, g.Name, g.Description, size, string(pj), now, g.Community, g.ParentID, g.Announcement); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO wa_group_syncs(session,synced_at,attempted_at,error,count) VALUES(?,?,?,'',?)
		ON CONFLICT(session) DO UPDATE SET synced_at=excluded.synced_at, attempted_at=excluded.attempted_at, error='', count=excluded.count`,
		session, now, now, len(groups)); err != nil {
		return err
	}
	return tx.Commit()
}

// RecordGroupSyncError mencatat sync yang gagal; cache lama dibiarkan.
func (s *Store) RecordGroupSyncError(ctx context.Context, session, msg string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO wa_group_syncs(session,attempted_at,error) VALUES(?,?,?)
		ON CONFLICT(session) DO UPDATE SET attempted_at=excluded.attempted_at, error=excluded.error`, session, Now(), msg)
	return err
}

// ListGroups: grup sesi (tanpa daftar anggota), urut nama; q mencari di nama/id.
func (s *Store) ListGroups(ctx context.Context, session, q string) ([]WAGroup, error) {
	where, args := `g.session=?`, []any{session}
	if q = strings.TrimSpace(q); q != "" {
		where += ` AND (g.name LIKE ? ESCAPE '\' OR g.id LIKE ? ESCAPE '\')`
		like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%"
		args = append(args, like, like)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+groupCols+` FROM wa_groups g`+groupParent+` WHERE `+where+` ORDER BY g.name COLLATE NOCASE, g.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WAGroup{}
	for rows.Next() {
		var g WAGroup
		if err := rows.Scan(g.scanDest()...); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// kolom grup tanpa anggota (urutan sesuai scanDest) + nama komunitas induk.
const (
	groupCols   = `g.session,g.id,g.name,g.description,g.size,g.synced_at,g.community,g.parent_id,g.announcement,COALESCE(p.name,'')`
	groupParent = ` LEFT JOIN wa_groups p ON p.session=g.session AND p.id=g.parent_id AND g.parent_id<>''`
)

func (g *WAGroup) scanDest() []any {
	return []any{&g.Session, &g.ID, &g.Name, &g.Description, &g.Size, &g.SyncedAt, &g.Community, &g.ParentID, &g.Announcement, &g.ParentName}
}

// GetGroup: satu grup beserta anggotanya.
func (s *Store) GetGroup(ctx context.Context, session, id string) (*WAGroup, error) {
	var g WAGroup
	var pj string
	err := s.DB.QueryRowContext(ctx, `SELECT `+groupCols+`,g.participants FROM wa_groups g`+groupParent+` WHERE g.session=? AND g.id=?`, session, id).
		Scan(append(g.scanDest(), &pj)...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(pj), &g.Participants); err != nil {
		return nil, err
	}
	return &g, nil
}

// GroupSyncOf: status sync sesi; nil bila belum pernah.
func (s *Store) GroupSyncOf(ctx context.Context, session string) (*GroupSync, error) {
	all, err := s.groupSyncs(ctx, `WHERE session=?`, session)
	if err != nil || len(all) == 0 {
		return nil, err
	}
	return &all[0], nil
}

// GroupSyncs: status sync semua sesi.
func (s *Store) GroupSyncs(ctx context.Context) ([]GroupSync, error) {
	return s.groupSyncs(ctx, `ORDER BY session`)
}

func (s *Store) groupSyncs(ctx context.Context, tail string, args ...any) ([]GroupSync, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT session,COALESCE(synced_at,''),attempted_at,error,count,
		(SELECT COUNT(*) FROM wa_groups g WHERE g.session=wa_group_syncs.session AND g.community=1) FROM wa_group_syncs `+tail, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []GroupSync{}
	for rows.Next() {
		var g GroupSync
		if err := rows.Scan(&g.Session, &g.SyncedAt, &g.AttemptedAt, &g.Error, &g.Count, &g.Communities); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// DeleteGroupsOf menghapus cache sesi (mis. sesi dihapus dari WAHA).
func (s *Store) DeleteGroupsOf(ctx context.Context, session string) error {
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM wa_groups WHERE session=?`, session); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `DELETE FROM wa_group_syncs WHERE session=?`, session)
	return err
}
