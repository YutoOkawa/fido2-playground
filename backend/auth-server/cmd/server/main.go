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
	presentationhttp "fido2-playground/backend/auth-server/internal/presentation/http"
	"fido2-playground/backend/auth-server/internal/usecase"
)

const (
	readHeaderTimeout = 5 * time.Second
	shutdownTimeout   = 10 * time.Second
)

// temporaryPinger satisfies domain.Pinger until PostgreSQL pool injection is wired.
type temporaryPinger struct{}

func (temporaryPinger) Ping(_ context.Context) error {
	return nil
}

func main() {
	logger := log.New(os.Stderr, "[auth-server] ", log.LstdFlags)

	cfg, err := config.Load(os.LookupEnv)
	if err != nil {
		logger.Printf("configuration error: %v", err)
		os.Exit(1)
	}

	healthUseCase := usecase.NewHealthUseCase(temporaryPinger{})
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
			logger.Printf("http server failed: %v", serveErr)
			os.Exit(1)
		}
	case <-sigCtx.Done():
		logger.Printf("shutting down gracefully")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if shutdownErr := server.Shutdown(shutdownCtx); shutdownErr != nil {
			logger.Printf("graceful shutdown error: %v", shutdownErr)
			os.Exit(1)
		}
		if serveErr := <-serveErrCh; serveErr != nil {
			logger.Printf("http server error after shutdown: %v", serveErr)
			os.Exit(1)
		}
	}
}
