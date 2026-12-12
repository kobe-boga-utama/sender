package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"strings"
)

// Contact: penerima tersimpan di buku kontak, dikelompokkan dengan tag.
type Contact struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Phone     string            `json:"phone"`
	Email     string            `json:"email"`
	Vars      map[string]string `json:"vars"`
	Tags      []string          `json:"tags"`
	OptOut    map[string]string `json:"opt_out,omitempty"` // kanal → alasan, bila alamatnya opt-out
	CreatedBy string            `json:"created_by,omitempty"`
	CreatedAt string            `json:"created_at"`
	UpdatedAt string            `json:"updated_at"`
}

type TagCount struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

// ErrContactDuplicate: nomor/email sudah dipakai kontak lain.
var ErrContactDuplicate = errors.New("nomor atau email sudah dipakai kontak lain")

var tagRe = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} _.:/-]{0,39}$`)

// NormalizeTag: huruf kecil, spasi dirapikan; ok=false bila kosong/tidak valid (maks 40 karakter).
func NormalizeTag(t string) (string, bool) {
	t = strings.ToLower(strings.Join(strings.Fields(t), " "))
	return t, tagRe.MatchString(t)
}

// NormalizeTags merapikan, membuang duplikat, dan mengurutkan; tag tidak valid dikembalikan terpisah.
func NormalizeTags(in []string) (tags, bad []string) {
	seen := map[string]bool{}
	for _, t := range in {
		if strings.TrimSpace(t) == "" {
			continue
		}
		n, ok := NormalizeTag(t)
		if !ok {
			bad = append(bad, t)
			continue
		}
		if !seen[n] {
			seen[n] = true
			tags = append(tags, n)
		}
	}
	sort.Strings(tags)
	return tags, bad
}

func dupErr(err error) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return ErrContactDuplicate
	}
	return err
}

func varsJSON(v map[string]string) string {
	if len(v) == 0 {
		return "{}"
	}
	b, _ := json.Marshal(v)
	return string(b)
}

const contactCols = `c.id,c.name,c.phone,c.email,c.vars,COALESCE(c.created_by,''),c.created_at,c.updated_at,
	COALESCE((SELECT group_concat(tag, char(31)) FROM (SELECT tag FROM contact_tags WHERE contact_id=c.id ORDER BY tag)),'')`

func scanContact(r scanner) (*Contact, error) {
	var c Contact
	var vars, tags string
	if err := r.Scan(&c.ID, &c.Name, &c.Phone, &c.Email, &vars, &c.CreatedBy, &c.CreatedAt, &c.UpdatedAt, &tags); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	c.Vars = map[string]string{}
	_ = json.Unmarshal([]byte(vars), &c.Vars)
	c.Tags = []string{}
	if tags != "" {
		c.Tags = strings.Split(tags, "\x1f")
	}
	return &c, nil
}

func setTags(ctx context.Context, ex execer, id string, tags []string, replace bool) error {
	if replace {
		if _, err := ex.ExecContext(ctx, `DELETE FROM contact_tags WHERE contact_id=?`, id); err != nil {
			return err
		}
	}
	for _, t := range tags {
		if _, err := ex.ExecContext(ctx, `INSERT OR IGNORE INTO contact_tags(contact_id,tag) VALUES(?,?)`, id, t); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) CreateContact(ctx context.Context, c *Contact) error {
	c.ID, c.CreatedAt = NewID(), Now()
	c.UpdatedAt = c.CreatedAt
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO contacts(id,name,phone,email,vars,created_by,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)`,
		c.ID, c.Name, c.Phone, c.Email, varsJSON(c.Vars), nullIf(c.CreatedBy), c.CreatedAt, c.UpdatedAt); err != nil {
		return dupErr(err)
	}
	if err := setTags(ctx, tx, c.ID, c.Tags, false); err != nil {
		return err
	}
	return tx.Commit()
}

// UpdateContact mengganti seluruh isi kontak (termasuk tag).
func (s *Store) UpdateContact(ctx context.Context, id string, c *Contact) (*Contact, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	r, err := tx.ExecContext(ctx, `UPDATE contacts SET name=?,phone=?,email=?,vars=?,updated_at=? WHERE id=?`,
		c.Name, c.Phone, c.Email, varsJSON(c.Vars), Now(), id)
	if err != nil {
		return nil, dupErr(err)
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	if err := setTags(ctx, tx, id, c.Tags, true); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetContact(ctx, id)
}

func (s *Store) GetContact(ctx context.Context, id string) (*Contact, error) {
	return scanContact(s.DB.QueryRowContext(ctx, `SELECT `+contactCols+` FROM contacts c WHERE c.id=?`, id))
}

// DeleteContacts menghapus kontak (tag ikut terhapus). Delivery lama tetap menyimpan contact_id-nya.
func (s *Store) DeleteContacts(ctx context.Context, ids []string) (int64, error) {
	var total int64
	for len(ids) > 0 {
		n := min(len(ids), 500)
		args := make([]any, n)
		for i, id := range ids[:n] {
			args[i] = id
		}
		r, err := s.DB.ExecContext(ctx, `DELETE FROM contacts WHERE id IN (?`+strings.Repeat(",?", n-1)+`)`, args...)
		if err != nil {
			return total, err
		}
		k, _ := r.RowsAffected()
		total += k
		ids = ids[n:]
	}
	return total, nil
}

// ContactFilter: Tags dicocokkan dengan mode Match: "any" (punya salah satu, bawaan) atau "all" (punya semua).
type ContactFilter struct {
	Q        string
	Tags     []string
	Match    string
	IDs      []string
	Untagged bool
	Limit    int
	Offset   int
}

func (f ContactFilter) where() (string, []any) {
	var where []string
	var args []any
	if q := strings.TrimSpace(f.Q); q != "" {
		p := "%" + likeEscape(strings.ToLower(q)) + "%"
		where = append(where, `(lower(c.name) LIKE ? ESCAPE '\' OR c.phone LIKE ? ESCAPE '\' OR c.email LIKE ? ESCAPE '\')`)
		args = append(args, p, p, p)
	}
	if len(f.Tags) > 0 {
		in := "(?" + strings.Repeat(",?", len(f.Tags)-1) + ")"
		if f.Match == "all" {
			where = append(where, `(SELECT COUNT(*) FROM contact_tags t WHERE t.contact_id=c.id AND t.tag IN `+in+`)=?`)
		} else {
			where = append(where, `EXISTS (SELECT 1 FROM contact_tags t WHERE t.contact_id=c.id AND t.tag IN `+in+`)`)
		}
		for _, t := range f.Tags {
			args = append(args, t)
		}
		if f.Match == "all" {
			args = append(args, len(f.Tags))
		}
	}
	if f.Untagged {
		where = append(where, `NOT EXISTS (SELECT 1 FROM contact_tags t WHERE t.contact_id=c.id)`)
	}
	if len(f.IDs) > 0 {
		where = append(where, `c.id IN (?`+strings.Repeat(",?", len(f.IDs)-1)+`)`)
		for _, id := range f.IDs {
			args = append(args, id)
		}
	}
	if len(where) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(where, " AND "), args
}

// ListContacts: Limit <= 0 = tanpa batas (dipakai ekspor & broadcast).
func (s *Store) ListContacts(ctx context.Context, f ContactFilter) ([]*Contact, int, error) {
	w, args := f.where()
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM contacts c`+w, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	lim := ""
	if f.Limit > 0 {
		lim = " LIMIT ? OFFSET ?"
		args = append(args, f.Limit, f.Offset)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+contactCols+` FROM contacts c`+w+` ORDER BY c.name COLLATE NOCASE, c.rowid`+lim, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []*Contact{}
	for rows.Next() {
		c, err := scanContact(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, c)
	}
	return out, total, rows.Err()
}

// ContactTags: semua tag beserta jumlah kontaknya.
func (s *Store) ContactTags(ctx context.Context) ([]TagCount, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT tag, COUNT(*) FROM contact_tags GROUP BY tag ORDER BY tag`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TagCount{}
	for rows.Next() {
		var t TagCount
		if err := rows.Scan(&t.Tag, &t.Count); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// TagContacts menambah/menghapus tag pada banyak kontak sekaligus. Mengembalikan jumlah kontak yang ada.
func (s *Store) TagContacts(ctx context.Context, ids, add, remove []string) (int, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	n := 0
	now := Now()
	for _, id := range ids {
		r, err := tx.ExecContext(ctx, `UPDATE contacts SET updated_at=? WHERE id=?`, now, id)
		if err != nil {
			return 0, err
		}
		if k, _ := r.RowsAffected(); k == 0 {
			continue
		}
		n++
		if err := setTags(ctx, tx, id, add, false); err != nil {
			return 0, err
		}
		for _, t := range remove {
			if _, err := tx.ExecContext(ctx, `DELETE FROM contact_tags WHERE contact_id=? AND tag=?`, id, t); err != nil {
				return 0, err
			}
		}
	}
	return n, tx.Commit()
}

// ImportRow: satu baris impor yang sudah dinormalisasi.
type ImportRow struct {
	Line  int
	Name  string
	Phone string
	Email string
	Vars  map[string]string
	Tags  []string
}

type ImportError struct {
	Line  int    `json:"line"`
	Error string `json:"error"`
}

type ImportResult struct {
	Created int           `json:"created"`
	Updated int           `json:"updated"`
	Errors  []ImportError `json:"errors"`
}

// ImportContacts menyimpan baris impor dalam satu transaksi. Kontak yang sudah ada dicocokkan lewat
// nomor lalu email, kemudian diperbarui: nama/nomor/email yang diisi menimpa, variabel digabung, tag ditambah.
func (s *Store) ImportContacts(ctx context.Context, rows []ImportRow, by string) (*ImportResult, error) {
	res := &ImportResult{Errors: []ImportError{}}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	find := func(col, v string) (string, string, error) {
		if v == "" {
			return "", "", nil
		}
		var id, vars string
		err := tx.QueryRowContext(ctx, `SELECT id, vars FROM contacts WHERE `+col+`=?`, v).Scan(&id, &vars)
		if errors.Is(err, sql.ErrNoRows) {
			return "", "", nil
		}
		return id, vars, err
	}
	now := Now()
	for _, r := range rows {
		pid, pvars, err := find("phone", r.Phone)
		if err != nil {
			return nil, err
		}
		eid, evars, err := find("email", r.Email)
		if err != nil {
			return nil, err
		}
		if pid != "" && eid != "" && pid != eid {
			res.Errors = append(res.Errors, ImportError{r.Line, "nomor dan email milik dua kontak berbeda"})
			continue
		}
		id, old := pid, pvars
		if id == "" {
			id, old = eid, evars
		}
		if id == "" {
			id = NewID()
			if _, err := tx.ExecContext(ctx, `INSERT INTO contacts(id,name,phone,email,vars,created_by,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)`,
				id, r.Name, r.Phone, r.Email, varsJSON(r.Vars), nullIf(by), now, now); err != nil {
				return nil, dupErr(err)
			}
			res.Created++
		} else {
			merged := map[string]string{}
			_ = json.Unmarshal([]byte(old), &merged)
			for k, v := range r.Vars {
				merged[k] = v
			}
			if _, err := tx.ExecContext(ctx, `UPDATE contacts SET name=CASE WHEN ?<>'' THEN ? ELSE name END,
				phone=CASE WHEN ?<>'' THEN ? ELSE phone END, email=CASE WHEN ?<>'' THEN ? ELSE email END, vars=?, updated_at=? WHERE id=?`,
				r.Name, r.Name, r.Phone, r.Phone, r.Email, r.Email, varsJSON(merged), now, id); err != nil {
				return nil, dupErr(err)
			}
			res.Updated++
		}
		if err := setTags(ctx, tx, id, r.Tags, false); err != nil {
			return nil, err
		}
	}
	return res, tx.Commit()
}
