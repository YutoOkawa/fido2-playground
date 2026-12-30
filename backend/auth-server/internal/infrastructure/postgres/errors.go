package postgres

import (
	"errors"
	"fmt"

	"fido2-playground/backend/auth-server/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const pgCodeUniqueViolation = "23505"

// MapError maps pgx/PostgreSQL sentinel errors to domain sentinel errors without I/O.
func MapError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == pgCodeUniqueViolation {
		return fmt.Errorf("%w: %w", domain.ErrAlreadyExists, err)
	}
	return err
}
