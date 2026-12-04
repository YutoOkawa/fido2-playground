package usecase

import (
	"context"

	"fido2-playground/backend/auth-server/internal/domain"
)

const authServerServiceName = "auth-server"

type healthUseCase struct {
	checker domain.ReadinessChecker
}

func NewHealthUseCase(checker domain.ReadinessChecker) domain.HealthUseCase {
	return &healthUseCase{checker: checker}
}

func (u *healthUseCase) Check(ctx context.Context) (domain.HealthStatus, error) {
	if err := u.checker.CheckReadiness(ctx); err != nil {
		return domain.HealthStatus{}, err
	}
	return domain.HealthStatus{
		Status:  "ok",
		Service: authServerServiceName,
	}, nil
}
