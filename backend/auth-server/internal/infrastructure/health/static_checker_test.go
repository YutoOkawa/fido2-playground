package health_test

import (
	"context"
	"testing"

	"fido2-playground/backend/auth-server/internal/infrastructure/health"
)

func TestStaticReadinessChecker_CheckReadiness_ReturnsNil(t *testing.T) {
	checker := health.NewStaticReadinessChecker()

	if err := checker.CheckReadiness(context.Background()); err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
}
