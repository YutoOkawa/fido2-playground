package health

import (
	"context"

	"fido2-playground/backend/auth-server/internal/domain"
)

type staticReadinessChecker struct{}

// NewStaticReadinessChecker provides the initial ReadinessChecker before PostgreSQL pool wiring.
func NewStaticReadinessChecker() domain.ReadinessChecker {
	return staticReadinessChecker{}
}

func (staticReadinessChecker) CheckReadiness(_ context.Context) error {
	return nil
}
