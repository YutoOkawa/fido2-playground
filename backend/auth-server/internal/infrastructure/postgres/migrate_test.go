package postgres_test

import (
	"context"
	"errors"
	"testing"
	"testing/fstest"

	"fido2-playground/backend/auth-server/internal/domain"
	"fido2-playground/backend/auth-server/internal/infrastructure/postgres"
)

func TestMigrate_WhenNoSQLFiles_FailsFastWithErrInvalidInput(t *testing.T) {
	err := postgres.Migrate(context.Background(), nil, fstest.MapFS{})
	if !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput, got %v", err)
	}
}
