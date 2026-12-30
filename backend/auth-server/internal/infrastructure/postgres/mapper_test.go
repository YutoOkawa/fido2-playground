package postgres_test

import (
	"errors"
	"math"
	"reflect"
	"testing"
	"time"
	"uuid"

	"fido2-playground/backend/auth-server/internal/domain"
	"fido2-playground/backend/auth-server/internal/infrastructure/postgres"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestUserMapper_RoundTrip(t *testing.T) {
	now := time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)
	expected := domain.User{
		ID:          uuid.MustParse("11111111-1111-4111-8111-111111111111"),
		UserHandle:  []byte("[TEST]-user-handle-001"),
		Username:    "[TEST]-user-001",
		DisplayName: "[TEST] User One",
		Role:        domain.RoleUser,
		CreatedAt:   now,
	}

	row := postgres.FromUserDomain(expected)
	actual, err := postgres.ToUserDomain(row)
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if !reflect.DeepEqual(actual, expected) {
		t.Fatalf("expected %+v, got %+v", expected, actual)
	}
}

func TestToUserDomain_WhenIDInvalid_ReturnsErrInvalidInput(t *testing.T) {
	row := postgres.UserRow{
		ID:          pgtype.UUID{Valid: false},
		Username:    "[TEST]-user",
		DisplayName: "[TEST] User",
		Role:        domain.RoleUser,
		CreatedAt:   time.Now().UTC(),
	}

	_, err := postgres.ToUserDomain(row)
	if !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput, got %v", err)
	}
}

func TestCredentialMapper_RoundTrip_ValidCases(t *testing.T) {
	createdAt := time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)
	lastUsedAt := createdAt.Add(5 * time.Minute)

	tests := []struct {
		name       string
		signCount  uint32
		transports []string
		lastUsedAt *time.Time
		wantTrans  []string
	}{
		{
			name:       "with last_used_at, transports, max uint32 sign_count",
			signCount:  math.MaxUint32,
			transports: []string{"usb", "hybrid"},
			lastUsedAt: &lastUsedAt,
			wantTrans:  []string{"usb", "hybrid"},
		},
		{
			name:       "with zero sign_count",
			signCount:  0,
			transports: []string{"internal"},
			lastUsedAt: &lastUsedAt,
			wantTrans:  []string{"internal"},
		},
		{
			name:       "nil last_used_at and nil transports normalized to empty slice",
			signCount:  1,
			transports: nil,
			lastUsedAt: nil,
			wantTrans:  []string{},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in := domain.Credential{
				ID:              uuid.MustParse("22222222-2222-4222-8222-222222222222"),
				UserID:          uuid.MustParse("11111111-1111-4111-8111-111111111111"),
				CredentialID:    []byte("[TEST]-cred-id"),
				PublicKey:       []byte("[TEST]-pub-key"),
				AttestationType: "none",
				AAGUID:          uuid.MustParse("33333333-3333-4333-8333-333333333333"),
				SignCount:       tc.signCount,
				CloneWarning:    true,
				Transports:      tc.transports,
				BackupEligible:  true,
				BackupState:     false,
				IsDiscoverable:  true,
				Nickname:        "[TEST] Security Key",
				CreatedAt:       createdAt,
				LastUsedAt:      tc.lastUsedAt,
			}

			row := postgres.FromCredentialDomain(in)
			actual, err := postgres.ToCredentialDomain(row)
			if err != nil {
				t.Fatalf("expected nil error, got %v", err)
			}

			expected := in
			expected.Transports = tc.wantTrans
			if !reflect.DeepEqual(actual, expected) {
				t.Fatalf("expected %+v, got %+v", expected, actual)
			}
			if actual.Transports == nil {
				t.Fatalf("expected non-nil empty Transports slice")
			}
		})
	}
}

func TestToCredentialDomain_WhenSignCountOutOfRange_ReturnsErrInvalidInput(t *testing.T) {
	baseRow := func(signCount int64) postgres.CredentialRow {
		return postgres.CredentialRow{
			ID:        pgtype.UUID{Bytes: [16]byte(uuid.MustParse("22222222-2222-4222-8222-222222222222")), Valid: true},
			UserID:    pgtype.UUID{Bytes: [16]byte(uuid.MustParse("11111111-1111-4111-8111-111111111111")), Valid: true},
			AAGUID:    pgtype.UUID{Bytes: [16]byte(uuid.MustParse("33333333-3333-4333-8333-333333333333")), Valid: true},
			SignCount: signCount,
		}
	}

	tests := []struct {
		name      string
		signCount int64
	}{
		{name: "negative", signCount: -1},
		{name: "exceeds max uint32", signCount: int64(math.MaxUint32) + 1},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := postgres.ToCredentialDomain(baseRow(tc.signCount))
			if !errors.Is(err, domain.ErrInvalidInput) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
		})
	}
}

func TestToCredentialDomain_WhenRequiredUUIDInvalid_ReturnsErrInvalidInput(t *testing.T) {
	validID := pgtype.UUID{Bytes: [16]byte(uuid.MustParse("22222222-2222-4222-8222-222222222222")), Valid: true}

	tests := []struct {
		name string
		row  postgres.CredentialRow
	}{
		{
			name: "invalid id",
			row:  postgres.CredentialRow{ID: pgtype.UUID{Valid: false}, UserID: validID, AAGUID: validID},
		},
		{
			name: "invalid user_id",
			row:  postgres.CredentialRow{ID: validID, UserID: pgtype.UUID{Valid: false}, AAGUID: validID},
		},
		{
			name: "invalid aaguid",
			row:  postgres.CredentialRow{ID: validID, UserID: validID, AAGUID: pgtype.UUID{Valid: false}},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := postgres.ToCredentialDomain(tc.row)
			if !errors.Is(err, domain.ErrInvalidInput) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
		})
	}
}

func TestChallengeSessionMapper_RoundTrip(t *testing.T) {
	now := time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)
	userID := uuid.MustParse("11111111-1111-4111-8111-111111111111")

	tests := []struct {
		name   string
		userID *uuid.UUID
	}{
		{name: "with user_id", userID: &userID},
		{name: "with nil user_id", userID: nil},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			expected := domain.ChallengeSession{
				ID:           uuid.MustParse("44444444-4444-4444-8444-444444444444"),
				CeremonyType: domain.CeremonyTypeAuthenticationDiscoverable,
				UserID:       tc.userID,
				Challenge:    "[TEST]-challenge-b64",
				SessionData:  []byte(`{"challenge":"[TEST]"}`),
				ExpiresAt:    now.Add(5 * time.Minute),
				CreatedAt:    now,
			}

			row := postgres.FromChallengeSessionDomain(expected)
			actual, err := postgres.ToChallengeSessionDomain(row)
			if err != nil {
				t.Fatalf("expected nil error, got %v", err)
			}
			if !reflect.DeepEqual(actual, expected) {
				t.Fatalf("expected %+v, got %+v", expected, actual)
			}
		})
	}
}

func TestToChallengeSessionDomain_WhenIDInvalid_ReturnsErrInvalidInput(t *testing.T) {
	row := postgres.ChallengeSessionRow{
		ID: pgtype.UUID{Valid: false},
	}
	_, err := postgres.ToChallengeSessionDomain(row)
	if !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput, got %v", err)
	}
}

func TestAuthEventMapper_RoundTrip(t *testing.T) {
	now := time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)
	userID := uuid.MustParse("11111111-1111-4111-8111-111111111111")
	errMsg := "[TEST] verification failed"

	tests := []struct {
		name  string
		event domain.AuthEvent
	}{
		{
			name: "with optional fields populated",
			event: domain.AuthEvent{
				ID:             uuid.MustParse("55555555-5555-4555-8555-555555555555"),
				EventType:      "login_finish",
				UserID:         &userID,
				CredentialID:   []byte("[TEST]-cred-id"),
				Status:         domain.AuthEventStatusFailure,
				ErrorMessage:   &errMsg,
				CeremonyDetail: []byte(`{"uv":true}`),
				CreatedAt:      now,
			},
		},
		{
			name: "with optional fields nil",
			event: domain.AuthEvent{
				ID:             uuid.MustParse("55555555-5555-4555-8555-555555555556"),
				EventType:      "register_finish",
				UserID:         nil,
				CredentialID:   nil,
				Status:         domain.AuthEventStatusSuccess,
				ErrorMessage:   nil,
				CeremonyDetail: []byte(`{"up":true}`),
				CreatedAt:      now,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			row := postgres.FromAuthEventDomain(tc.event)
			actual, err := postgres.ToAuthEventDomain(row)
			if err != nil {
				t.Fatalf("expected nil error, got %v", err)
			}
			if !reflect.DeepEqual(actual, tc.event) {
				t.Fatalf("expected %+v, got %+v", tc.event, actual)
			}
		})
	}
}

func TestToAuthEventDomain_WhenIDInvalid_ReturnsErrInvalidInput(t *testing.T) {
	row := postgres.AuthEventRow{
		ID: pgtype.UUID{Valid: false},
	}
	_, err := postgres.ToAuthEventDomain(row)
	if !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput, got %v", err)
	}
}

func TestSessionMapper_RoundTrip(t *testing.T) {
	now := time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		amr     []string
		wantAMR []string
	}{
		{
			name:    "with multiple AMR entries",
			amr:     []string{"fido2", "uv"},
			wantAMR: []string{"fido2", "uv"},
		},
		{
			name:    "nil AMR normalized to empty slice",
			amr:     nil,
			wantAMR: []string{},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in := domain.Session{
				ID:           uuid.MustParse("66666666-6666-4666-8666-666666666666"),
				UserID:       uuid.MustParse("11111111-1111-4111-8111-111111111111"),
				CredentialID: []byte("[TEST]-cred-id"),
				AMR:          tc.amr,
				ExpiresAt:    now.Add(1 * time.Hour),
				CreatedAt:    now,
			}

			row := postgres.FromSessionDomain(in)
			actual, err := postgres.ToSessionDomain(row)
			if err != nil {
				t.Fatalf("expected nil error, got %v", err)
			}

			expected := in
			expected.AMR = tc.wantAMR
			if !reflect.DeepEqual(actual, expected) {
				t.Fatalf("expected %+v, got %+v", expected, actual)
			}
			if actual.AMR == nil {
				t.Fatalf("expected non-nil empty AMR slice")
			}
		})
	}
}

func TestToSessionDomain_WhenRequiredUUIDInvalid_ReturnsErrInvalidInput(t *testing.T) {
	validID := pgtype.UUID{Bytes: [16]byte(uuid.MustParse("66666666-6666-4666-8666-666666666666")), Valid: true}

	tests := []struct {
		name string
		row  postgres.SessionRow
	}{
		{
			name: "invalid id",
			row:  postgres.SessionRow{ID: pgtype.UUID{Valid: false}, UserID: validID},
		},
		{
			name: "invalid user_id",
			row:  postgres.SessionRow{ID: validID, UserID: pgtype.UUID{Valid: false}},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := postgres.ToSessionDomain(tc.row)
			if !errors.Is(err, domain.ErrInvalidInput) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
		})
	}
}
