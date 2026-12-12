package store

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strings"
)

// Migrasi skema: file migrations/NNNN_nama.sql dijalankan berurutan, masing-masing
// dalam satu transaksi, dan versinya dicatat di schema_migrations.
// Untuk mengubah skema, tambahkan file baru (jangan mengubah file yang sudah rilis).

//go:embed migrations/*.sql
var migrationFS embed.FS

type migration struct {
	Version string // "0001_init"
	SQL     string
}

func loadMigrations() ([]migration, error) {
	names, err := fs.Glob(migrationFS, "migrations/*.sql")
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	out := make([]migration, 0, len(names))
	for _, n := range names {
		b, err := migrationFS.ReadFile(n)
		if err != nil {
			return nil, err
		}
		v := strings.TrimSuffix(strings.TrimPrefix(n, "migrations/"), ".sql")
		out = append(out, migration{Version: v, SQL: string(b)})
	}
	return out, nil
}

// Migrate menerapkan semua migrasi yang belum tercatat.
func Migrate(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version TEXT PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		return err
	}
	if err := baselineLegacy(ctx, db); err != nil {
		return err
	}
	ms, err := loadMigrations()
	if err != nil {
		return err
	}
	for _, m := range ms {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version=?`, m.Version).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, m.SQL); err != nil {
			tx.Rollback()
			return fmt.Errorf("migrasi %s: %w", m.Version, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(version, applied_at) VALUES(?,?)`, m.Version, Now()); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// baselineLegacy: database lama (sebelum ada schema_migrations) sudah punya
// tabel yang sama dengan 0001_init, jadi cukup ditandai sudah diterapkan.
func baselineLegacy(ctx context.Context, db *sql.DB) error {
	var applied, legacy int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations`).Scan(&applied); err != nil {
		return err
	}
	if applied > 0 {
		return nil
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='messages'`).Scan(&legacy); err != nil {
		return err
	}
	if legacy == 0 {
		return nil
	}
	_, err := db.ExecContext(ctx, `INSERT INTO schema_migrations(version, applied_at) VALUES('0001_init', ?)`, Now())
	return err
}

// Reset mengosongkan semua message, delivery (antrean) dan event-nya.
// API key dan daftar opt-out dipertahankan.
func (s *Store) Reset(ctx context.Context) (messages int64, err error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	for _, q := range []string{`DELETE FROM delivery_events`, `DELETE FROM callbacks`, `DELETE FROM deliveries`} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return 0, err
		}
	}
	r, err := tx.ExecContext(ctx, `DELETE FROM messages`)
	if err != nil {
		return 0, err
	}
	messages, _ = r.RowsAffected()
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	_, _ = s.DB.ExecContext(ctx, `VACUUM`)
	return messages, nil
}
