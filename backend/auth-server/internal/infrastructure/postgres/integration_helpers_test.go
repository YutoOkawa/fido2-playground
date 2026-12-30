//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"fido2-playground/backend/auth-server/internal/domain"
	"fido2-playground/backend/auth-server/internal/infrastructure/postgres"
	"fido2-playground/backend/auth-server/internal/usecase"
	"fido2-playground/backend/auth-server/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
)

func requireTestDatabaseURL(t *testing.T) string {
	t.Helper()
	dbURL, ok := os.LookupEnv("TEST_DATABASE_URL")
	if !ok || strings.TrimSpace(dbURL) == "" {
		t.Fatal("TEST_DATABASE_URL must be set for integration tests")
	}
	return dbURL
}

func setupIntegrationDB(t *testing.T) (*pgxpool.Pool, context.Context) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)

	pool, err := postgres.OpenPool(ctx, requireTestDatabaseURL(t))
	if err != nil {
		t.Fatalf("open pool failed: %v", err)
	}
	t.Cleanup(pool.Close)

	if err := postgres.Migrate(ctx, pool, migrations.Files); err != nil {
		t.Fatalf("migrate failed: %v", err)
	}

	if _, err := pool.Exec(ctx, `
		TRUNCATE TABLE auth_events, sessions, webauthn_challenges, webauthn_credentials, users CASCADE
	`); err != nil {
		t.Fatalf("truncate tables failed: %v", err)
	}

	return pool, ctx
}

func TestOpenPool_Integration(t *testing.T) {
	dbURL := requireTestDatabaseURL(t)

	t.Run("valid TEST_DATABASE_URL succeeds and pings", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		pool, err := postgres.OpenPool(ctx, dbURL)
		if err != nil {
			t.Fatalf("expected nil error, got %v", err)
		}
		defer pool.Close()

		if err := pool.Ping(ctx); err != nil {
			t.Fatalf("expected ping nil error, got %v", err)
		}
	})

	t.Run("invalid URL fails fast", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()

		pool, err := postgres.OpenPool(ctx, "://invalid-url")
		if err == nil {
			pool.Close()
			t.Fatal("expected error for invalid URL")
		}
	})

	t.Run("unreachable port fails fast", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()

		pool, err := postgres.OpenPool(ctx, "postgres://fido2:fido2@127.0.0.1:1/fido2_test?sslmode=disable")
		if err == nil {
			pool.Close()
			t.Fatal("expected error for unreachable port")
		}
	})
}

func TestMigrate_Integration(t *testing.T) {
	dbURL := requireTestDatabaseURL(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	pool, err := postgres.OpenPool(ctx, dbURL)
	if err != nil {
		t.Fatalf("open pool failed: %v", err)
	}
	defer pool.Close()

	t.Run("initial apply creates all tables and second apply is idempotent", func(t *testing.T) {
		if _, err := pool.Exec(ctx, `
			DROP TABLE IF EXISTS auth_events, sessions, webauthn_challenges, webauthn_credentials, users, schema_migrations CASCADE
		`); err != nil {
			t.Fatalf("reset schema failed: %v", err)
		}

		if err := postgres.Migrate(ctx, pool, migrations.Files); err != nil {
			t.Fatalf("first migrate failed: %v", err)
		}

		expectedTables := []string{
			"schema_migrations",
			"users",
			"webauthn_credentials",
			"webauthn_challenges",
			"sessions",
			"auth_events",
		}
		for _, tbl := range expectedTables {
			var regclass *string
			if err := pool.QueryRow(ctx, "SELECT to_regclass($1)", tbl).Scan(&regclass); err != nil {
				t.Fatalf("check table %s failed: %v", tbl, err)
			}
			if regclass == nil {
				t.Fatalf("expected table %s to exist after first migrate", tbl)
			}
		}

		if err := postgres.Migrate(ctx, pool, migrations.Files); err != nil {
			t.Fatalf("second idempotent migrate failed: %v", err)
		}
	})

	t.Run("syntax error rolls back and does not record version", func(t *testing.T) {
		invalidFS := fstest.MapFS{
			"9999_invalid_test.sql": &fstest.MapFile{
				Data: []byte("CREATE TABL broken_syntax (id INT);"),
			},
		}

		if err := postgres.Migrate(ctx, pool, invalidFS); err == nil {
			t.Fatal("expected migration error for invalid SQL")
		}

		var exists bool
		if err := pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version = $1)", "9999_invalid_test.sql").Scan(&exists); err != nil {
			t.Fatalf("check schema_migrations failed: %v", err)
		}
		if exists {
			t.Fatal("expected failed migration version not to be recorded")
		}
	})
}

func TestHealthUseCase_WithPostgresPool_Integration(t *testing.T) {
	dbURL := requireTestDatabaseURL(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pool, err := postgres.OpenPool(ctx, dbURL)
	if err != nil {
		t.Fatalf("open pool failed: %v", err)
	}

	uc := usecase.NewHealthUseCase(pool)

	status, err := uc.Check(ctx)
	if err != nil {
		pool.Close()
		t.Fatalf("expected nil error from active pool, got %v", err)
	}
	expected := domain.HealthStatus{Status: "ok", Service: "auth-server"}
	if status != expected {
		pool.Close()
		t.Fatalf("expected %+v, got %+v", expected, status)
	}

	pool.Close()
	if _, err := uc.Check(ctx); err == nil || errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected non-nil connection error after pool.Close(), got %v", err)
	}
}
