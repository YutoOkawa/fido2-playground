package domain

import "context"

type HealthStatus struct {
	Status  string // "ok"
	Service string // "auth-server"
}

// Pinger represents an external dependency whose reachability can be probed via Ping.
type Pinger interface {
	Ping(ctx context.Context) error
}

type HealthUseCase interface {
	Check(ctx context.Context) (HealthStatus, error)
}
