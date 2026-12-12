package store

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

// AuditEntry: satu aksi yang tercatat di audit log.
type AuditEntry struct {
	ID        string          `json:"id"`
	Actor     string          `json:"actor"`  // user UI, nama API key, 'system', atau 'public'
	Source    string          `json:"source"` // ui | api | system | public
	Action    string          `json:"action"` // mis. message.create, apikey.revoke, login.failed
	Target    string          `json:"target,omitempty"`
	Detail    json.RawMessage `json:"detail,omitempty"`
	IP        string          `json:"ip,omitempty"`
	CreatedAt string          `json:"created_at"`
}

// Audit mencatat satu aksi. detail (opsional) disimpan sebagai JSON. Kegagalan mencatat tidak
// menggagalkan aksinya, jadi error hanya dikembalikan untuk dicatat di log oleh pemanggil.
func (s *Store) Audit(ctx context.Context, actor, source, action, target string, detail any, ip string) error {
	d := ""
	if detail != nil {
		b, err := json.Marshal(detail)
		if err == nil && string(b) != "null" && string(b) != "{}" {
			d = string(b)
		}
	}
	_, err := s.DB.ExecContext(context.WithoutCancel(ctx), `INSERT INTO audit_log(id,actor,source,action,target,detail,ip,created_at) VALUES(?,?,?,?,?,?,?,?)`,
		NewID(), actor, source, action, target, d, ip, Now())
	return err
}

// AuditFilter: filter daftar audit. Action diakhiri "." mencocokkan prefiks (mis. "apikey.").
type AuditFilter struct {
	Action   string
	Actor    string
	Source   string
	Q        string // cari di target/detail
	From, To time.Time
	Limit    int
	Offset   int
}

func (s *Store) ListAudit(ctx context.Context, f AuditFilter) ([]AuditEntry, int, error) {
	var where []string
	var args []any
	if f.Action != "" {
		if strings.HasSuffix(f.Action, ".") {
			where, args = append(where, `action LIKE ? ESCAPE '\'`), append(args, likeEscape(f.Action)+"%")
		} else {
			where, args = append(where, "action=?"), append(args, f.Action)
		}
	}
	if f.Actor != "" {
		where, args = append(where, "actor=?"), append(args, f.Actor)
	}
	if f.Source != "" {
		where, args = append(where, "source=?"), append(args, f.Source)
	}
	if q := strings.TrimSpace(f.Q); q != "" {
		p := "%" + likeEscape(q) + "%"
		where, args = append(where, `(target LIKE ? ESCAPE '\' OR detail LIKE ? ESCAPE '\' OR actor LIKE ? ESCAPE '\')`), append(args, p, p, p)
	}
	if !f.From.IsZero() {
		where, args = append(where, "created_at>=?"), append(args, TS(f.From))
	}
	if !f.To.IsZero() {
		where, args = append(where, "created_at<?"), append(args, TS(f.To))
	}
	w := ""
	if len(where) > 0 {
		w = " WHERE " + strings.Join(where, " AND ")
	}
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_log`+w, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id,actor,source,action,target,detail,ip,created_at FROM audit_log`+w+
		` ORDER BY created_at DESC, rowid DESC LIMIT ? OFFSET ?`, append(args, f.Limit, f.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var e AuditEntry
		var d string
		if err := rows.Scan(&e.ID, &e.Actor, &e.Source, &e.Action, &e.Target, &d, &e.IP, &e.CreatedAt); err != nil {
			return nil, 0, err
		}
		if d != "" {
			e.Detail = json.RawMessage(d)
		}
		out = append(out, e)
	}
	return out, total, rows.Err()
}

// AuditActions: daftar aksi yang pernah tercatat (untuk pilihan filter di UI).
func (s *Store) AuditActions(ctx context.Context) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT DISTINCT action FROM audit_log ORDER BY action`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// PurgeAudit menghapus catatan audit yang lebih tua dari before.
func (s *Store) PurgeAudit(ctx context.Context, before time.Time) (int64, error) {
	r, err := s.DB.ExecContext(ctx, `DELETE FROM audit_log WHERE created_at<?`, TS(before))
	if err != nil {
		return 0, err
	}
	return r.RowsAffected()
}

func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
