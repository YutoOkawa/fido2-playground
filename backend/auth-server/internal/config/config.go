package config

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

var ErrInvalidConfig = errors.New("invalid configuration")

// EnvLookup abstracts os.LookupEnv for deterministic unit testing without process-global mutation.
type EnvLookup func(key string) (string, bool)

type Config struct {
	AppPort               int
	DatabaseURL           string
	WebAuthnRPID          string
	WebAuthnRPDisplayName string
	WebAuthnRPOrigins     []string
	CookieSecure          bool
}

func Load(lookup EnvLookup) (Config, error) {
	rawPort, err := requireNonEmpty(lookup, "APP_PORT")
	if err != nil {
		return Config{}, err
	}
	appPort, err := strconv.Atoi(rawPort)
	if err != nil || appPort < 1 || appPort > 65535 {
		return Config{}, fmt.Errorf("%w: APP_PORT must be an integer between 1 and 65535", ErrInvalidConfig)
	}

	dbURL, err := requireNonEmpty(lookup, "DATABASE_URL")
	if err != nil {
		return Config{}, err
	}
	if !strings.HasPrefix(dbURL, "postgres://") && !strings.HasPrefix(dbURL, "postgresql://") {
		return Config{}, fmt.Errorf("%w: DATABASE_URL must start with postgres:// or postgresql://", ErrInvalidConfig)
	}

	rpID, err := requireNonEmpty(lookup, "WEBAUTHN_RP_ID")
	if err != nil {
		return Config{}, err
	}
	if strings.Contains(rpID, "://") || strings.Contains(rpID, ":") {
		return Config{}, fmt.Errorf("%w: WEBAUTHN_RP_ID must be a hostname without scheme or port", ErrInvalidConfig)
	}

	rpDisplayName, err := requireNonEmpty(lookup, "WEBAUTHN_RP_DISPLAY_NAME")
	if err != nil {
		return Config{}, err
	}

	rawOrigins, err := requireNonEmpty(lookup, "WEBAUTHN_RP_ORIGINS")
	if err != nil {
		return Config{}, err
	}
	originParts := strings.Split(rawOrigins, ",")
	origins := make([]string, 0, len(originParts))
	for _, part := range originParts {
		origin := strings.TrimSpace(part)
		if origin == "" {
			return Config{}, fmt.Errorf("%w: WEBAUTHN_RP_ORIGINS must not contain empty elements", ErrInvalidConfig)
		}
		if !strings.HasPrefix(origin, "http://") && !strings.HasPrefix(origin, "https://") {
			return Config{}, fmt.Errorf("%w: each WEBAUTHN_RP_ORIGINS entry must start with http:// or https://", ErrInvalidConfig)
		}
		origins = append(origins, origin)
	}

	rawCookieSecure, err := requireNonEmpty(lookup, "COOKIE_SECURE")
	if err != nil {
		return Config{}, err
	}
	var cookieSecure bool
	switch rawCookieSecure {
	case "true":
		cookieSecure = true
	case "false":
		cookieSecure = false
	default:
		return Config{}, fmt.Errorf("%w: COOKIE_SECURE must be \"true\" or \"false\"", ErrInvalidConfig)
	}

	return Config{
		AppPort:               appPort,
		DatabaseURL:           dbURL,
		WebAuthnRPID:          rpID,
		WebAuthnRPDisplayName: rpDisplayName,
		WebAuthnRPOrigins:     origins,
		CookieSecure:          cookieSecure,
	}, nil
}

func requireNonEmpty(lookup EnvLookup, key string) (string, error) {
	val, ok := lookup(key)
	if !ok {
		return "", fmt.Errorf("%w: %s is required", ErrInvalidConfig, key)
	}
	trimmed := strings.TrimSpace(val)
	if trimmed == "" {
		return "", fmt.Errorf("%w: %s must not be empty", ErrInvalidConfig, key)
	}
	return trimmed, nil
}
