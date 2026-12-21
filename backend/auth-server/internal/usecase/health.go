package usecase

import (
	"context"

	"fido2-playground/backend/auth-server/internal/domain"
)

const authServerServiceName = "auth-server"

type healthUseCase struct {
	pinger domain.Pinger
}

func NewHealthUseCase(pinger domain.Pinger) domain.HealthUseCase {
	return &healthUseCase{pinger: pinger}
}

func (u *healthUseCase) Check(ctx context.Context) (domain.HealthStatus, error) {
	if err := u.pinger.Ping(ctx); err != nil {
		return domain.HealthStatus{}, err
	}
	return domain.HealthStatus{
		Status:  "ok",
		Service: authServerServiceName,
	}, nil
}
