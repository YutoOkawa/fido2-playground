package usecase_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"fido2-playground/backend/auth-server/internal/domain"
	"fido2-playground/backend/auth-server/internal/usecase"
)

func TestValidateBeginRegistrationInput(t *testing.T) {
	valid, err := usecase.ValidateBeginRegistrationInput(domain.BeginRegistrationInput{
		Username:                "  test-user-001  ",
		DisplayName:             "  [TEST] User 001 ",
		Nickname:                " [TEST] Device ",
		ResidentKey:             domain.ResidentKeyRequired,
		UserVerification:        domain.UserVerificationPreferred,
		AuthenticatorAttachment: domain.AuthenticatorAttachmentPlatform,
		Attestation:             domain.AttestationDirect,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if valid.Username != "test-user-001" || valid.DisplayName != "[TEST] User 001" || valid.Nickname != "[TEST] Device" {
		t.Fatalf("expected trimmed strings, got %+v", valid)
	}

	base := domain.BeginRegistrationInput{
		Username:                "test-user-001",
		DisplayName:             "[TEST] User 001",
		Nickname:                "[TEST] Device",
		ResidentKey:             domain.ResidentKeyRequired,
		UserVerification:        domain.UserVerificationRequired,
		AuthenticatorAttachment: domain.AuthenticatorAttachmentUnspecified,
		Attestation:             domain.AttestationNone,
	}

	invalidCases := []struct {
		name   string
		mutate func(*domain.BeginRegistrationInput)
	}{
		{"empty username", func(in *domain.BeginRegistrationInput) { in.Username = "   " }},
		{"empty displayName", func(in *domain.BeginRegistrationInput) { in.DisplayName = "" }},
		{"empty nickname", func(in *domain.BeginRegistrationInput) { in.Nickname = "\t" }},
		{"empty residentKey", func(in *domain.BeginRegistrationInput) { in.ResidentKey = "" }},
		{"invalid residentKey", func(in *domain.BeginRegistrationInput) { in.ResidentKey = "always" }},
		{"empty userVerification", func(in *domain.BeginRegistrationInput) { in.UserVerification = "" }},
		{"invalid userVerification", func(in *domain.BeginRegistrationInput) { in.UserVerification = "strict" }},
		{"empty authenticatorAttachment", func(in *domain.BeginRegistrationInput) { in.AuthenticatorAttachment = "" }},
		{"invalid authenticatorAttachment", func(in *domain.BeginRegistrationInput) { in.AuthenticatorAttachment = "usb" }},
		{"empty attestation", func(in *domain.BeginRegistrationInput) { in.Attestation = "" }},
		{"invalid attestation", func(in *domain.BeginRegistrationInput) { in.Attestation = "self" }},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			in := base
			tc.mutate(&in)
			if _, err := usecase.ValidateBeginRegistrationInput(in); !errors.Is(err, domain.ErrInvalidInput) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
		})
	}
}

func TestResolveDiscoverable(t *testing.T) {
	tests := []struct {
		rk   domain.ResidentKeyRequirement
		be   bool
		want bool
	}{
		{domain.ResidentKeyRequired, false, true},
		{domain.ResidentKeyDiscouraged, true, false},
		{domain.ResidentKeyPreferred, true, true},
		{domain.ResidentKeyPreferred, false, false},
	}

	for _, tc := range tests {
		if got := usecase.ResolveDiscoverable(tc.rk, tc.be); got != tc.want {
			t.Fatalf("ResolveDiscoverable(%q, %v): expected %v, got %v", tc.rk, tc.be, tc.want, got)
		}
	}
}

func TestRegistrationUseCase_Begin_NewAndExistingUser(t *testing.T) {
	fixedNow := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	validInput := domain.BeginRegistrationInput{
		Username:                "test-alice",
		DisplayName:             "[TEST] Alice",
		Nickname:                "[TEST] Passkey",
		ResidentKey:             domain.ResidentKeyRequired,
		UserVerification:        domain.UserVerificationRequired,
		AuthenticatorAttachment: domain.AuthenticatorAttachmentUnspecified,
		Attestation:             domain.AttestationNone,
	}

	t.Run("new user generates 64-byte random userHandle without PII and stores challenge", func(t *testing.T) {
		users := &stubUserRepo{findByUsernameErr: domain.ErrNotFound}
		creds := &stubCredentialRepo{}
		challenges := &stubChallengeRepo{}
		events := &stubAuthEventRepo{}
		provider := &stubRegistrationProvider{
			beginOut: domain.RegistrationBeginOutput{
				Challenge:        "test-challenge-001",
				PublicKeyOptions: []byte(`{"challenge":"test-challenge-001"}`),
				SessionData:      []byte(`{"challenge":"test-challenge-001"}`),
			},
		}

		uc := usecase.NewRegistrationUseCase(usecase.RegistrationUseCaseDeps{
			Users:        users,
			Credentials:  creds,
			Challenges:   challenges,
			AuthEvents:   events,
			Provider:     provider,
			Now:          func() time.Time { return fixedNow },
			ChallengeTTL: 5 * time.Minute,
		})

		res, err := uc.Begin(context.Background(), validInput)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.ChallengeID == uuid.Nil() {
			t.Fatal("expected non-nil challengeId")
		}
		if len(users.created) != 1 {
			t.Fatalf("expected 1 created user, got %d", len(users.created))
		}
		createdUser := users.created[0]
		if len(createdUser.UserHandle) != 64 {
			t.Fatalf("expected 64-byte userHandle, got %d", len(createdUser.UserHandle))
		}
		if bytes.Contains(createdUser.UserHandle, []byte("test-alice")) {
			t.Fatal("userHandle must not contain username")
		}
		if createdUser.Role != domain.RoleUser {
			t.Fatalf("expected role user, got %q", createdUser.Role)
		}
		if len(provider.beginExistingCreds) != 0 {
			t.Fatalf("expected empty existing credentials, got %d", len(provider.beginExistingCreds))
		}
		if len(challenges.created) != 1 {
			t.Fatalf("expected 1 created challenge, got %d", len(challenges.created))
		}
		ch := challenges.created[0]
		if ch.CeremonyType != domain.CeremonyTypeRegistration {
			t.Fatalf("expected ceremony_type registration, got %q", ch.CeremonyType)
		}
		if !ch.ExpiresAt.Equal(fixedNow.Add(5 * time.Minute)) {
			t.Fatalf("expected expiresAt %v, got %v", fixedNow.Add(5*time.Minute), ch.ExpiresAt)
		}
	})

	t.Run("existing user passes existing credentials without creating user", func(t *testing.T) {
		existingUser := domain.User{
			ID:          uuid.MustParse("10000000-0000-7000-8000-000000000001"),
			UserHandle:  make([]byte, 64),
			Username:    "test-alice",
			DisplayName: "[TEST] Alice",
			Role:        domain.RoleUser,
		}
		existingCreds := []domain.Credential{
			{ID: uuid.MustParse("20000000-0000-7000-8000-000000000001"), CredentialID: []byte("cred-1")},
			{ID: uuid.MustParse("20000000-0000-7000-8000-000000000002"), CredentialID: []byte("cred-2")},
		}
		users := &stubUserRepo{foundUser: &existingUser}
		creds := &stubCredentialRepo{listByUserIDResult: existingCreds}
		challenges := &stubChallengeRepo{}
		provider := &stubRegistrationProvider{
			beginOut: domain.RegistrationBeginOutput{
				Challenge:        "test-challenge-002",
				PublicKeyOptions: []byte(`{"challenge":"test-challenge-002"}`),
				SessionData:      []byte(`{"challenge":"test-challenge-002"}`),
			},
		}

		uc := usecase.NewRegistrationUseCase(usecase.RegistrationUseCaseDeps{
			Users:       users,
			Credentials: creds,
			Challenges:  challenges,
			AuthEvents:  &stubAuthEventRepo{},
			Provider:    provider,
			Now:         func() time.Time { return fixedNow },
		})

		if _, err := uc.Begin(context.Background(), validInput); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(users.created) != 0 {
			t.Fatalf("expected 0 created users, got %d", len(users.created))
		}
		if len(provider.beginExistingCreds) != 2 {
			t.Fatalf("expected 2 existing credentials passed to provider, got %d", len(provider.beginExistingCreds))
		}
	})

	t.Run("invalid input returns ErrInvalidInput without calling repositories or provider", func(t *testing.T) {
		users := &stubUserRepo{}
		provider := &stubRegistrationProvider{}
		uc := usecase.NewRegistrationUseCase(usecase.RegistrationUseCaseDeps{
			Users:       users,
			Credentials: &stubCredentialRepo{},
			Challenges:  &stubChallengeRepo{},
			AuthEvents:  &stubAuthEventRepo{},
			Provider:    provider,
		})

		bad := validInput
		bad.ResidentKey = "invalid"
		if _, err := uc.Begin(context.Background(), bad); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("expected ErrInvalidInput, got %v", err)
		}
		if users.findByUsernameCalls != 0 || provider.beginCalls != 0 {
			t.Fatal("expected no repository or provider calls on invalid input")
		}
	})

	t.Run("repository or provider internal error propagates fail-fast", func(t *testing.T) {
		repoErr := errors.New("[TEST] db failure")
		uc := usecase.NewRegistrationUseCase(usecase.RegistrationUseCaseDeps{
			Users:       &stubUserRepo{findByUsernameErr: repoErr},
			Credentials: &stubCredentialRepo{},
			Challenges:  &stubChallengeRepo{},
			AuthEvents:  &stubAuthEventRepo{},
			Provider:    &stubRegistrationProvider{},
		})

		if _, err := uc.Begin(context.Background(), validInput); !errors.Is(err, repoErr) {
			t.Fatalf("expected %v, got %v", repoErr, err)
		}
	})
}

func TestRegistrationUseCase_Finish(t *testing.T) {
	fixedNow := time.Date(2026, 12, 30, 10, 5, 0, 0, time.UTC)
	userID := uuid.MustParse("10000000-0000-7000-8000-000000000010")
	challengeID := uuid.MustParse("30000000-0000-7000-8000-000000000010")
	aaguid := uuid.MustParse("40000000-0000-7000-8000-000000000010")

	testUser := domain.User{
		ID:          userID,
		UserHandle:  make([]byte, 64),
		Username:    "test-user",
		DisplayName: "[TEST] User",
		Role:        domain.RoleUser,
	}
	validSessionData, _ := json.Marshal(map[string]any{
		"webauthnSession": map[string]any{"challenge": "test-challenge"},
		"nickname":        "[TEST] Key",
		"residentKey":     "preferred",
	})
	validChallenge := domain.ChallengeSession{
		ID:           challengeID,
		CeremonyType: domain.CeremonyTypeRegistration,
		UserID:       &userID,
		Challenge:    "test-challenge",
		SessionData:  validSessionData,
	}

	t.Run("success persists credential and records register_finish success event", func(t *testing.T) {
		creds := &stubCredentialRepo{}
		events := &stubAuthEventRepo{}
		provider := &stubRegistrationProvider{
			verifyOut: domain.RegistrationVerifyOutput{
				Credential: domain.VerifiedRegistrationCredential{
					CredentialID:    []byte("test-cred-id"),
					PublicKey:       []byte("test-cose-pk"),
					AttestationType: "none",
					AAGUID:          aaguid,
					SignCount:       3,
					Transports:      []string{"hybrid", "internal"},
					BackupEligible:  true,
					BackupState:     true,
				},
				CeremonyTrace: domain.RegistrationCeremonyTrace{
					ClientData: &domain.ClientDataTrace{
						Type:      "webauthn.create",
						Challenge: "test-challenge",
						Origin:    "https://mac-mini.example.ts.net",
					},
					Flags:             &domain.AuthenticatorFlags{UP: true, UV: true, BE: true, BS: true, AT: true},
					RPIDHash:          bytes.Repeat([]byte{0xab}, 32),
					SignCount:         3,
					AAGUID:            &aaguid,
					AttestationFormat: "none",
				},
			},
		}

		uc := usecase.NewRegistrationUseCase(usecase.RegistrationUseCaseDeps{
			Users:       &stubUserRepo{foundUser: &testUser},
			Credentials: creds,
			Challenges:  &stubChallengeRepo{consumeResult: &validChallenge},
			AuthEvents:  events,
			Provider:    provider,
			Now:         func() time.Time { return fixedNow },
		})

		res, err := uc.Finish(context.Background(), domain.FinishRegistrationInput{
			ChallengeID:        challengeID,
			AttestationPayload: []byte(`{"id":"cred"}`),
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(creds.created) != 1 {
			t.Fatalf("expected 1 created credential, got %d", len(creds.created))
		}
		saved := creds.created[0]
		if saved.Nickname != "[TEST] Key" || !saved.IsDiscoverable || saved.SignCount != 3 || !saved.BackupEligible || !saved.BackupState {
			t.Fatalf("unexpected saved credential: %+v", saved)
		}
		if !slices.Equal(saved.Transports, []string{"hybrid", "internal"}) {
			t.Fatalf("unexpected transports: %v", saved.Transports)
		}
		if res.Credential.ID != saved.ID {
			t.Fatalf("expected result credential ID %s, got %s", saved.ID, res.Credential.ID)
		}
		if len(events.recorded) != 1 || events.recorded[0].EventType != domain.AuthEventTypeRegisterFinish || events.recorded[0].Status != domain.AuthEventStatusSuccess {
			t.Fatalf("expected success register_finish event, got %+v", events.recorded)
		}
	})

	t.Run("nil challengeId or empty payload returns ErrInvalidInput without calling repo", func(t *testing.T) {
		challenges := &stubChallengeRepo{}
		uc := usecase.NewRegistrationUseCase(usecase.RegistrationUseCaseDeps{
			Users:       &stubUserRepo{},
			Credentials: &stubCredentialRepo{},
			Challenges:  challenges,
			AuthEvents:  &stubAuthEventRepo{},
			Provider:    &stubRegistrationProvider{},
		})

		if _, err := uc.Finish(context.Background(), domain.FinishRegistrationInput{ChallengeID: uuid.Nil(), AttestationPayload: []byte(`{}`)}); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("expected ErrInvalidInput for nil challengeId, got %v", err)
		}
		if _, err := uc.Finish(context.Background(), domain.FinishRegistrationInput{ChallengeID: challengeID, AttestationPayload: nil}); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("expected ErrInvalidInput for empty payload, got %v", err)
		}
		if challenges.consumeCalls != 0 {
			t.Fatal("expected ConsumeByID not to be called")
		}
	})

	t.Run("missing/expired/mismatched challenge returns ErrChallengeNotFoundOrExpired", func(t *testing.T) {
		cases := []struct {
			name string
			repo *stubChallengeRepo
		}{
			{
				name: "repo returns ErrChallengeNotFoundOrExpired",
				repo: &stubChallengeRepo{consumeErr: domain.ErrChallengeNotFoundOrExpired},
			},
			{
				name: "wrong ceremony type",
				repo: &stubChallengeRepo{consumeResult: &domain.ChallengeSession{
					ID:           challengeID,
					CeremonyType: domain.CeremonyTypeAuthenticationDiscoverable,
					UserID:       &userID,
				}},
			},
			{
				name: "nil userID",
				repo: &stubChallengeRepo{consumeResult: &domain.ChallengeSession{
					ID:           challengeID,
					CeremonyType: domain.CeremonyTypeRegistration,
					UserID:       nil,
				}},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				uc := usecase.NewRegistrationUseCase(usecase.RegistrationUseCaseDeps{
					Users:       &stubUserRepo{},
					Credentials: &stubCredentialRepo{},
					Challenges:  tc.repo,
					AuthEvents:  &stubAuthEventRepo{},
					Provider:    &stubRegistrationProvider{},
				})
				_, err := uc.Finish(context.Background(), domain.FinishRegistrationInput{
					ChallengeID:        challengeID,
					AttestationPayload: []byte(`{"id":"cred"}`),
				})
				if !errors.Is(err, domain.ErrChallengeNotFoundOrExpired) {
					t.Fatalf("expected ErrChallengeNotFoundOrExpired, got %v", err)
				}
			})
		}
	})

	t.Run("verification failure records failure event with trace and does not create credential", func(t *testing.T) {
		creds := &stubCredentialRepo{}
		events := &stubAuthEventRepo{}
		provider := &stubRegistrationProvider{
			verifyOut: domain.RegistrationVerifyOutput{
				Credential: domain.VerifiedRegistrationCredential{CredentialID: []byte("bad-cred")},
				CeremonyTrace: domain.RegistrationCeremonyTrace{
					ClientData: &domain.ClientDataTrace{
						Type:      "webauthn.create",
						Challenge: "test-challenge",
						Origin:    "https://evil.example.com",
					},
					Flags: &domain.AuthenticatorFlags{UP: true, AT: true},
				},
			},
			verifyErr: domain.ErrWebAuthnVerificationFailed,
		}

		uc := usecase.NewRegistrationUseCase(usecase.RegistrationUseCaseDeps{
			Users:       &stubUserRepo{foundUser: &testUser},
			Credentials: creds,
			Challenges:  &stubChallengeRepo{consumeResult: &validChallenge},
			AuthEvents:  events,
			Provider:    provider,
			Now:         func() time.Time { return fixedNow },
		})

		_, err := uc.Finish(context.Background(), domain.FinishRegistrationInput{
			ChallengeID:        challengeID,
			AttestationPayload: []byte(`{"id":"cred"}`),
		})
		if !errors.Is(err, domain.ErrWebAuthnVerificationFailed) {
			t.Fatalf("expected ErrWebAuthnVerificationFailed, got %v", err)
		}
		if len(creds.created) != 0 {
			t.Fatal("expected Credentials.Create not to be called on verification failure")
		}
		if len(events.recorded) != 1 || events.recorded[0].Status != domain.AuthEventStatusFailure || events.recorded[0].ErrorMessage == nil {
			t.Fatalf("expected failure auth event, got %+v", events.recorded)
		}
		if !bytes.Contains(events.recorded[0].CeremonyDetail, []byte("https://evil.example.com")) {
			t.Fatalf("expected ceremony detail to include origin, got %s", string(events.recorded[0].CeremonyDetail))
		}
	})

	t.Run("duplicate credential_id records failure event and returns ErrAlreadyExists", func(t *testing.T) {
		creds := &stubCredentialRepo{createErr: domain.ErrAlreadyExists}
		events := &stubAuthEventRepo{}
		provider := &stubRegistrationProvider{
			verifyOut: domain.RegistrationVerifyOutput{
				Credential: domain.VerifiedRegistrationCredential{CredentialID: []byte("dup-cred")},
			},
		}

		uc := usecase.NewRegistrationUseCase(usecase.RegistrationUseCaseDeps{
			Users:       &stubUserRepo{foundUser: &testUser},
			Credentials: creds,
			Challenges:  &stubChallengeRepo{consumeResult: &validChallenge},
			AuthEvents:  events,
			Provider:    provider,
			Now:         func() time.Time { return fixedNow },
		})

		_, err := uc.Finish(context.Background(), domain.FinishRegistrationInput{
			ChallengeID:        challengeID,
			AttestationPayload: []byte(`{"id":"cred"}`),
		})
		if !errors.Is(err, domain.ErrAlreadyExists) {
			t.Fatalf("expected ErrAlreadyExists, got %v", err)
		}
		if len(events.recorded) != 1 || events.recorded[0].Status != domain.AuthEventStatusFailure {
			t.Fatalf("expected failure auth event on duplicate credential, got %+v", events.recorded)
		}
	})
}

type stubUserRepo struct {
	foundUser           *domain.User
	findByUsernameErr   error
	findByUsernameCalls int
	created             []domain.User
}

func (s *stubUserRepo) Create(_ context.Context, user *domain.User) error {
	s.created = append(s.created, *user)
	return nil
}

func (s *stubUserRepo) FindByID(_ context.Context, _ uuid.UUID) (*domain.User, error) {
	if s.foundUser == nil {
		return nil, domain.ErrNotFound
	}
	u := *s.foundUser
	return &u, nil
}

func (s *stubUserRepo) FindByUsername(_ context.Context, _ string) (*domain.User, error) {
	s.findByUsernameCalls++
	if s.findByUsernameErr != nil {
		return nil, s.findByUsernameErr
	}
	if s.foundUser == nil {
		return nil, domain.ErrNotFound
	}
	u := *s.foundUser
	return &u, nil
}

func (s *stubUserRepo) FindByUserHandle(_ context.Context, _ []byte) (*domain.User, error) {
	return nil, domain.ErrNotFound
}

func (s *stubUserRepo) ListAll(_ context.Context) ([]domain.User, error) {
	return nil, nil
}

type stubCredentialRepo struct {
	listByUserIDResult []domain.Credential
	createErr          error
	created            []domain.Credential
}

func (s *stubCredentialRepo) Create(_ context.Context, cred *domain.Credential) error {
	if s.createErr != nil {
		return s.createErr
	}
	s.created = append(s.created, *cred)
	return nil
}

func (s *stubCredentialRepo) FindByCredentialID(_ context.Context, _ []byte) (*domain.Credential, error) {
	return nil, domain.ErrNotFound
}

func (s *stubCredentialRepo) ListByUserID(_ context.Context, _ uuid.UUID) ([]domain.Credential, error) {
	return s.listByUserIDResult, nil
}

func (s *stubCredentialRepo) ListAll(_ context.Context) ([]domain.Credential, error) {
	return nil, nil
}

func (s *stubCredentialRepo) UpdateUsage(_ context.Context, _ []byte, _ uint32, _ bool, _ bool, _ time.Time) error {
	return nil
}

func (s *stubCredentialRepo) UpdateNickname(_ context.Context, _ uuid.UUID, _ string) error {
	return nil
}

func (s *stubCredentialRepo) Delete(_ context.Context, _ uuid.UUID) error {
	return nil
}

type stubChallengeRepo struct {
	created       []domain.ChallengeSession
	consumeResult *domain.ChallengeSession
	consumeErr    error
	consumeCalls  int
}

func (s *stubChallengeRepo) Create(_ context.Context, ch *domain.ChallengeSession) error {
	s.created = append(s.created, *ch)
	return nil
}

func (s *stubChallengeRepo) ConsumeByID(_ context.Context, _ uuid.UUID, _ time.Time) (*domain.ChallengeSession, error) {
	s.consumeCalls++
	if s.consumeErr != nil {
		return nil, s.consumeErr
	}
	if s.consumeResult == nil {
		return nil, domain.ErrChallengeNotFoundOrExpired
	}
	ch := *s.consumeResult
	return &ch, nil
}

func (s *stubChallengeRepo) ListActive(_ context.Context, _ time.Time) ([]domain.ChallengeSession, error) {
	return nil, nil
}

func (s *stubChallengeRepo) DeleteExpired(_ context.Context, _ time.Time) error {
	return nil
}

type stubAuthEventRepo struct {
	recorded []domain.AuthEvent
}

func (s *stubAuthEventRepo) Record(_ context.Context, ev *domain.AuthEvent) error {
	s.recorded = append(s.recorded, *ev)
	return nil
}

func (s *stubAuthEventRepo) ListRecent(_ context.Context, _ int) ([]domain.AuthEvent, error) {
	return nil, nil
}

type stubRegistrationProvider struct {
	beginOut           domain.RegistrationBeginOutput
	beginErr           error
	beginCalls         int
	beginExistingCreds []domain.Credential
	verifyOut          domain.RegistrationVerifyOutput
	verifyErr          error
}

func (s *stubRegistrationProvider) BeginRegistration(_ domain.User, existingCredentials []domain.Credential, _ domain.RegistrationOptions) (domain.RegistrationBeginOutput, error) {
	s.beginCalls++
	s.beginExistingCreds = existingCredentials
	return s.beginOut, s.beginErr
}

func (s *stubRegistrationProvider) VerifyRegistration(_ domain.User, _ []byte, _ []byte) (domain.RegistrationVerifyOutput, error) {
	return s.verifyOut, s.verifyErr
}
