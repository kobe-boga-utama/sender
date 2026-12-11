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
}

// GroupSync status sync grup terakhir per sesi.
type GroupSync struct {
	Session     string `json:"session"`
	SyncedAt    string `json:"synced_at,omitempty"` // terakhir berhasil
	AttemptedAt string `json:"attempted_at"`
	Error       string `json:"error,omitempty"`
	Count       int    `json:"count"`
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
	ins, err := tx.PrepareContext(ctx, `INSERT INTO wa_groups(session,id,name,description,size,participants,synced_at) VALUES(?,?,?,?,?,?,?)
		ON CONFLICT(session,id) DO UPDATE SET name=excluded.name, description=excluded.description, size=excluded.size, participants=excluded.participants`)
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
		if _, err := ins.ExecContext(ctx, session, g.ID, g.Name, g.Description, size, string(pj), now); err != nil {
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
	where, args := `session=?`, []any{session}
	if q = strings.TrimSpace(q); q != "" {
		where += ` AND (name LIKE ? ESCAPE '\' OR id LIKE ? ESCAPE '\')`
		like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%"
		args = append(args, like, like)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT session,id,name,description,size,synced_at FROM wa_groups WHERE `+where+` ORDER BY name COLLATE NOCASE, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WAGroup{}
	for rows.Next() {
		var g WAGroup
		if err := rows.Scan(&g.Session, &g.ID, &g.Name, &g.Description, &g.Size, &g.SyncedAt); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// GetGroup: satu grup beserta anggotanya.
func (s *Store) GetGroup(ctx context.Context, session, id string) (*WAGroup, error) {
	var g WAGroup
	var pj string
	err := s.DB.QueryRowContext(ctx, `SELECT session,id,name,description,size,participants,synced_at FROM wa_groups WHERE session=? AND id=?`, session, id).
		Scan(&g.Session, &g.ID, &g.Name, &g.Description, &g.Size, &pj, &g.SyncedAt)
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
	rows, err := s.DB.QueryContext(ctx, `SELECT session,COALESCE(synced_at,''),attempted_at,error,count FROM wa_group_syncs `+tail, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []GroupSync{}
	for rows.Next() {
		var g GroupSync
		if err := rows.Scan(&g.Session, &g.SyncedAt, &g.AttemptedAt, &g.Error, &g.Count); err != nil {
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
