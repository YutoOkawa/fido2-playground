package postgres

import (
	"context"
	"uuid"

	"fido2-playground/backend/auth-server/internal/domain"
	"github.com/jackc/pgx/v5/pgxpool"
)

type rowScanner interface {
	Scan(dest ...any) error
}

type userRepository struct {
	pool *pgxpool.Pool
}

func NewUserRepository(pool *pgxpool.Pool) domain.UserRepository {
	return &userRepository{pool: pool}
}

func (r *userRepository) Create(ctx context.Context, user *domain.User) error {
	row := FromUserDomain(*user)
	_, err := r.pool.Exec(ctx, `
		INSERT INTO users (id, user_handle, username, display_name, role, created_at)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, row.ID, row.UserHandle, row.Username, row.DisplayName, row.Role, row.CreatedAt)
	return MapError(err)
}

func (r *userRepository) FindByID(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	u, err := scanUser(r.pool.QueryRow(ctx, `
		SELECT id, user_handle, username, display_name, role, created_at
		FROM users
		WHERE id = $1
	`, toPGUUID(id)))
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (r *userRepository) FindByUsername(ctx context.Context, username string) (*domain.User, error) {
	u, err := scanUser(r.pool.QueryRow(ctx, `
		SELECT id, user_handle, username, display_name, role, created_at
		FROM users
		WHERE username = $1
	`, username))
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (r *userRepository) FindByUserHandle(ctx context.Context, userHandle []byte) (*domain.User, error) {
	u, err := scanUser(r.pool.QueryRow(ctx, `
		SELECT id, user_handle, username, display_name, role, created_at
		FROM users
		WHERE user_handle = $1
	`, userHandle))
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (r *userRepository) ListAll(ctx context.Context) ([]domain.User, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, user_handle, username, display_name, role, created_at
		FROM users
		ORDER BY created_at ASC, id ASC
	`)
	if err != nil {
		return nil, MapError(err)
	}
	defer rows.Close()

	users := make([]domain.User, 0)
	for rows.Next() {
		u, scanErr := scanUser(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return nil, MapError(err)
	}
	return users, nil
}

func scanUser(scanner rowScanner) (domain.User, error) {
	var row UserRow
	if err := scanner.Scan(
		&row.ID,
		&row.UserHandle,
		&row.Username,
		&row.DisplayName,
		&row.Role,
		&row.CreatedAt,
	); err != nil {
		return domain.User{}, MapError(err)
	}
	return ToUserDomain(row)
}
