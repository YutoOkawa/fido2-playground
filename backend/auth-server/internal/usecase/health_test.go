package usecase_test

import (
	"context"
	"errors"
	"testing"

	"fido2-playground/backend/auth-server/internal/domain"
	"fido2-playground/backend/auth-server/internal/usecase"
)

type stubReadinessChecker struct {
	err error
}

func (s stubReadinessChecker) CheckReadiness(_ context.Context) error {
	return s.err
}

func TestHealthUseCase_Check_WhenReadinessSucceeds_ReturnsOKStatus(t *testing.T) {
	uc := usecase.NewHealthUseCase(stubReadinessChecker{err: nil})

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

func TestHealthUseCase_Check_WhenReadinessFails_PropagatesError(t *testing.T) {
	readinessErr := errors.New("[TEST] readiness check failed")
	uc := usecase.NewHealthUseCase(stubReadinessChecker{err: readinessErr})

	_, err := uc.Check(context.Background())
	if !errors.Is(err, readinessErr) {
		t.Fatalf("expected propagated error %v, got %v", readinessErr, err)
	}
}
