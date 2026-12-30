package postgres

import (
	"context"
	"errors"
	"time"
	"uuid"

	"fido2-playground/backend/auth-server/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type challengeRepository struct {
	pool *pgxpool.Pool
}

func NewChallengeRepository(pool *pgxpool.Pool) domain.ChallengeRepository {
	return &challengeRepository{pool: pool}
}

func (r *challengeRepository) Create(ctx context.Context, ch *domain.ChallengeSession) error {
	row := FromChallengeSessionDomain(*ch)
	_, err := r.pool.Exec(ctx, `
		INSERT INTO webauthn_challenges (id, ceremony_type, user_id, challenge, session_data, expires_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, row.ID, row.CeremonyType, row.UserID, row.Challenge, row.SessionData, row.ExpiresAt, row.CreatedAt)
	return MapError(err)
}

func (r *challengeRepository) ConsumeByID(ctx context.Context, id uuid.UUID, now time.Time) (*domain.ChallengeSession, error) {
	ch, err := scanChallenge(r.pool.QueryRow(ctx, `
		DELETE FROM webauthn_challenges
		WHERE id = $1 AND expires_at > $2
		RETURNING id, ceremony_type, user_id, challenge, session_data, expires_at, created_at
	`, toPGUUID(id), now))
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, domain.ErrChallengeNotFoundOrExpired
		}
		return nil, err
	}
	return &ch, nil
}

func (r *challengeRepository) ListActive(ctx context.Context, now time.Time) ([]domain.ChallengeSession, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, ceremony_type, user_id, challenge, session_data, expires_at, created_at
		FROM webauthn_challenges
		WHERE expires_at > $1
		ORDER BY created_at DESC, id DESC
	`, now)
	if err != nil {
		return nil, MapError(err)
	}
	defer rows.Close()

	challenges := make([]domain.ChallengeSession, 0)
	for rows.Next() {
		ch, scanErr := scanChallenge(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		challenges = append(challenges, ch)
	}
	if err := rows.Err(); err != nil {
		return nil, MapError(err)
	}
	return challenges, nil
}

func (r *challengeRepository) DeleteExpired(ctx context.Context, now time.Time) error {
	_, err := r.pool.Exec(ctx, `
		DELETE FROM webauthn_challenges
		WHERE expires_at <= $1
	`, now)
	return MapError(err)
}

func scanChallenge(scanner rowScanner) (domain.ChallengeSession, error) {
	var row ChallengeSessionRow
	if err := scanner.Scan(
		&row.ID,
		&row.CeremonyType,
		&row.UserID,
		&row.Challenge,
		&row.SessionData,
		&row.ExpiresAt,
		&row.CreatedAt,
	); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ChallengeSession{}, domain.ErrNotFound
		}
		return domain.ChallengeSession{}, MapError(err)
	}
	return ToChallengeSessionDomain(row)
}
