package http_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"uuid"

	"fido2-playground/backend/auth-server/internal/domain"
	presentationhttp "fido2-playground/backend/auth-server/internal/presentation/http"
)

type stubRegistrationUseCase struct {
	beginResult  domain.BeginRegistrationResult
	beginErr     error
	finishResult domain.FinishRegistrationResult
	finishErr    error
}

func (s stubRegistrationUseCase) Begin(_ context.Context, _ domain.BeginRegistrationInput) (domain.BeginRegistrationResult, error) {
	return s.beginResult, s.beginErr
}

func (s stubRegistrationUseCase) Finish(_ context.Context, _ domain.FinishRegistrationInput) (domain.FinishRegistrationResult, error) {
	return s.finishResult, s.finishErr
}

func TestToBeginRegistrationInput(t *testing.T) {
	dto := presentationhttp.BeginRegistrationRequestDTO{
		Username:                "test-user",
		DisplayName:             "[TEST] User",
		Nickname:                "[TEST] Device",
		ResidentKey:             "required",
		UserVerification:        "preferred",
		AuthenticatorAttachment: "platform",
		Attestation:             "direct",
	}

	got := presentationhttp.ToBeginRegistrationInput(dto)
	want := domain.BeginRegistrationInput{
		Username:                "test-user",
		DisplayName:             "[TEST] User",
		Nickname:                "[TEST] Device",
		ResidentKey:             domain.ResidentKeyRequired,
		UserVerification:        domain.UserVerificationPreferred,
		AuthenticatorAttachment: domain.AuthenticatorAttachmentPlatform,
		Attestation:             domain.AttestationDirect,
	}
	if got != want {
		t.Fatalf("expected %+v, got %+v", want, got)
	}
}

func TestToFinishRegistrationInput(t *testing.T) {
	validID := "01941234-5678-7abc-def0-123456789abc"
	got, err := presentationhttp.ToFinishRegistrationInput(presentationhttp.FinishRegistrationRequestDTO{
		ChallengeID: validID,
		Credential:  json.RawMessage(`{"id":"abc"}`),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.ChallengeID.String() != validID || string(got.AttestationPayload) != `{"id":"abc"}` {
		t.Fatalf("unexpected parsed input: %+v", got)
	}

	invalidCases := []struct {
		name string
		dto  presentationhttp.FinishRegistrationRequestDTO
	}{
		{"empty challengeId", presentationhttp.FinishRegistrationRequestDTO{ChallengeID: "", Credential: json.RawMessage(`{"id":"a"}`)}},
		{"invalid UUID", presentationhttp.FinishRegistrationRequestDTO{ChallengeID: "not-a-uuid", Credential: json.RawMessage(`{"id":"a"}`)}},
		{"nil UUID", presentationhttp.FinishRegistrationRequestDTO{ChallengeID: uuid.Nil().String(), Credential: json.RawMessage(`{"id":"a"}`)}},
		{"empty credential", presentationhttp.FinishRegistrationRequestDTO{ChallengeID: validID, Credential: nil}},
		{"null credential", presentationhttp.FinishRegistrationRequestDTO{ChallengeID: validID, Credential: json.RawMessage(`null`)}},
		{"array credential", presentationhttp.FinishRegistrationRequestDTO{ChallengeID: validID, Credential: json.RawMessage(`["bad"]`)}},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := presentationhttp.ToFinishRegistrationInput(tc.dto); !errors.Is(err, domain.ErrInvalidInput) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
		})
	}
}

func TestToBeginRegistrationResponseDTO(t *testing.T) {
	chID := uuid.MustParse("01941234-5678-7abc-def0-123456789abc")
	dto := presentationhttp.ToBeginRegistrationResponseDTO(domain.BeginRegistrationResult{
		ChallengeID:      chID,
		PublicKeyOptions: []byte(`{"rp":{"id":"mac-mini.example.ts.net"}}`),
	})

	if dto.ChallengeID != chID.String() {
		t.Fatalf("expected challengeId %s, got %s", chID.String(), dto.ChallengeID)
	}
	if string(dto.PublicKey) != `{"rp":{"id":"mac-mini.example.ts.net"}}` {
		t.Fatalf("unexpected publicKey JSON: %s", string(dto.PublicKey))
	}
}

func TestToFinishRegistrationResponseDTO_EncodingsAndNilTransports(t *testing.T) {
	userID := uuid.MustParse("10000000-0000-7000-8000-000000000001")
	credUUID := uuid.MustParse("20000000-0000-7000-8000-000000000001")
	aaguid := uuid.MustParse("30000000-0000-7000-8000-000000000001")
	userHandle := []byte{0x01, 0x02, 0xff}
	credID := []byte{0xfe, 0xef, 0xaa}
	rpIDHash := []byte{0xaa, 0xbb, 0xcc}
	createdAt := time.Date(2026, 12, 30, 19, 0, 0, 0, time.FixedZone("JST", 9*3600))

	dto := presentationhttp.ToFinishRegistrationResponseDTO(domain.FinishRegistrationResult{
		User: domain.User{
			ID:          userID,
			Username:    "test-user",
			DisplayName: "[TEST] User",
			UserHandle:  userHandle,
			Role:        domain.RoleUser,
		},
		Credential: domain.Credential{
			ID:              credUUID,
			CredentialID:    credID,
			AttestationType: "none",
			AAGUID:          aaguid,
			SignCount:       4,
			Transports:      nil,
			BackupEligible:  true,
			BackupState:     false,
			IsDiscoverable:  true,
			Nickname:        "[TEST] Key",
			CreatedAt:       createdAt,
		},
		CeremonyTrace: domain.RegistrationCeremonyTrace{
			ClientData: &domain.ClientDataTrace{
				Type:        "webauthn.create",
				Challenge:   "test-challenge",
				Origin:      "https://mac-mini.example.ts.net",
				CrossOrigin: false,
			},
			Flags: &domain.AuthenticatorFlags{
				UP: true, UV: true, BE: true, BS: false, AT: true, ED: false,
			},
			RPIDHash:          rpIDHash,
			SignCount:         4,
			AAGUID:            &aaguid,
			AttestationFormat: "none",
		},
	})

	if dto.User.UserHandle != base64.RawURLEncoding.EncodeToString(userHandle) || strings.Contains(dto.User.UserHandle, "=") {
		t.Fatalf("expected unpadded Base64URL userHandle, got %q", dto.User.UserHandle)
	}
	if dto.Credential.CredentialID != base64.RawURLEncoding.EncodeToString(credID) || strings.Contains(dto.Credential.CredentialID, "=") {
		t.Fatalf("expected unpadded Base64URL credentialId, got %q", dto.Credential.CredentialID)
	}
	if dto.CeremonyTrace.RPIDHash != base64.RawURLEncoding.EncodeToString(rpIDHash) || strings.Contains(dto.CeremonyTrace.RPIDHash, "=") {
		t.Fatalf("expected unpadded Base64URL rpIdHash, got %q", dto.CeremonyTrace.RPIDHash)
	}
	if dto.Credential.Transports == nil || len(dto.Credential.Transports) != 0 {
		t.Fatalf("expected non-nil empty transports slice, got %#v", dto.Credential.Transports)
	}
	if dto.Credential.CreatedAt != "2026-12-30T10:00:00Z" {
		t.Fatalf("expected UTC RFC3339 createdAt, got %q", dto.Credential.CreatedAt)
	}
	if dto.CeremonyTrace.Flags == nil || !dto.CeremonyTrace.Flags.UP || !dto.CeremonyTrace.Flags.UV || !dto.CeremonyTrace.Flags.BE || dto.CeremonyTrace.Flags.BS || !dto.CeremonyTrace.Flags.AT || dto.CeremonyTrace.Flags.ED {
		t.Fatalf("unexpected flags DTO: %+v", dto.CeremonyTrace.Flags)
	}
}

func TestMapErrorToHTTP(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		wantCode int
		wantErr  string
	}{
		{"ErrInvalidInput", domain.ErrInvalidInput, http.StatusBadRequest, "invalid_request"},
		{"ErrChallengeNotFoundOrExpired", domain.ErrChallengeNotFoundOrExpired, http.StatusBadRequest, "invalid_or_expired_challenge"},
		{"ErrWebAuthnVerificationFailed", domain.ErrWebAuthnVerificationFailed, http.StatusBadRequest, "webauthn_verification_failed"},
		{"ErrAlreadyExists", domain.ErrAlreadyExists, http.StatusConflict, "credential_already_exists"},
		{"Unexpected error", errors.New("[TEST] unexpected"), http.StatusInternalServerError, "internal_error"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			status, payload := presentationhttp.MapErrorToHTTP(tc.err)
			if status != tc.wantCode || payload.Error.Code != tc.wantErr {
				t.Fatalf("expected (%d, %q), got (%d, %q)", tc.wantCode, tc.wantErr, status, payload.Error.Code)
			}
		})
	}
}

func TestRegistrationHandlers_RejectMalformedAndUnknownFields(t *testing.T) {
	router := presentationhttp.NewRouter(presentationhttp.RouterDeps{
		HealthUseCase:       stubHealthUseCase{},
		RegistrationUseCase: stubRegistrationUseCase{},
	})

	cases := []struct {
		name   string
		path   string
		body   string
	}{
		{"begin malformed json", "/api/auth/register/begin", `{bad`},
		{"begin unknown field", "/api/auth/register/begin", `{"username":"u","unknownField":true}`},
		{"finish malformed json", "/api/auth/register/finish", `{bad`},
		{"finish unknown field", "/api/auth/register/finish", `{"challengeId":"01941234-5678-7abc-def0-123456789abc","credential":{},"extra":1}`},
		{"finish invalid uuid", "/api/auth/register/finish", `{"challengeId":"not-uuid","credential":{"id":"abc"}}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tc.path, bytes.NewBufferString(tc.body))
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d (%s)", rec.Code, rec.Body.String())
			}
			if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
				t.Fatalf("unexpected Content-Type: %q", got)
			}
			var errResp presentationhttp.ErrorResponseDTO
			if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
				t.Fatalf("unmarshal error response: %v", err)
			}
			if errResp.Error.Code != "invalid_request" {
				t.Fatalf("expected error.code invalid_request, got %q", errResp.Error.Code)
			}
		})
	}
}
