package usecase

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"uuid"

	"fido2-playground/backend/auth-server/internal/domain"
)

const (
	DefaultRegistrationChallengeTTL = 5 * time.Minute
	UserHandleByteLength            = 64
)

type RegistrationUseCaseDeps struct {
	Users        domain.UserRepository
	Credentials  domain.CredentialRepository
	Challenges   domain.ChallengeRepository
	AuthEvents   domain.AuthEventRepository
	Provider     domain.RegistrationProvider
	Now          func() time.Time
	ChallengeTTL time.Duration
}

type registrationUseCase struct {
	users        domain.UserRepository
	credentials  domain.CredentialRepository
	challenges   domain.ChallengeRepository
	authEvents   domain.AuthEventRepository
	provider     domain.RegistrationProvider
	now          func() time.Time
	challengeTTL time.Duration
}

func NewRegistrationUseCase(deps RegistrationUseCaseDeps) domain.RegistrationUseCase {
	nowFn := deps.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	ttl := deps.ChallengeTTL
	if ttl <= 0 {
		ttl = DefaultRegistrationChallengeTTL
	}
	return &registrationUseCase{
		users:        deps.Users,
		credentials:  deps.Credentials,
		challenges:   deps.Challenges,
		authEvents:   deps.AuthEvents,
		provider:     deps.Provider,
		now:          nowFn,
		challengeTTL: ttl,
	}
}

// ValidateBeginRegistrationInput validates required text fields and WebAuthn option enums without fallbacks.
func ValidateBeginRegistrationInput(input domain.BeginRegistrationInput) (domain.BeginRegistrationInput, error) {
	username := strings.TrimSpace(input.Username)
	displayName := strings.TrimSpace(input.DisplayName)
	nickname := strings.TrimSpace(input.Nickname)
	if username == "" || displayName == "" || nickname == "" {
		return domain.BeginRegistrationInput{}, fmt.Errorf("%w: username, displayName, and nickname are required", domain.ErrInvalidInput)
	}

	switch input.ResidentKey {
	case domain.ResidentKeyRequired, domain.ResidentKeyPreferred, domain.ResidentKeyDiscouraged:
	default:
		return domain.BeginRegistrationInput{}, fmt.Errorf("%w: invalid residentKey %q", domain.ErrInvalidInput, input.ResidentKey)
	}

	switch input.UserVerification {
	case domain.UserVerificationRequired, domain.UserVerificationPreferred, domain.UserVerificationDiscouraged:
	default:
		return domain.BeginRegistrationInput{}, fmt.Errorf("%w: invalid userVerification %q", domain.ErrInvalidInput, input.UserVerification)
	}

	switch input.AuthenticatorAttachment {
	case domain.AuthenticatorAttachmentUnspecified, domain.AuthenticatorAttachmentPlatform, domain.AuthenticatorAttachmentCrossPlatform:
	default:
		return domain.BeginRegistrationInput{}, fmt.Errorf("%w: invalid authenticatorAttachment %q", domain.ErrInvalidInput, input.AuthenticatorAttachment)
	}

	switch input.Attestation {
	case domain.AttestationNone, domain.AttestationIndirect, domain.AttestationDirect, domain.AttestationEnterprise:
	default:
		return domain.BeginRegistrationInput{}, fmt.Errorf("%w: invalid attestation %q", domain.ErrInvalidInput, input.Attestation)
	}

	return domain.BeginRegistrationInput{
		Username:                username,
		DisplayName:             displayName,
		Nickname:                nickname,
		ResidentKey:             input.ResidentKey,
		UserVerification:        input.UserVerification,
		AuthenticatorAttachment: input.AuthenticatorAttachment,
		Attestation:             input.Attestation,
	}, nil
}

// ResolveDiscoverable deterministically resolves credential.is_discoverable from residentKey requirement and BE flag.
func ResolveDiscoverable(residentKey domain.ResidentKeyRequirement, backupEligible bool) bool {
	switch residentKey {
	case domain.ResidentKeyRequired:
		return true
	case domain.ResidentKeyDiscouraged:
		return false
	case domain.ResidentKeyPreferred:
		return backupEligible
	default:
		return false
	}
}

type registrationSessionEnvelope struct {
	WebAuthnSession json.RawMessage               `json:"webauthnSession"`
	Nickname        string                        `json:"nickname"`
	ResidentKey     domain.ResidentKeyRequirement `json:"residentKey"`
}

func (u *registrationUseCase) Begin(ctx context.Context, input domain.BeginRegistrationInput) (domain.BeginRegistrationResult, error) {
	valid, err := ValidateBeginRegistrationInput(input)
	if err != nil {
		return domain.BeginRegistrationResult{}, err
	}

	now := u.now().UTC()
	user, existingCreds, err := u.resolveUserAndCredentials(ctx, valid, now)
	if err != nil {
		return domain.BeginRegistrationResult{}, err
	}

	beginOut, err := u.provider.BeginRegistration(user, existingCreds, domain.RegistrationOptions{
		ResidentKey:             valid.ResidentKey,
		UserVerification:        valid.UserVerification,
		AuthenticatorAttachment: valid.AuthenticatorAttachment,
		Attestation:             valid.Attestation,
	})
	if err != nil {
		return domain.BeginRegistrationResult{}, err
	}

	envelopeBytes, err := json.Marshal(registrationSessionEnvelope{
		WebAuthnSession: json.RawMessage(beginOut.SessionData),
		Nickname:        valid.Nickname,
		ResidentKey:     valid.ResidentKey,
	})
	if err != nil {
		return domain.BeginRegistrationResult{}, fmt.Errorf("marshal registration session envelope: %w", err)
	}

	challengeID := uuid.NewV7()
	if err := u.challenges.Create(ctx, &domain.ChallengeSession{
		ID:           challengeID,
		CeremonyType: domain.CeremonyTypeRegistration,
		UserID:       &user.ID,
		Challenge:    beginOut.Challenge,
		SessionData:  envelopeBytes,
		ExpiresAt:    now.Add(u.challengeTTL),
		CreatedAt:    now,
	}); err != nil {
		return domain.BeginRegistrationResult{}, err
	}

	return domain.BeginRegistrationResult{
		ChallengeID:      challengeID,
		PublicKeyOptions: beginOut.PublicKeyOptions,
	}, nil
}

func (u *registrationUseCase) Finish(ctx context.Context, input domain.FinishRegistrationInput) (domain.FinishRegistrationResult, error) {
	if input.ChallengeID == uuid.Nil() || len(input.AttestationPayload) == 0 {
		return domain.FinishRegistrationResult{}, fmt.Errorf("%w: challengeId and credential payload are required", domain.ErrInvalidInput)
	}

	now := u.now().UTC()
	ch, err := u.challenges.ConsumeByID(ctx, input.ChallengeID, now)
	if err != nil {
		return domain.FinishRegistrationResult{}, err
	}
	if ch.CeremonyType != domain.CeremonyTypeRegistration || ch.UserID == nil {
		return domain.FinishRegistrationResult{}, domain.ErrChallengeNotFoundOrExpired
	}

	var env registrationSessionEnvelope
	if err := json.Unmarshal(ch.SessionData, &env); err != nil {
		return domain.FinishRegistrationResult{}, fmt.Errorf("unmarshal registration session envelope: %w", err)
	}

	user, err := u.users.FindByID(ctx, *ch.UserID)
	if err != nil {
		return domain.FinishRegistrationResult{}, err
	}

	verifyOut, err := u.provider.VerifyRegistration(*user, env.WebAuthnSession, input.AttestationPayload)
	ceremonyDetail := marshalCeremonyTraceDetail(verifyOut.CeremonyTrace)
	if err != nil {
		errMsg := err.Error()
		_ = u.authEvents.Record(ctx, &domain.AuthEvent{
			ID:             uuid.NewV7(),
			EventType:      domain.AuthEventTypeRegisterFinish,
			UserID:         &user.ID,
			CredentialID:   slices.Clone(verifyOut.Credential.CredentialID),
			Status:         domain.AuthEventStatusFailure,
			ErrorMessage:   &errMsg,
			CeremonyDetail: ceremonyDetail,
			CreatedAt:      now,
		})
		return domain.FinishRegistrationResult{}, err
	}

	transports := verifyOut.Credential.Transports
	if transports == nil {
		transports = []string{}
	} else {
		transports = slices.Clone(transports)
	}

	cred := domain.Credential{
		ID:              uuid.NewV7(),
		UserID:          user.ID,
		CredentialID:    slices.Clone(verifyOut.Credential.CredentialID),
		PublicKey:       slices.Clone(verifyOut.Credential.PublicKey),
		AttestationType: verifyOut.Credential.AttestationType,
		AAGUID:          verifyOut.Credential.AAGUID,
		SignCount:       verifyOut.Credential.SignCount,
		CloneWarning:    false,
		Transports:      transports,
		BackupEligible:  verifyOut.Credential.BackupEligible,
		BackupState:     verifyOut.Credential.BackupState,
		IsDiscoverable:  ResolveDiscoverable(env.ResidentKey, verifyOut.Credential.BackupEligible),
		Nickname:        env.Nickname,
		CreatedAt:       now,
	}

	if err := u.credentials.Create(ctx, &cred); err != nil {
		if errors.Is(err, domain.ErrAlreadyExists) {
			errMsg := "credential already exists"
			_ = u.authEvents.Record(ctx, &domain.AuthEvent{
				ID:             uuid.NewV7(),
				EventType:      domain.AuthEventTypeRegisterFinish,
				UserID:         &user.ID,
				CredentialID:   slices.Clone(cred.CredentialID),
				Status:         domain.AuthEventStatusFailure,
				ErrorMessage:   &errMsg,
				CeremonyDetail: ceremonyDetail,
				CreatedAt:      now,
			})
		}
		return domain.FinishRegistrationResult{}, err
	}

	if err := u.authEvents.Record(ctx, &domain.AuthEvent{
		ID:             uuid.NewV7(),
		EventType:      domain.AuthEventTypeRegisterFinish,
		UserID:         &user.ID,
		CredentialID:   slices.Clone(cred.CredentialID),
		Status:         domain.AuthEventStatusSuccess,
		ErrorMessage:   nil,
		CeremonyDetail: ceremonyDetail,
		CreatedAt:      now,
	}); err != nil {
		return domain.FinishRegistrationResult{}, err
	}

	return domain.FinishRegistrationResult{
		User:          *user,
		Credential:    cred,
		CeremonyTrace: verifyOut.CeremonyTrace,
	}, nil
}

func (u *registrationUseCase) resolveUserAndCredentials(ctx context.Context, input domain.BeginRegistrationInput, now time.Time) (domain.User, []domain.Credential, error) {
	existingUser, err := u.users.FindByUsername(ctx, input.Username)
	if err == nil {
		creds, listErr := u.credentials.ListByUserID(ctx, existingUser.ID)
		if listErr != nil {
			return domain.User{}, nil, listErr
		}
		return *existingUser, creds, nil
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return domain.User{}, nil, err
	}

	userHandle := make([]byte, UserHandleByteLength)
	if _, randErr := rand.Read(userHandle); randErr != nil {
		return domain.User{}, nil, fmt.Errorf("generate user handle: %w", randErr)
	}

	newUser := domain.User{
		ID:          uuid.NewV7(),
		UserHandle:  userHandle,
		Username:    input.Username,
		DisplayName: input.DisplayName,
		Role:        domain.RoleUser,
		CreatedAt:   now,
	}
	if createErr := u.users.Create(ctx, &newUser); createErr != nil {
		return domain.User{}, nil, createErr
	}

	return newUser, nil, nil
}

type ceremonyTraceDetailJSON struct {
	ClientData        *clientDataDetailJSON        `json:"clientData,omitempty"`
	Flags             *authenticatorFlagsDetailJSON `json:"flags,omitempty"`
	RPIDHash          string                       `json:"rpIdHash,omitempty"`
	SignCount         uint32                       `json:"signCount"`
	AAGUID            string                       `json:"aaguid,omitempty"`
	AttestationFormat string                       `json:"attestationFormat,omitempty"`
}

type clientDataDetailJSON struct {
	Type        string `json:"type"`
	Challenge   string `json:"challenge"`
	Origin      string `json:"origin"`
	CrossOrigin bool   `json:"crossOrigin"`
}

type authenticatorFlagsDetailJSON struct {
	UP bool `json:"up"`
	UV bool `json:"uv"`
	BE bool `json:"be"`
	BS bool `json:"bs"`
	AT bool `json:"at"`
	ED bool `json:"ed"`
}

func marshalCeremonyTraceDetail(trace domain.RegistrationCeremonyTrace) []byte {
	detail := ceremonyTraceDetailJSON{
		SignCount:         trace.SignCount,
		AttestationFormat: trace.AttestationFormat,
	}
	if trace.ClientData != nil {
		detail.ClientData = &clientDataDetailJSON{
			Type:        trace.ClientData.Type,
			Challenge:   trace.ClientData.Challenge,
			Origin:      trace.ClientData.Origin,
			CrossOrigin: trace.ClientData.CrossOrigin,
		}
	}
	if trace.Flags != nil {
		detail.Flags = &authenticatorFlagsDetailJSON{
			UP: trace.Flags.UP,
			UV: trace.Flags.UV,
			BE: trace.Flags.BE,
			BS: trace.Flags.BS,
			AT: trace.Flags.AT,
			ED: trace.Flags.ED,
		}
	}
	if len(trace.RPIDHash) > 0 {
		detail.RPIDHash = base64.RawURLEncoding.EncodeToString(trace.RPIDHash)
	}
	if trace.AAGUID != nil {
		detail.AAGUID = trace.AAGUID.String()
	}

	b, err := json.Marshal(detail)
	if err != nil {
		return []byte("{}")
	}
	return b
}
