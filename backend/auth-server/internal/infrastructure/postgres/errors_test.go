package postgres_test

import (
	"errors"
	"fmt"
	"testing"

	"fido2-playground/backend/auth-server/internal/domain"
	"fido2-playground/backend/auth-server/internal/infrastructure/postgres"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestMapError_WhenNil_ReturnsNil(t *testing.T) {
	if err := postgres.MapError(nil); err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
}

func TestMapError_WhenPgxErrNoRows_ReturnsErrNotFound(t *testing.T) {
	tests := []struct {
		name string
		err  error
	}{
		{name: "direct", err: pgx.ErrNoRows},
		{name: "wrapped", err: fmt.Errorf("[TEST] query user: %w", pgx.ErrNoRows)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			mapped := postgres.MapError(tc.err)
			if !errors.Is(mapped, domain.ErrNotFound) {
				t.Fatalf("expected ErrNotFound, got %v", mapped)
			}
		})
	}
}

func TestMapError_WhenUniqueViolation_ReturnsErrAlreadyExists(t *testing.T) {
	pgErr := &pgconn.PgError{Code: "23505", Message: "[TEST] duplicate key"}
	tests := []struct {
		name string
		err  error
	}{
		{name: "direct", err: pgErr},
		{name: "wrapped", err: fmt.Errorf("[TEST] insert user: %w", pgErr)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			mapped := postgres.MapError(tc.err)
			if !errors.Is(mapped, domain.ErrAlreadyExists) {
				t.Fatalf("expected ErrAlreadyExists, got %v", mapped)
			}
		})
	}
}

func TestMapError_WhenOtherError_PreservesOriginalError(t *testing.T) {
	connErr := errors.New("[TEST] connection refused")
	fkErr := &pgconn.PgError{Code: "23503", Message: "[TEST] foreign key violation"}

	tests := []struct {
		name string
		err  error
	}{
		{name: "generic connection error", err: connErr},
		{name: "foreign key violation 23503", err: fkErr},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			mapped := postgres.MapError(tc.err)
			if !errors.Is(mapped, tc.err) {
				t.Fatalf("expected original error %v, got %v", tc.err, mapped)
			}
			if errors.Is(mapped, domain.ErrNotFound) || errors.Is(mapped, domain.ErrAlreadyExists) || errors.Is(mapped, domain.ErrInvalidInput) {
				t.Fatalf("did not expect domain sentinel mapping, got %v", mapped)
			}
		})
	}
}
