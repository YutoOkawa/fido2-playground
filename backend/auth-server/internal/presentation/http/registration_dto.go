package http

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"time"
	"uuid"

	"fido2-playground/backend/auth-server/internal/domain"
)

type BeginRegistrationRequestDTO struct {
	Username                string `json:"username"`
	DisplayName             string `json:"displayName"`
	Nickname                string `json:"nickname"`
	ResidentKey             string `json:"residentKey"`
	UserVerification        string `json:"userVerification"`
	AuthenticatorAttachment string `json:"authenticatorAttachment"`
	Attestation             string `json:"attestation"`
}

type BeginRegistrationResponseDTO struct {
	ChallengeID string          `json:"challengeId"`
	PublicKey   json.RawMessage `json:"publicKey"`
}

type FinishRegistrationRequestDTO struct {
	ChallengeID string          `json:"challengeId"`
	Credential  json.RawMessage `json:"credential"`
}

type RegisteredUserDTO struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	UserHandle  string `json:"userHandle"`
	Role        string `json:"role"`
}

type RegisteredCredentialDTO struct {
	ID              string   `json:"id"`
	CredentialID    string   `json:"credentialId"`
	AttestationType string   `json:"attestationType"`
	AAGUID          string   `json:"aaguid"`
	SignCount       uint32   `json:"signCount"`
	Transports      []string `json:"transports"`
	BackupEligible  bool     `json:"backupEligible"`
	BackupState     bool     `json:"backupState"`
	IsDiscoverable  bool     `json:"isDiscoverable"`
	Nickname        string   `json:"nickname"`
	CreatedAt       string   `json:"createdAt"`
}

type ClientDataTraceDTO struct {
	Type        string `json:"type"`
	Challenge   string `json:"challenge"`
	Origin      string `json:"origin"`
	CrossOrigin bool   `json:"crossOrigin"`
}

type AuthenticatorFlagsDTO struct {
	UP bool `json:"up"`
	UV bool `json:"uv"`
	BE bool `json:"be"`
	BS bool `json:"bs"`
	AT bool `json:"at"`
	ED bool `json:"ed"`
}

type RegistrationCeremonyTraceDTO struct {
	ClientData        *ClientDataTraceDTO    `json:"clientData,omitempty"`
	Flags             *AuthenticatorFlagsDTO `json:"flags,omitempty"`
	RPIDHash          string                 `json:"rpIdHash,omitempty"`
	SignCount         uint32                 `json:"signCount"`
	AAGUID            string                 `json:"aaguid,omitempty"`
	AttestationFormat string                 `json:"attestationFormat,omitempty"`
}

type FinishRegistrationResponseDTO struct {
	User          RegisteredUserDTO            `json:"user"`
	Credential    RegisteredCredentialDTO      `json:"credential"`
	CeremonyTrace RegistrationCeremonyTraceDTO `json:"ceremonyTrace"`
}

func ToBeginRegistrationInput(dto BeginRegistrationRequestDTO) domain.BeginRegistrationInput {
	return domain.BeginRegistrationInput{
		Username:                dto.Username,
		DisplayName:             dto.DisplayName,
		Nickname:                dto.Nickname,
		ResidentKey:             domain.ResidentKeyRequirement(dto.ResidentKey),
		UserVerification:        domain.UserVerificationRequirement(dto.UserVerification),
		AuthenticatorAttachment: domain.AuthenticatorAttachment(dto.AuthenticatorAttachment),
		Attestation:             domain.AttestationPreference(dto.Attestation),
	}
}

func ToFinishRegistrationInput(dto FinishRegistrationRequestDTO) (domain.FinishRegistrationInput, error) {
	challengeID, err := uuid.Parse(dto.ChallengeID)
	if err != nil || challengeID == uuid.Nil() {
		return domain.FinishRegistrationInput{}, fmt.Errorf("%w: challengeId must be a valid UUID", domain.ErrInvalidInput)
	}

	trimmedCred := bytes.TrimSpace(dto.Credential)
	if len(trimmedCred) == 0 || trimmedCred[0] != '{' {
		return domain.FinishRegistrationInput{}, fmt.Errorf("%w: credential must be a JSON object", domain.ErrInvalidInput)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmedCred, &obj); err != nil {
		return domain.FinishRegistrationInput{}, fmt.Errorf("%w: credential must be a valid JSON object", domain.ErrInvalidInput)
	}

	return domain.FinishRegistrationInput{
		ChallengeID:        challengeID,
		AttestationPayload: slices.Clone(trimmedCred),
	}, nil
}

func ToBeginRegistrationResponseDTO(result domain.BeginRegistrationResult) BeginRegistrationResponseDTO {
	return BeginRegistrationResponseDTO{
		ChallengeID: result.ChallengeID.String(),
		PublicKey:   json.RawMessage(slices.Clone(result.PublicKeyOptions)),
	}
}

func ToFinishRegistrationResponseDTO(result domain.FinishRegistrationResult) FinishRegistrationResponseDTO {
	transports := result.Credential.Transports
	if transports == nil {
		transports = []string{}
	} else {
		transports = slices.Clone(transports)
	}

	trace := RegistrationCeremonyTraceDTO{
		SignCount:         result.CeremonyTrace.SignCount,
		AttestationFormat: result.CeremonyTrace.AttestationFormat,
	}
	if result.CeremonyTrace.ClientData != nil {
		trace.ClientData = &ClientDataTraceDTO{
			Type:        result.CeremonyTrace.ClientData.Type,
			Challenge:   result.CeremonyTrace.ClientData.Challenge,
			Origin:      result.CeremonyTrace.ClientData.Origin,
			CrossOrigin: result.CeremonyTrace.ClientData.CrossOrigin,
		}
	}
	if result.CeremonyTrace.Flags != nil {
		trace.Flags = &AuthenticatorFlagsDTO{
			UP: result.CeremonyTrace.Flags.UP,
			UV: result.CeremonyTrace.Flags.UV,
			BE: result.CeremonyTrace.Flags.BE,
			BS: result.CeremonyTrace.Flags.BS,
			AT: result.CeremonyTrace.Flags.AT,
			ED: result.CeremonyTrace.Flags.ED,
		}
	}
	if len(result.CeremonyTrace.RPIDHash) > 0 {
		trace.RPIDHash = base64.RawURLEncoding.EncodeToString(result.CeremonyTrace.RPIDHash)
	}
	if result.CeremonyTrace.AAGUID != nil {
		trace.AAGUID = result.CeremonyTrace.AAGUID.String()
	}

	return FinishRegistrationResponseDTO{
		User: RegisteredUserDTO{
			ID:          result.User.ID.String(),
			Username:    result.User.Username,
			DisplayName: result.User.DisplayName,
			UserHandle:  base64.RawURLEncoding.EncodeToString(result.User.UserHandle),
			Role:        result.User.Role,
		},
		Credential: RegisteredCredentialDTO{
			ID:              result.Credential.ID.String(),
			CredentialID:    base64.RawURLEncoding.EncodeToString(result.Credential.CredentialID),
			AttestationType: result.Credential.AttestationType,
			AAGUID:          result.Credential.AAGUID.String(),
			SignCount:       result.Credential.SignCount,
			Transports:      transports,
			BackupEligible:  result.Credential.BackupEligible,
			BackupState:     result.Credential.BackupState,
			IsDiscoverable:  result.Credential.IsDiscoverable,
			Nickname:        result.Credential.Nickname,
			CreatedAt:       result.Credential.CreatedAt.UTC().Format(time.RFC3339),
		},
		CeremonyTrace: trace,
	}
}
