package postgres

import (
	"context"
	"time"
	"uuid"

	"fido2-playground/backend/auth-server/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type credentialRepository struct {
	pool *pgxpool.Pool
}

func NewCredentialRepository(pool *pgxpool.Pool) domain.CredentialRepository {
	return &credentialRepository{pool: pool}
}

func (r *credentialRepository) Create(ctx context.Context, cred *domain.Credential) error {
	row := FromCredentialDomain(*cred)
	_, err := r.pool.Exec(ctx, `
		INSERT INTO webauthn_credentials (
			id, user_id, credential_id, public_key, attestation_type, aaguid,
			sign_count, clone_warning, transports, backup_eligible, backup_state,
			is_discoverable, nickname, created_at, last_used_at
		) VALUES (
			$1, $2, $3, $4, $5, $6,
			$7, $8, $9, $10, $11,
			$12, $13, $14, $15
		)
	`,
		row.ID, row.UserID, row.CredentialID, row.PublicKey, row.AttestationType, row.AAGUID,
		row.SignCount, row.CloneWarning, row.Transports, row.BackupEligible, row.BackupState,
		row.IsDiscoverable, row.Nickname, row.CreatedAt, row.LastUsedAt,
	)
	return MapError(err)
}

func (r *credentialRepository) FindByCredentialID(ctx context.Context, credentialID []byte) (*domain.Credential, error) {
	cred, err := scanCredential(r.pool.QueryRow(ctx, `
		SELECT
			id, user_id, credential_id, public_key, attestation_type, aaguid,
			sign_count, clone_warning, transports, backup_eligible, backup_state,
			is_discoverable, nickname, created_at, last_used_at
		FROM webauthn_credentials
		WHERE credential_id = $1
	`, credentialID))
	if err != nil {
		return nil, err
	}
	return &cred, nil
}

func (r *credentialRepository) ListByUserID(ctx context.Context, userID uuid.UUID) ([]domain.Credential, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT
			id, user_id, credential_id, public_key, attestation_type, aaguid,
			sign_count, clone_warning, transports, backup_eligible, backup_state,
			is_discoverable, nickname, created_at, last_used_at
		FROM webauthn_credentials
		WHERE user_id = $1
		ORDER BY created_at ASC, id ASC
	`, toPGUUID(userID))
	if err != nil {
		return nil, MapError(err)
	}
	return collectCredentials(rows)
}

func (r *credentialRepository) ListAll(ctx context.Context) ([]domain.Credential, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT
			id, user_id, credential_id, public_key, attestation_type, aaguid,
			sign_count, clone_warning, transports, backup_eligible, backup_state,
			is_discoverable, nickname, created_at, last_used_at
		FROM webauthn_credentials
		ORDER BY created_at ASC, id ASC
	`)
	if err != nil {
		return nil, MapError(err)
	}
	return collectCredentials(rows)
}

func (r *credentialRepository) UpdateUsage(ctx context.Context, credentialID []byte, signCount uint32, cloneWarning bool, backupState bool, usedAt time.Time) error {
	tag, err := r.pool.Exec(ctx, `
		UPDATE webauthn_credentials
		SET sign_count = $2, clone_warning = $3, backup_state = $4, last_used_at = $5
		WHERE credential_id = $1
	`, credentialID, int64(signCount), cloneWarning, backupState, usedAt)
	if err != nil {
		return MapError(err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *credentialRepository) UpdateNickname(ctx context.Context, id uuid.UUID, nickname string) error {
	tag, err := r.pool.Exec(ctx, `
		UPDATE webauthn_credentials
		SET nickname = $2
		WHERE id = $1
	`, toPGUUID(id), nickname)
	if err != nil {
		return MapError(err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *credentialRepository) Delete(ctx context.Context, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `
		DELETE FROM webauthn_credentials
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

func collectCredentials(rows pgx.Rows) ([]domain.Credential, error) {
	defer rows.Close()

	creds := make([]domain.Credential, 0)
	for rows.Next() {
		cred, err := scanCredential(rows)
		if err != nil {
			return nil, err
		}
		creds = append(creds, cred)
	}
	if err := rows.Err(); err != nil {
		return nil, MapError(err)
	}
	return creds, nil
}

func scanCredential(scanner rowScanner) (domain.Credential, error) {
	var row CredentialRow
	if err := scanner.Scan(
		&row.ID,
		&row.UserID,
		&row.CredentialID,
		&row.PublicKey,
		&row.AttestationType,
		&row.AAGUID,
		&row.SignCount,
		&row.CloneWarning,
		&row.Transports,
		&row.BackupEligible,
		&row.BackupState,
		&row.IsDiscoverable,
		&row.Nickname,
		&row.CreatedAt,
		&row.LastUsedAt,
	); err != nil {
		return domain.Credential{}, MapError(err)
	}
	return ToCredentialDomain(row)
}
