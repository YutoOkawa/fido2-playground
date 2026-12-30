package domain

import (
	"context"
	"time"
	"uuid"
)

type UserRepository interface {
	Create(ctx context.Context, user *User) error
	FindByID(ctx context.Context, id uuid.UUID) (*User, error)
	FindByUsername(ctx context.Context, username string) (*User, error)
	FindByUserHandle(ctx context.Context, userHandle []byte) (*User, error)
	ListAll(ctx context.Context) ([]User, error)
}

type CredentialRepository interface {
	Create(ctx context.Context, cred *Credential) error
	FindByCredentialID(ctx context.Context, credentialID []byte) (*Credential, error)
	ListByUserID(ctx context.Context, userID uuid.UUID) ([]Credential, error)
	ListAll(ctx context.Context) ([]Credential, error)
	UpdateUsage(ctx context.Context, credentialID []byte, signCount uint32, cloneWarning bool, backupState bool, usedAt time.Time) error
	UpdateNickname(ctx context.Context, id uuid.UUID, nickname string) error
	Delete(ctx context.Context, id uuid.UUID) error
}

type ChallengeRepository interface {
	Create(ctx context.Context, ch *ChallengeSession) error
	ConsumeByID(ctx context.Context, id uuid.UUID, now time.Time) (*ChallengeSession, error)
	ListActive(ctx context.Context, now time.Time) ([]ChallengeSession, error)
	DeleteExpired(ctx context.Context, now time.Time) error
}

type AuthEventRepository interface {
	Record(ctx context.Context, ev *AuthEvent) error
	ListRecent(ctx context.Context, limit int) ([]AuthEvent, error)
}

type SessionRepository interface {
	Create(ctx context.Context, s *Session) error
	FindValidByID(ctx context.Context, id uuid.UUID, now time.Time) (*Session, error)
	ListActive(ctx context.Context, now time.Time) ([]Session, error)
	Delete(ctx context.Context, id uuid.UUID) error
}
