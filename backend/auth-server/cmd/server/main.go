package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"fido2-playground/backend/auth-server/internal/config"
	"fido2-playground/backend/auth-server/internal/infrastructure/postgres"
	presentationhttp "fido2-playground/backend/auth-server/internal/presentation/http"
	"fido2-playground/backend/auth-server/internal/usecase"
	"fido2-playground/backend/auth-server/migrations"
)

const (
	startupTimeout    = 10 * time.Second
	readHeaderTimeout = 5 * time.Second
	shutdownTimeout   = 10 * time.Second
)

func main() {
	logger := log.New(os.Stderr, "[auth-server] ", log.LstdFlags)
	if err := run(logger); err != nil {
		logger.Printf("%v", err)
		os.Exit(1)
	}
}

func run(logger *log.Logger) error {
	cfg, err := config.Load(os.LookupEnv)
	if err != nil {
		return fmt.Errorf("configuration error: %w", err)
	}

	startupCtx, cancelStartup := context.WithTimeout(context.Background(), startupTimeout)
	defer cancelStartup()

	pool, err := postgres.OpenPool(startupCtx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("database connection error: %w", err)
	}
	defer pool.Close()

	if err := postgres.Migrate(startupCtx, pool, migrations.Files); err != nil {
		return fmt.Errorf("database migration error: %w", err)
	}
	cancelStartup()

	healthUseCase := usecase.NewHealthUseCase(pool)
	router := presentationhttp.NewRouter(presentationhttp.RouterDeps{
		HealthUseCase: healthUseCase,
	})

	server := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.AppPort),
		Handler:           router,
		ReadHeaderTimeout: readHeaderTimeout,
	}

	sigCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	serveErrCh := make(chan error, 1)
	go func() {
		logger.Printf("listening on %s", server.Addr)
		if serveErr := server.ListenAndServe(); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			serveErrCh <- serveErr
			return
		}
		serveErrCh <- nil
	}()

	select {
	case serveErr := <-serveErrCh:
		if serveErr != nil {
			return fmt.Errorf("http server failed: %w", serveErr)
		}
	case <-sigCtx.Done():
		logger.Printf("shutting down gracefully")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if shutdownErr := server.Shutdown(shutdownCtx); shutdownErr != nil {
			return fmt.Errorf("graceful shutdown error: %w", shutdownErr)
		}
		if serveErr := <-serveErrCh; serveErr != nil {
			return fmt.Errorf("http server error after shutdown: %w", serveErr)
		}
	}

	return nil
}
