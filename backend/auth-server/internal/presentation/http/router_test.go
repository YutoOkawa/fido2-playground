package http_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"fido2-playground/backend/auth-server/internal/domain"
	presentationhttp "fido2-playground/backend/auth-server/internal/presentation/http"
)

type stubHealthUseCase struct {
	status domain.HealthStatus
	err    error
}

func (s stubHealthUseCase) Check(_ context.Context) (domain.HealthStatus, error) {
	return s.status, s.err
}

func TestToHealthResponseDTO_MapsDomainModelToDTO(t *testing.T) {
	input := domain.HealthStatus{
		Status:  "ok",
		Service: "auth-server",
	}

	dto := presentationhttp.ToHealthResponseDTO(input)

	expected := presentationhttp.HealthResponseDTO{
		Status:  "ok",
		Service: "auth-server",
	}
	if dto != expected {
		t.Fatalf("expected %+v, got %+v", expected, dto)
	}
}

func TestNewRouter_GetHealthz_WhenHealthy_Returns200AndStatusJSON(t *testing.T) {
	router := presentationhttp.NewRouter(presentationhttp.RouterDeps{
		HealthUseCase: stubHealthUseCase{
			status: domain.HealthStatus{
				Status:  "ok",
				Service: "auth-server",
			},
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Fatalf("expected Content-Type application/json; charset=utf-8, got %q", got)
	}
	expectedBody := `{"status":"ok","service":"auth-server"}`
	if got := rec.Body.String(); got != expectedBody {
		t.Fatalf("expected body %s, got %s", expectedBody, got)
	}
}

func TestNewRouter_GetHealthz_WhenUnhealthy_Returns503AndErrorJSON(t *testing.T) {
	router := presentationhttp.NewRouter(presentationhttp.RouterDeps{
		HealthUseCase: stubHealthUseCase{
			err: errors.New("[TEST] readiness failure"),
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected status 503, got %d", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Fatalf("expected Content-Type application/json; charset=utf-8, got %q", got)
	}
	expectedBody := `{"error":{"code":"service_unavailable","message":"Service readiness check failed"}}`
	if got := rec.Body.String(); got != expectedBody {
		t.Fatalf("expected body %s, got %s", expectedBody, got)
	}
}
