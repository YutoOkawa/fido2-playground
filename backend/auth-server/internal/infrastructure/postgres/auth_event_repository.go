package postgres

import (
	"context"
	"fmt"

	"fido2-playground/backend/auth-server/internal/domain"
	"github.com/jackc/pgx/v5/pgxpool"
)

type authEventRepository struct {
	pool *pgxpool.Pool
}

func NewAuthEventRepository(pool *pgxpool.Pool) domain.AuthEventRepository {
	return &authEventRepository{pool: pool}
}

func (r *authEventRepository) Record(ctx context.Context, ev *domain.AuthEvent) error {
	row := FromAuthEventDomain(*ev)
	_, err := r.pool.Exec(ctx, `
		INSERT INTO auth_events (id, event_type, user_id, credential_id, status, error_message, ceremony_detail, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	`, row.ID, row.EventType, row.UserID, row.CredentialID, row.Status, row.ErrorMessage, row.CeremonyDetail, row.CreatedAt)
	return MapError(err)
}

func (r *authEventRepository) ListRecent(ctx context.Context, limit int) ([]domain.AuthEvent, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("%w: limit must be positive", domain.ErrInvalidInput)
	}

	rows, err := r.pool.Query(ctx, `
		SELECT id, event_type, user_id, credential_id, status, error_message, ceremony_detail, created_at
		FROM auth_events
		ORDER BY created_at DESC, id DESC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, MapError(err)
	}
	defer rows.Close()

	events := make([]domain.AuthEvent, 0)
	for rows.Next() {
		ev, scanErr := scanAuthEvent(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		events = append(events, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, MapError(err)
	}
	return events, nil
}

func scanAuthEvent(scanner rowScanner) (domain.AuthEvent, error) {
	var row AuthEventRow
	if err := scanner.Scan(
		&row.ID,
		&row.EventType,
		&row.UserID,
		&row.CredentialID,
		&row.Status,
		&row.ErrorMessage,
		&row.CeremonyDetail,
		&row.CreatedAt,
	); err != nil {
		return domain.AuthEvent{}, MapError(err)
	}
	return ToAuthEventDomain(row)
}
