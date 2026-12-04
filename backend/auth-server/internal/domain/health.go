package domain

import "context"

type HealthStatus struct {
	Status  string // "ok"
	Service string // "auth-server"
}

type ReadinessChecker interface {
	CheckReadiness(ctx context.Context) error
}

type HealthUseCase interface {
	Check(ctx context.Context) (HealthStatus, error)
}
