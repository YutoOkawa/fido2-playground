package postgres

import (
	"fmt"
	"math"
	"slices"
	"time"
	"uuid"

	"fido2-playground/backend/auth-server/internal/domain"
	"github.com/jackc/pgx/v5/pgtype"
)

type UserRow struct {
	ID          pgtype.UUID
	UserHandle  []byte
	Username    string
	DisplayName string
	Role        string
	CreatedAt   time.Time
}

type CredentialRow struct {
	ID              pgtype.UUID
	UserID          pgtype.UUID
	CredentialID    []byte
	PublicKey       []byte
	AttestationType string
	AAGUID          pgtype.UUID
	SignCount       int64
	CloneWarning    bool
	Transports      []string
	BackupEligible  bool
	BackupState     bool
	IsDiscoverable  bool
	Nickname        string
	CreatedAt       time.Time
	LastUsedAt      pgtype.Timestamptz
}

type ChallengeSessionRow struct {
	ID           pgtype.UUID
	CeremonyType string
	UserID       pgtype.UUID
	Challenge    string
	SessionData  []byte
	ExpiresAt    time.Time
	CreatedAt    time.Time
}

type AuthEventRow struct {
	ID             pgtype.UUID
	EventType      string
	UserID         pgtype.UUID
	CredentialID   []byte
	Status         string
	ErrorMessage   pgtype.Text
	CeremonyDetail []byte
	CreatedAt      time.Time
}

type SessionRow struct {
	ID           pgtype.UUID
	UserID       pgtype.UUID
	CredentialID []byte
	AMR          []string
	ExpiresAt    time.Time
	CreatedAt    time.Time
}

func ToUserDomain(row UserRow) (domain.User, error) {
	id, err := fromPGUUID(row.ID, "users.id")
	if err != nil {
		return domain.User{}, err
	}
	return domain.User{
		ID:          id,
		UserHandle:  cloneBytes(row.UserHandle),
		Username:    row.Username,
		DisplayName: row.DisplayName,
		Role:        row.Role,
		CreatedAt:   row.CreatedAt,
	}, nil
}

func FromUserDomain(u domain.User) UserRow {
	return UserRow{
		ID:          toPGUUID(u.ID),
		UserHandle:  cloneBytes(u.UserHandle),
		Username:    u.Username,
		DisplayName: u.DisplayName,
		Role:        u.Role,
		CreatedAt:   u.CreatedAt,
	}
}

func ToCredentialDomain(row CredentialRow) (domain.Credential, error) {
	id, err := fromPGUUID(row.ID, "webauthn_credentials.id")
	if err != nil {
		return domain.Credential{}, err
	}
	userID, err := fromPGUUID(row.UserID, "webauthn_credentials.user_id")
	if err != nil {
		return domain.Credential{}, err
	}
	aaguid, err := fromPGUUID(row.AAGUID, "webauthn_credentials.aaguid")
	if err != nil {
		return domain.Credential{}, err
	}
	if row.SignCount < 0 || row.SignCount > math.MaxUint32 {
		return domain.Credential{}, fmt.Errorf("%w: sign_count %d out of uint32 range", domain.ErrInvalidInput, row.SignCount)
	}

	var lastUsedAt *time.Time
	if row.LastUsedAt.Valid {
		t := row.LastUsedAt.Time
		lastUsedAt = &t
	}

	return domain.Credential{
		ID:              id,
		UserID:          userID,
		CredentialID:    cloneBytes(row.CredentialID),
		PublicKey:       cloneBytes(row.PublicKey),
		AttestationType: row.AttestationType,
		AAGUID:          aaguid,
		SignCount:       uint32(row.SignCount),
		CloneWarning:    row.CloneWarning,
		Transports:      nonNilStrings(row.Transports),
		BackupEligible:  row.BackupEligible,
		BackupState:     row.BackupState,
		IsDiscoverable:  row.IsDiscoverable,
		Nickname:        row.Nickname,
		CreatedAt:       row.CreatedAt,
		LastUsedAt:      lastUsedAt,
	}, nil
}

func FromCredentialDomain(c domain.Credential) CredentialRow {
	var lastUsedAt pgtype.Timestamptz
	if c.LastUsedAt != nil {
		lastUsedAt = pgtype.Timestamptz{
			Time:  *c.LastUsedAt,
			Valid: true,
		}
	}

	return CredentialRow{
		ID:              toPGUUID(c.ID),
		UserID:          toPGUUID(c.UserID),
		CredentialID:    cloneBytes(c.CredentialID),
		PublicKey:       cloneBytes(c.PublicKey),
		AttestationType: c.AttestationType,
		AAGUID:          toPGUUID(c.AAGUID),
		SignCount:       int64(c.SignCount),
		CloneWarning:    c.CloneWarning,
		Transports:      nonNilStrings(c.Transports),
		BackupEligible:  c.BackupEligible,
		BackupState:     c.BackupState,
		IsDiscoverable:  c.IsDiscoverable,
		Nickname:        c.Nickname,
		CreatedAt:       c.CreatedAt,
		LastUsedAt:      lastUsedAt,
	}
}

func ToChallengeSessionDomain(row ChallengeSessionRow) (domain.ChallengeSession, error) {
	id, err := fromPGUUID(row.ID, "webauthn_challenges.id")
	if err != nil {
		return domain.ChallengeSession{}, err
	}
	return domain.ChallengeSession{
		ID:           id,
		CeremonyType: row.CeremonyType,
		UserID:       fromOptionalPGUUID(row.UserID),
		Challenge:    row.Challenge,
		SessionData:  cloneBytes(row.SessionData),
		ExpiresAt:    row.ExpiresAt,
		CreatedAt:    row.CreatedAt,
	}, nil
}

func FromChallengeSessionDomain(ch domain.ChallengeSession) ChallengeSessionRow {
	return ChallengeSessionRow{
		ID:           toPGUUID(ch.ID),
		CeremonyType: ch.CeremonyType,
		UserID:       toOptionalPGUUID(ch.UserID),
		Challenge:    ch.Challenge,
		SessionData:  cloneBytes(ch.SessionData),
		ExpiresAt:    ch.ExpiresAt,
		CreatedAt:    ch.CreatedAt,
	}
}

func ToAuthEventDomain(row AuthEventRow) (domain.AuthEvent, error) {
	id, err := fromPGUUID(row.ID, "auth_events.id")
	if err != nil {
		return domain.AuthEvent{}, err
	}

	var errMsg *string
	if row.ErrorMessage.Valid {
		msg := row.ErrorMessage.String
		errMsg = &msg
	}

	return domain.AuthEvent{
		ID:             id,
		EventType:      row.EventType,
		UserID:         fromOptionalPGUUID(row.UserID),
		CredentialID:   cloneBytes(row.CredentialID),
		Status:         row.Status,
		ErrorMessage:   errMsg,
		CeremonyDetail: cloneBytes(row.CeremonyDetail),
		CreatedAt:      row.CreatedAt,
	}, nil
}

func FromAuthEventDomain(ev domain.AuthEvent) AuthEventRow {
	var errMsg pgtype.Text
	if ev.ErrorMessage != nil {
		errMsg = pgtype.Text{
			String: *ev.ErrorMessage,
			Valid:  true,
		}
	}

	return AuthEventRow{
		ID:             toPGUUID(ev.ID),
		EventType:      ev.EventType,
		UserID:         toOptionalPGUUID(ev.UserID),
		CredentialID:   cloneBytes(ev.CredentialID),
		Status:         ev.Status,
		ErrorMessage:   errMsg,
		CeremonyDetail: cloneBytes(ev.CeremonyDetail),
		CreatedAt:      ev.CreatedAt,
	}
}

func ToSessionDomain(row SessionRow) (domain.Session, error) {
	id, err := fromPGUUID(row.ID, "sessions.id")
	if err != nil {
		return domain.Session{}, err
	}
	userID, err := fromPGUUID(row.UserID, "sessions.user_id")
	if err != nil {
		return domain.Session{}, err
	}

	return domain.Session{
		ID:           id,
		UserID:       userID,
		CredentialID: cloneBytes(row.CredentialID),
		AMR:          nonNilStrings(row.AMR),
		ExpiresAt:    row.ExpiresAt,
		CreatedAt:    row.CreatedAt,
	}, nil
}

func FromSessionDomain(s domain.Session) SessionRow {
	return SessionRow{
		ID:           toPGUUID(s.ID),
		UserID:       toPGUUID(s.UserID),
		CredentialID: cloneBytes(s.CredentialID),
		AMR:          nonNilStrings(s.AMR),
		ExpiresAt:    s.ExpiresAt,
		CreatedAt:    s.CreatedAt,
	}
}

func toPGUUID(id uuid.UUID) pgtype.UUID {
	return pgtype.UUID{
		Bytes: [16]byte(id),
		Valid: true,
	}
}

func toOptionalPGUUID(id *uuid.UUID) pgtype.UUID {
	if id == nil {
		return pgtype.UUID{}
	}
	return toPGUUID(*id)
}

func fromPGUUID(u pgtype.UUID, field string) (uuid.UUID, error) {
	if !u.Valid {
		return uuid.Nil(), fmt.Errorf("%w: %s is null", domain.ErrInvalidInput, field)
	}
	return uuid.UUID(u.Bytes), nil
}

func fromOptionalPGUUID(u pgtype.UUID) *uuid.UUID {
	if !u.Valid {
		return nil
	}
	v := uuid.UUID(u.Bytes)
	return &v
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return slices.Clone(s)
}

func cloneBytes(b []byte) []byte {
	if b == nil {
		return nil
	}
	return slices.Clone(b)
}
