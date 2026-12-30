package domain

import "errors"

var (
	ErrNotFound                   = errors.New("resource not found")
	ErrAlreadyExists              = errors.New("resource already exists")
	ErrChallengeNotFoundOrExpired = errors.New("challenge not found or expired")
	ErrInvalidInput               = errors.New("invalid input")
	ErrWebAuthnVerificationFailed = errors.New("webauthn verification failed")
)
