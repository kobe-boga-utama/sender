package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// Template: isi broadcast tersimpan yang bisa dipakai ulang lewat template_id.
type Template struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Subject     string `json:"subject"`
	Body        string `json:"body"`
	Format      string `json:"format"`
	WABody      string `json:"wa_body"`
	CreatedBy   string `json:"created_by,omitempty"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

var ErrTemplateNameTaken = errors.New("nama template sudah dipakai")

const tplCols = `id,name,description,subject,body,format,wa_body,COALESCE(created_by,''),created_at,updated_at`

func scanTpl(r scanner) (*Template, error) {
	var t Template
	err := r.Scan(&t.ID, &t.Name, &t.Description, &t.Subject, &t.Body, &t.Format, &t.WABody, &t.CreatedBy, &t.CreatedAt, &t.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &t, err
}

func uniqueErr(err error) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return ErrTemplateNameTaken
	}
	return err
}

func (s *Store) CreateTemplate(ctx context.Context, t *Template) error {
	t.ID, t.CreatedAt = NewID(), Now()
	t.UpdatedAt = t.CreatedAt
	_, err := s.DB.ExecContext(ctx, `INSERT INTO templates(id,name,description,subject,body,format,wa_body,created_by,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?)`,
		t.ID, t.Name, t.Description, t.Subject, t.Body, t.Format, t.WABody, nullIf(t.CreatedBy), t.CreatedAt, t.UpdatedAt)
	return uniqueErr(err)
}

// UpdateTemplate mengganti seluruh isi template (id / nama sebagai kunci).
func (s *Store) UpdateTemplate(ctx context.Context, idOrName string, t *Template) (*Template, error) {
	row := s.DB.QueryRowContext(ctx, `UPDATE templates SET name=?,description=?,subject=?,body=?,format=?,wa_body=?,updated_at=?
		WHERE id=? OR name=? RETURNING `+tplCols,
		t.Name, t.Description, t.Subject, t.Body, t.Format, t.WABody, Now(), idOrName, idOrName)
	out, err := scanTpl(row)
	return out, uniqueErr(err)
}

// GetTemplate mencari berdasarkan id atau nama.
func (s *Store) GetTemplate(ctx context.Context, idOrName string) (*Template, error) {
	return scanTpl(s.DB.QueryRowContext(ctx, `SELECT `+tplCols+` FROM templates WHERE id=? OR name=? LIMIT 1`, idOrName, idOrName))
}

func (s *Store) ListTemplates(ctx context.Context) ([]*Template, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+tplCols+` FROM templates ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Template{}
	for rows.Next() {
		t, err := scanTpl(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) DeleteTemplate(ctx context.Context, idOrName string) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM templates WHERE id=? OR name=?`, idOrName, idOrName)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
