package http

import (
	"encoding/json"
	"net/http"

	"fido2-playground/backend/auth-server/internal/domain"
)

const jsonContentType = "application/json; charset=utf-8"

type HealthResponseDTO struct {
	Status  string `json:"status"`
	Service string `json:"service"`
}

type ErrorResponseDTO struct {
	Error ErrorDetailDTO `json:"error"`
}

type ErrorDetailDTO struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// ToHealthResponseDTO is a pure mapping function from domain model to HTTP DTO.
func ToHealthResponseDTO(status domain.HealthStatus) HealthResponseDTO {
	return HealthResponseDTO{
		Status:  status.Status,
		Service: status.Service,
	}
}

type RouterDeps struct {
	HealthUseCase       domain.HealthUseCase
	RegistrationUseCase domain.RegistrationUseCase
}

func NewRouter(deps RouterDeps) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		status, err := deps.HealthUseCase.Check(r.Context())
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, ErrorResponseDTO{
				Error: ErrorDetailDTO{
					Code:    "service_unavailable",
					Message: "Service health check failed",
				},
			})
			return
		}

		writeJSON(w, http.StatusOK, ToHealthResponseDTO(status))
	})

	regHandler := newRegistrationHandler(deps.RegistrationUseCase)
	mux.HandleFunc("POST /api/auth/register/begin", regHandler.handleBegin)
	mux.HandleFunc("POST /api/auth/register/finish", regHandler.handleFinish)

	return mux
}

func writeJSON(w http.ResponseWriter, statusCode int, payload any) {
	body, err := json.Marshal(payload)
	if err != nil {
		w.Header().Set("Content-Type", jsonContentType)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", jsonContentType)
	w.WriteHeader(statusCode)
	_, _ = w.Write(body)
}
