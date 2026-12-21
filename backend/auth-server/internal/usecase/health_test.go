package usecase_test

import (
	"context"
	"errors"
	"testing"

	"fido2-playground/backend/auth-server/internal/domain"
	"fido2-playground/backend/auth-server/internal/usecase"
)

type stubPinger struct {
	err error
}

func (s stubPinger) Ping(_ context.Context) error {
	return s.err
}

func TestHealthUseCase_Check_WhenPingSucceeds_ReturnsOKStatus(t *testing.T) {
	uc := usecase.NewHealthUseCase(stubPinger{err: nil})

	status, err := uc.Check(context.Background())
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}

	expected := domain.HealthStatus{
		Status:  "ok",
		Service: "auth-server",
	}
	if status != expected {
		t.Fatalf("expected %+v, got %+v", expected, status)
	}
}

func TestHealthUseCase_Check_WhenPingFails_PropagatesError(t *testing.T) {
	pingErr := errors.New("[TEST] ping failed")
	uc := usecase.NewHealthUseCase(stubPinger{err: pingErr})

	_, err := uc.Check(context.Background())
	if !errors.Is(err, pingErr) {
		t.Fatalf("expected propagated error %v, got %v", pingErr, err)
	}
}
