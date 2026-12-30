package domain

import (
	"context"
	"uuid"
)

type ResidentKeyRequirement string

const (
	ResidentKeyRequired    ResidentKeyRequirement = "required"
	ResidentKeyPreferred   ResidentKeyRequirement = "preferred"
	ResidentKeyDiscouraged ResidentKeyRequirement = "discouraged"
)

type UserVerificationRequirement string

const (
	UserVerificationRequired    UserVerificationRequirement = "required"
	UserVerificationPreferred   UserVerificationRequirement = "preferred"
	UserVerificationDiscouraged UserVerificationRequirement = "discouraged"
)

type AuthenticatorAttachment string

const (
	AuthenticatorAttachmentUnspecified   AuthenticatorAttachment = "unspecified"
	AuthenticatorAttachmentPlatform      AuthenticatorAttachment = "platform"
	AuthenticatorAttachmentCrossPlatform AuthenticatorAttachment = "cross-platform"
)

type AttestationPreference string

const (
	AttestationNone       AttestationPreference = "none"
	AttestationIndirect   AttestationPreference = "indirect"
	AttestationDirect     AttestationPreference = "direct"
	AttestationEnterprise AttestationPreference = "enterprise"
)

type ClientDataTrace struct {
	Type        string
	Challenge   string
	Origin      string
	CrossOrigin bool
}

type AuthenticatorFlags struct {
	UP bool
	UV bool
	BE bool
	BS bool
	AT bool
	ED bool
}

type AuthenticatorDataTrace struct {
	RPIDHash  []byte
	Flags     AuthenticatorFlags
	SignCount uint32
	AAGUID    *uuid.UUID
}

type RegistrationCeremonyTrace struct {
	ClientData        *ClientDataTrace
	Flags             *AuthenticatorFlags
	RPIDHash          []byte
	SignCount         uint32
	AAGUID            *uuid.UUID
	AttestationFormat string
}

type RegistrationOptions struct {
	ResidentKey             ResidentKeyRequirement
	UserVerification        UserVerificationRequirement
	AuthenticatorAttachment AuthenticatorAttachment
	Attestation             AttestationPreference
}

type RegistrationBeginOutput struct {
	Challenge        string
	PublicKeyOptions []byte
	SessionData      []byte
}

type VerifiedRegistrationCredential struct {
	CredentialID    []byte
	PublicKey       []byte
	AttestationType string
	AAGUID          uuid.UUID
	SignCount       uint32
	Transports      []string
	BackupEligible  bool
	BackupState     bool
}

type RegistrationVerifyOutput struct {
	Credential    VerifiedRegistrationCredential
	CeremonyTrace RegistrationCeremonyTrace
}

// RegistrationProvider abstracts WebAuthn registration ceremony creation and attestation verification.
// On verification failure, VerifyRegistration returns an error wrapping ErrWebAuthnVerificationFailed
// and populates RegistrationVerifyOutput.CeremonyTrace (and Credential.CredentialID when parseable)
// so callers can record diagnostic audit events.
type RegistrationProvider interface {
	BeginRegistration(user User, existingCredentials []Credential, opts RegistrationOptions) (RegistrationBeginOutput, error)
	VerifyRegistration(user User, sessionData []byte, attestationPayload []byte) (RegistrationVerifyOutput, error)
}

type BeginRegistrationInput struct {
	Username                string
	DisplayName             string
	Nickname                string
	ResidentKey             ResidentKeyRequirement
	UserVerification        UserVerificationRequirement
	AuthenticatorAttachment AuthenticatorAttachment
	Attestation             AttestationPreference
}

type BeginRegistrationResult struct {
	ChallengeID      uuid.UUID
	PublicKeyOptions []byte
}

type FinishRegistrationInput struct {
	ChallengeID        uuid.UUID
	AttestationPayload []byte
}

type FinishRegistrationResult struct {
	User          User
	Credential    Credential
	CeremonyTrace RegistrationCeremonyTrace
}

type RegistrationUseCase interface {
	Begin(ctx context.Context, input BeginRegistrationInput) (BeginRegistrationResult, error)
	Finish(ctx context.Context, input FinishRegistrationInput) (FinishRegistrationResult, error)
}
