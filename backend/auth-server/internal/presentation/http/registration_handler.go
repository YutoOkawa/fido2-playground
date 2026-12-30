package http

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"fido2-playground/backend/auth-server/internal/domain"
)

const maxRegistrationRequestBytes = 1 << 20

type registrationHandler struct {
	useCase domain.RegistrationUseCase
}

func newRegistrationHandler(useCase domain.RegistrationUseCase) *registrationHandler {
	return &registrationHandler{useCase: useCase}
}

func (h *registrationHandler) handleBegin(w http.ResponseWriter, r *http.Request) {
	var dto BeginRegistrationRequestDTO
	if err := decodeStrictJSON(w, r, &dto); err != nil {
		writeDomainError(w, err)
		return
	}

	result, err := h.useCase.Begin(r.Context(), ToBeginRegistrationInput(dto))
	if err != nil {
		writeDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, ToBeginRegistrationResponseDTO(result))
}

func (h *registrationHandler) handleFinish(w http.ResponseWriter, r *http.Request) {
	var dto FinishRegistrationRequestDTO
	if err := decodeStrictJSON(w, r, &dto); err != nil {
		writeDomainError(w, err)
		return
	}

	input, err := ToFinishRegistrationInput(dto)
	if err != nil {
		writeDomainError(w, err)
		return
	}

	result, err := h.useCase.Finish(r.Context(), input)
	if err != nil {
		writeDomainError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, ToFinishRegistrationResponseDTO(result))
}

func decodeStrictJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	if r.Body == nil {
		return fmt.Errorf("%w: request body is required", domain.ErrInvalidInput)
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRegistrationRequestBytes)

	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("%w: malformed JSON body", domain.ErrInvalidInput)
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: unexpected trailing data after JSON body", domain.ErrInvalidInput)
	}
	return nil
}

func writeDomainError(w http.ResponseWriter, err error) {
	statusCode, payload := MapErrorToHTTP(err)
	writeJSON(w, statusCode, payload)
}
