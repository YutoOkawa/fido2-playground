package postgres

import (
	"context"
	"time"
	"uuid"

	"fido2-playground/backend/auth-server/internal/domain"
	"github.com/jackc/pgx/v5/pgxpool"
)

type sessionRepository struct {
	pool *pgxpool.Pool
}

func NewSessionRepository(pool *pgxpool.Pool) domain.SessionRepository {
	return &sessionRepository{pool: pool}
}

func (r *sessionRepository) Create(ctx context.Context, s *domain.Session) error {
	row := FromSessionDomain(*s)
	_, err := r.pool.Exec(ctx, `
		INSERT INTO sessions (id, user_id, credential_id, amr, expires_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, row.ID, row.UserID, row.CredentialID, row.AMR, row.ExpiresAt, row.CreatedAt)
	return MapError(err)
}

func (r *sessionRepository) FindValidByID(ctx context.Context, id uuid.UUID, now time.Time) (*domain.Session, error) {
	s, err := scanSession(r.pool.QueryRow(ctx, `
		SELECT id, user_id, credential_id, amr, expires_at, created_at
		FROM sessions
		WHERE id = $1 AND expires_at > $2
	`, toPGUUID(id), now))
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (r *sessionRepository) ListActive(ctx context.Context, now time.Time) ([]domain.Session, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, user_id, credential_id, amr, expires_at, created_at
		FROM sessions
		WHERE expires_at > $1
		ORDER BY created_at DESC, id DESC
	`, now)
	if err != nil {
		return nil, MapError(err)
	}
	defer rows.Close()

	sessions := make([]domain.Session, 0)
	for rows.Next() {
		s, scanErr := scanSession(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		sessions = append(sessions, s)
	}
	if err := rows.Err(); err != nil {
		return nil, MapError(err)
	}
	return sessions, nil
}

func (r *sessionRepository) Delete(ctx context.Context, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `
		DELETE FROM sessions
		WHERE id = $1
	`, toPGUUID(id))
	if err != nil {
		return MapError(err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func scanSession(scanner rowScanner) (domain.Session, error) {
	var row SessionRow
	if err := scanner.Scan(
		&row.ID,
		&row.UserID,
		&row.CredentialID,
		&row.AMR,
		&row.ExpiresAt,
		&row.CreatedAt,
	); err != nil {
		return domain.Session{}, MapError(err)
	}
	return ToSessionDomain(row)
}
