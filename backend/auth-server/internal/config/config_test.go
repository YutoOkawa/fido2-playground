package config_test

import (
	"errors"
	"reflect"
	"testing"

	"fido2-playground/backend/auth-server/internal/config"
)

func baseValidEnv() map[string]string {
	return map[string]string{
		"APP_PORT":                 "8080",
		"DATABASE_URL":             "postgres://test_user:test_pass@127.0.0.1:5432/test_fido2?sslmode=disable",
		"WEBAUTHN_RP_ID":           "localhost",
		"WEBAUTHN_RP_DISPLAY_NAME": "[TEST] FIDO2 Playground",
		"WEBAUTHN_RP_ORIGINS":      "http://localhost:5173",
		"COOKIE_SECURE":            "false",
	}
}

func mapLookup(env map[string]string) config.EnvLookup {
	return func(key string) (string, bool) {
		val, ok := env[key]
		return val, ok
	}
}

func TestLoad_ValidSingleOrigin_ReturnsConfig(t *testing.T) {
	env := baseValidEnv()

	cfg, err := config.Load(mapLookup(env))
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}

	expected := config.Config{
		AppPort:               8080,
		DatabaseURL:           "postgres://test_user:test_pass@127.0.0.1:5432/test_fido2?sslmode=disable",
		WebAuthnRPID:          "localhost",
		WebAuthnRPDisplayName: "[TEST] FIDO2 Playground",
		WebAuthnRPOrigins:     []string{"http://localhost:5173"},
		CookieSecure:          false,
	}
	if !reflect.DeepEqual(cfg, expected) {
		t.Fatalf("expected %+v, got %+v", expected, cfg)
	}
}

func TestLoad_CookieSecureTrueAndMultipleOrigins_ReturnsConfig(t *testing.T) {
	env := baseValidEnv()
	env["DATABASE_URL"] = "postgresql://test_user:test_pass@127.0.0.1:5432/test_fido2"
	env["COOKIE_SECURE"] = "true"
	env["WEBAUTHN_RP_ORIGINS"] = "https://mac-mini.example.ts.net, http://localhost:5173"

	cfg, err := config.Load(mapLookup(env))
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}

	if !cfg.CookieSecure {
		t.Fatalf("expected CookieSecure to be true, got false")
	}
	expectedOrigins := []string{"https://mac-mini.example.ts.net", "http://localhost:5173"}
	if !reflect.DeepEqual(cfg.WebAuthnRPOrigins, expectedOrigins) {
		t.Fatalf("expected origins %v, got %v", expectedOrigins, cfg.WebAuthnRPOrigins)
	}
}

func TestLoad_MissingOrBlankRequiredKeys_ReturnsErrInvalidConfig(t *testing.T) {
	requiredKeys := []string{
		"APP_PORT",
		"DATABASE_URL",
		"WEBAUTHN_RP_ID",
		"WEBAUTHN_RP_DISPLAY_NAME",
		"WEBAUTHN_RP_ORIGINS",
		"COOKIE_SECURE",
	}

	for _, key := range requiredKeys {
		t.Run("missing_"+key, func(t *testing.T) {
			env := baseValidEnv()
			delete(env, key)

			_, err := config.Load(mapLookup(env))
			if !errors.Is(err, config.ErrInvalidConfig) {
				t.Fatalf("expected ErrInvalidConfig when %s is missing, got %v", key, err)
			}
		})

		t.Run("blank_"+key, func(t *testing.T) {
			env := baseValidEnv()
			env[key] = "   "

			_, err := config.Load(mapLookup(env))
			if !errors.Is(err, config.ErrInvalidConfig) {
				t.Fatalf("expected ErrInvalidConfig when %s is blank, got %v", key, err)
			}
		})
	}
}

func TestLoad_InvalidAppPort_ReturnsErrInvalidConfig(t *testing.T) {
	invalidPorts := []string{"not-a-number", "0", "-1", "65536"}

	for _, rawPort := range invalidPorts {
		t.Run("port_"+rawPort, func(t *testing.T) {
			env := baseValidEnv()
			env["APP_PORT"] = rawPort

			_, err := config.Load(mapLookup(env))
			if !errors.Is(err, config.ErrInvalidConfig) {
				t.Fatalf("expected ErrInvalidConfig for APP_PORT=%q, got %v", rawPort, err)
			}
		})
	}
}

func TestLoad_InvalidDatabaseURLScheme_ReturnsErrInvalidConfig(t *testing.T) {
	env := baseValidEnv()
	env["DATABASE_URL"] = "mysql://test_user:test_pass@127.0.0.1:3306/test_db"

	_, err := config.Load(mapLookup(env))
	if !errors.Is(err, config.ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for invalid DATABASE_URL scheme, got %v", err)
	}
}

func TestLoad_InvalidWebAuthnRPID_ReturnsErrInvalidConfig(t *testing.T) {
	invalidRPIDs := []struct {
		name string
		val  string
	}{
		{name: "with_scheme", val: "https://mac-mini.example.ts.net"},
		{name: "with_port", val: "localhost:8080"},
	}

	for _, tc := range invalidRPIDs {
		t.Run(tc.name, func(t *testing.T) {
			env := baseValidEnv()
			env["WEBAUTHN_RP_ID"] = tc.val

			_, err := config.Load(mapLookup(env))
			if !errors.Is(err, config.ErrInvalidConfig) {
				t.Fatalf("expected ErrInvalidConfig for WEBAUTHN_RP_ID=%q, got %v", tc.val, err)
			}
		})
	}
}

func TestLoad_InvalidWebAuthnRPOrigins_ReturnsErrInvalidConfig(t *testing.T) {
	invalidOrigins := []struct {
		name string
		val  string
	}{
		{name: "trailing_empty_element", val: "http://localhost:5173,"},
		{name: "non_http_scheme", val: "ftp://localhost:5173"},
	}

	for _, tc := range invalidOrigins {
		t.Run(tc.name, func(t *testing.T) {
			env := baseValidEnv()
			env["WEBAUTHN_RP_ORIGINS"] = tc.val

			_, err := config.Load(mapLookup(env))
			if !errors.Is(err, config.ErrInvalidConfig) {
				t.Fatalf("expected ErrInvalidConfig for WEBAUTHN_RP_ORIGINS=%q, got %v", tc.val, err)
			}
		})
	}
}

func TestLoad_InvalidCookieSecure_ReturnsErrInvalidConfig(t *testing.T) {
	invalidValues := []string{"1", "yes"}

	for _, val := range invalidValues {
		t.Run("cookie_secure_"+val, func(t *testing.T) {
			env := baseValidEnv()
			env["COOKIE_SECURE"] = val

			_, err := config.Load(mapLookup(env))
			if !errors.Is(err, config.ErrInvalidConfig) {
				t.Fatalf("expected ErrInvalidConfig for COOKIE_SECURE=%q, got %v", val, err)
			}
		})
	}
}
