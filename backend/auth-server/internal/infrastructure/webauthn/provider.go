package webauthn

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"uuid"

	"fido2-playground/backend/auth-server/internal/domain"
	"github.com/go-webauthn/webauthn/protocol"
	gowebauthn "github.com/go-webauthn/webauthn/webauthn"
)

type Config struct {
	RPID          string
	RPDisplayName string
	RPOrigins     []string
	Timeout       time.Duration
}

type registrationProvider struct {
	wa *gowebauthn.WebAuthn
}

// NewRegistrationProvider initializes github.com/go-webauthn/webauthn and returns domain.RegistrationProvider (Fail-fast).
func NewRegistrationProvider(cfg Config) (domain.RegistrationProvider, error) {
	if strings.TrimSpace(cfg.RPID) == "" {
		return nil, fmt.Errorf("%w: RPID must not be empty", domain.ErrInvalidInput)
	}
	if strings.TrimSpace(cfg.RPDisplayName) == "" {
		return nil, fmt.Errorf("%w: RPDisplayName must not be empty", domain.ErrInvalidInput)
	}
	if len(cfg.RPOrigins) == 0 {
		return nil, fmt.Errorf("%w: RPOrigins must not be empty", domain.ErrInvalidInput)
	}
	for _, origin := range cfg.RPOrigins {
		if !strings.HasPrefix(origin, "http://") && !strings.HasPrefix(origin, "https://") {
			return nil, fmt.Errorf("%w: RPOrigin %q must start with http:// or https://", domain.ErrInvalidInput, origin)
		}
	}

	waCfg := &gowebauthn.Config{
		RPID:                              cfg.RPID,
		RPDisplayName:                     cfg.RPDisplayName,
		RPOrigins:                         slices.Clone(cfg.RPOrigins),
		EncodeUserIDAsString:              false,
		ExtensionsUnsolicitedOutputPolicy: protocol.UnsolicitedOutputPolicyIgnore,
	}
	if cfg.Timeout > 0 {
		// Challenge expiration is enforced deterministically via ChallengeRepository.ConsumeByID.
		waCfg.Timeouts.Registration = gowebauthn.TimeoutConfig{
			Enforce:    false,
			Timeout:    cfg.Timeout,
			TimeoutUVD: cfg.Timeout,
		}
	}

	wa, err := gowebauthn.New(waCfg)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize webauthn: %w", err)
	}

	return &registrationProvider{wa: wa}, nil
}

func (p *registrationProvider) BeginRegistration(user domain.User, existingCredentials []domain.Credential, opts domain.RegistrationOptions) (domain.RegistrationBeginOutput, error) {
	selection, err := BuildAuthenticatorSelection(opts)
	if err != nil {
		return domain.RegistrationBeginOutput{}, err
	}
	conveyance, err := MapConveyancePreference(opts.Attestation)
	if err != nil {
		return domain.RegistrationBeginOutput{}, err
	}

	regOpts := []gowebauthn.RegistrationOption{
		gowebauthn.WithAuthenticatorSelection(selection),
		gowebauthn.WithConveyancePreference(conveyance),
	}
	if len(existingCredentials) > 0 {
		regOpts = append(regOpts, gowebauthn.WithExclusions(ToCredentialDescriptors(existingCredentials)))
	}

	creation, session, err := p.wa.BeginRegistration(registrationUserAdapter{user: user}, regOpts...)
	if err != nil {
		return domain.RegistrationBeginOutput{}, fmt.Errorf("begin registration failed: %w", err)
	}

	publicKeyJSON, err := json.Marshal(creation.Response)
	if err != nil {
		return domain.RegistrationBeginOutput{}, fmt.Errorf("marshal publicKey options: %w", err)
	}

	sessionJSON, err := json.Marshal(session)
	if err != nil {
		return domain.RegistrationBeginOutput{}, fmt.Errorf("marshal webauthn session: %w", err)
	}

	return domain.RegistrationBeginOutput{
		Challenge:        session.Challenge,
		PublicKeyOptions: publicKeyJSON,
		SessionData:      sessionJSON,
	}, nil
}

func (p *registrationProvider) VerifyRegistration(user domain.User, sessionData []byte, attestationPayload []byte) (domain.RegistrationVerifyOutput, error) {
	var session gowebauthn.SessionData
	if err := json.Unmarshal(sessionData, &session); err != nil {
		return domain.RegistrationVerifyOutput{}, fmt.Errorf("%w: invalid stored session data: %v", domain.ErrWebAuthnVerificationFailed, err)
	}

	parsed, err := protocol.ParseCredentialCreationResponseBytes(attestationPayload)
	if err != nil {
		return domain.RegistrationVerifyOutput{}, fmt.Errorf("%w: %v", domain.ErrWebAuthnVerificationFailed, err)
	}

	trace := buildCeremonyTrace(parsed)
	credID := slices.Clone(parsed.Response.AttestationObject.AuthData.AttData.CredentialID)

	cred, err := p.wa.CreateCredential(registrationUserAdapter{user: user}, session, parsed)
	if err != nil {
		return domain.RegistrationVerifyOutput{
			Credential: domain.VerifiedRegistrationCredential{
				CredentialID: credID,
			},
			CeremonyTrace: trace,
		}, fmt.Errorf("%w: %v", domain.ErrWebAuthnVerificationFailed, err)
	}

	var aaguid uuid.UUID
	if len(cred.Authenticator.AAGUID) == 16 {
		copy(aaguid[:], cred.Authenticator.AAGUID)
	}

	transports := make([]string, 0, len(cred.Transport))
	for _, t := range cred.Transport {
		transports = append(transports, string(t))
	}

	return domain.RegistrationVerifyOutput{
		Credential: domain.VerifiedRegistrationCredential{
			CredentialID:    slices.Clone(cred.ID),
			PublicKey:       slices.Clone(cred.PublicKey),
			AttestationType: cred.AttestationType,
			AAGUID:          aaguid,
			SignCount:       cred.Authenticator.SignCount,
			Transports:      transports,
			BackupEligible:  cred.Flags.BackupEligible,
			BackupState:     cred.Flags.BackupState,
		},
		CeremonyTrace: trace,
	}, nil
}

func buildCeremonyTrace(parsed *protocol.ParsedCredentialCreationData) domain.RegistrationCeremonyTrace {
	trace := domain.RegistrationCeremonyTrace{
		AttestationFormat: parsed.Response.AttestationObject.Format,
	}

	if clientData, err := DecodeClientDataJSON(parsed.Raw.AttestationResponse.ClientDataJSON); err == nil {
		trace.ClientData = &clientData
	}

	if authData, err := DecodeAuthenticatorData(parsed.Response.AttestationObject.RawAuthData); err == nil {
		flags := authData.Flags
		trace.Flags = &flags
		trace.RPIDHash = authData.RPIDHash
		trace.SignCount = authData.SignCount
		trace.AAGUID = authData.AAGUID
	}

	return trace
}

type registrationUserAdapter struct {
	user domain.User
}

func (u registrationUserAdapter) WebAuthnID() []byte {
	return u.user.UserHandle
}

func (u registrationUserAdapter) WebAuthnName() string {
	return u.user.Username
}

func (u registrationUserAdapter) WebAuthnDisplayName() string {
	return u.user.DisplayName
}

func (u registrationUserAdapter) WebAuthnCredentials() []gowebauthn.Credential {
	return nil
}
