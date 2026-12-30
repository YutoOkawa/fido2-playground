package postgres

import (
	"context"
	"fmt"
	"io/fs"
	"slices"

	"fido2-playground/backend/auth-server/internal/domain"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Fixed PostgreSQL advisory lock key scoped to auth-server schema migrations.
const migrationAdvisoryLockID int64 = 0x6669646f32

type migrationFile struct {
	version string
	sql     string
}

// Migrate applies embedded *.sql migration files in lexical version order idempotently inside a locked transaction.
func Migrate(ctx context.Context, pool *pgxpool.Pool, fsys fs.FS) error {
	if fsys == nil {
		return fmt.Errorf("%w: migration filesystem is nil", domain.ErrInvalidInput)
	}

	names, err := fs.Glob(fsys, "*.sql")
	if err != nil {
		return fmt.Errorf("list migration files: %w", err)
	}
	if len(names) == 0 {
		return fmt.Errorf("%w: no sql migration files found", domain.ErrInvalidInput)
	}
	slices.Sort(names)

	files := make([]migrationFile, 0, len(names))
	for _, name := range names {
		content, readErr := fs.ReadFile(fsys, name)
		if readErr != nil {
			return fmt.Errorf("read migration %s: %w", name, readErr)
		}
		files = append(files, migrationFile{
			version: name,
			sql:     string(content),
		})
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin migration transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", migrationAdvisoryLockID); err != nil {
		return fmt.Errorf("acquire migration advisory lock: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version TEXT PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)
	`); err != nil {
		return fmt.Errorf("ensure schema_migrations table: %w", err)
	}

	for _, mf := range files {
		var applied bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version = $1)", mf.version).Scan(&applied); err != nil {
			return fmt.Errorf("check migration version %s: %w", mf.version, err)
		}
		if applied {
			continue
		}

		if _, err := tx.Exec(ctx, mf.sql); err != nil {
			return fmt.Errorf("apply migration %s: %w", mf.version, err)
		}

		if _, err := tx.Exec(ctx, "INSERT INTO schema_migrations (version) VALUES ($1)", mf.version); err != nil {
			return fmt.Errorf("record migration version %s: %w", mf.version, err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit migration transaction: %w", err)
	}

	return nil
}
