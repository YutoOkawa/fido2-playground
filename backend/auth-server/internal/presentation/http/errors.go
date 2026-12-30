package http

import (
	"errors"
	"net/http"

	"fido2-playground/backend/auth-server/internal/domain"
)

// MapErrorToHTTP maps domain sentinel errors to HTTP status codes and common error response DTOs.
func MapErrorToHTTP(err error) (int, ErrorResponseDTO) {
	switch {
	case errors.Is(err, domain.ErrInvalidInput):
		return http.StatusBadRequest, ErrorResponseDTO{
			Error: ErrorDetailDTO{
				Code:    "invalid_request",
				Message: "Invalid registration request",
			},
		}
	case errors.Is(err, domain.ErrChallengeNotFoundOrExpired):
		return http.StatusBadRequest, ErrorResponseDTO{
			Error: ErrorDetailDTO{
				Code:    "invalid_or_expired_challenge",
				Message: "Challenge session not found or expired",
			},
		}
	case errors.Is(err, domain.ErrWebAuthnVerificationFailed):
		return http.StatusBadRequest, ErrorResponseDTO{
			Error: ErrorDetailDTO{
				Code:    "webauthn_verification_failed",
				Message: "WebAuthn verification failed",
			},
		}
	case errors.Is(err, domain.ErrAlreadyExists):
		return http.StatusConflict, ErrorResponseDTO{
			Error: ErrorDetailDTO{
				Code:    "credential_already_exists",
				Message: "Credential already exists",
			},
		}
	default:
		return http.StatusInternalServerError, ErrorResponseDTO{
			Error: ErrorDetailDTO{
				Code:    "internal_error",
				Message: "Internal server error",
			},
		}
	}
}
