package domain

import (
	"time"
	"uuid"
)

const (
	RoleUser  = "user"
	RoleAdmin = "admin"

	CeremonyTypeRegistration               = "registration"
	CeremonyTypeAuthenticationDiscoverable = "authentication_discoverable"
	CeremonyTypeAuthenticationUsernamed    = "authentication_usernamed"
	CeremonyTypeStepUp                     = "step_up"

	AuthEventTypeRegisterFinish = "register_finish"

	AuthEventStatusSuccess = "success"
	AuthEventStatusFailure = "failure"
)

type User struct {
	ID          uuid.UUID
	UserHandle  []byte
	Username    string
	DisplayName string
	Role        string
	CreatedAt   time.Time
}

type Credential struct {
	ID              uuid.UUID
	UserID          uuid.UUID
	CredentialID    []byte
	PublicKey       []byte
	AttestationType string
	AAGUID          uuid.UUID
	SignCount       uint32
	CloneWarning    bool
	Transports      []string
	BackupEligible  bool
	BackupState     bool
	IsDiscoverable  bool
	Nickname        string
	CreatedAt       time.Time
	LastUsedAt      *time.Time
}

type ChallengeSession struct {
	ID           uuid.UUID
	CeremonyType string
	UserID       *uuid.UUID
	Challenge    string
	SessionData  []byte
	ExpiresAt    time.Time
	CreatedAt    time.Time
}

type AuthEvent struct {
	ID             uuid.UUID
	EventType      string
	UserID         *uuid.UUID
	CredentialID   []byte
	Status         string
	ErrorMessage   *string
	CeremonyDetail []byte
	CreatedAt      time.Time
}

type Session struct {
	ID           uuid.UUID
	UserID       uuid.UUID
	CredentialID []byte
	AMR          []string
	ExpiresAt    time.Time
	CreatedAt    time.Time
}
