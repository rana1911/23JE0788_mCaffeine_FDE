// Package config loads application configuration from environment variables.
// Load fails fast with a single error listing every problem, and never
// includes secret values in its messages.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// MinJWTSecretLen is the minimum accepted length of JWT_SECRET (HS256 key).
const MinJWTSecretLen = 32

type Config struct {
	Port               int
	DatabaseURL        string
	JWTSecret          string
	SupabaseURL        string
	SupabaseServiceKey string
	LogLevel           slog.Level
}

// Load reads configuration using os.Getenv.
func Load() (Config, error) { return LoadFrom(os.Getenv) }

// LoadFrom reads configuration using the given lookup function (for tests).
func LoadFrom(getenv func(string) string) (Config, error) {
	var cfg Config
	var errs []error

	get := func(key string) string { return strings.TrimSpace(getenv(key)) }
	required := func(key string) string {
		v := get(key)
		if v == "" {
			errs = append(errs, fmt.Errorf("%s is required", key))
		}
		return v
	}

	// PORT is optional (Render injects it); default 8080.
	cfg.Port = 8080
	if p := get("PORT"); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			errs = append(errs, errors.New("PORT must be an integer between 1 and 65535"))
		} else {
			cfg.Port = n
		}
	}

	cfg.DatabaseURL = required("DATABASE_URL")
	if cfg.DatabaseURL != "" {
		if err := checkDatabaseURL(cfg.DatabaseURL); err != nil {
			errs = append(errs, err)
		}
	}

	cfg.JWTSecret = required("JWT_SECRET")
	if cfg.JWTSecret != "" && len(cfg.JWTSecret) < MinJWTSecretLen {
		errs = append(errs, fmt.Errorf("JWT_SECRET must be at least %d characters", MinJWTSecretLen))
	}

	cfg.SupabaseURL = strings.TrimRight(required("SUPABASE_URL"), "/")
	if cfg.SupabaseURL != "" {
		if u, err := url.Parse(cfg.SupabaseURL); err != nil || u.Scheme != "https" || u.Host == "" {
			errs = append(errs, errors.New("SUPABASE_URL must be an https:// URL"))
		}
	}

	cfg.SupabaseServiceKey = required("SUPABASE_SERVICE_KEY")

	cfg.LogLevel = slog.LevelInfo
	if lv := get("LOG_LEVEL"); lv != "" {
		if err := cfg.LogLevel.UnmarshalText([]byte(lv)); err != nil {
			errs = append(errs, errors.New("LOG_LEVEL must be one of debug, info, warn, error"))
		}
	}

	if len(errs) > 0 {
		return Config{}, fmt.Errorf("invalid configuration: %w", errors.Join(errs...))
	}
	return cfg, nil
}

// LoadDatabaseURL reads only DATABASE_URL, for the migrate and seed commands.
func LoadDatabaseURL(getenv func(string) string) (string, error) {
	v := strings.TrimSpace(getenv("DATABASE_URL"))
	if v == "" {
		return "", errors.New("invalid configuration: DATABASE_URL is required")
	}
	if err := checkDatabaseURL(v); err != nil {
		return "", fmt.Errorf("invalid configuration: %w", err)
	}
	return v, nil
}

func checkDatabaseURL(v string) error {
	if u, err := url.Parse(v); err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Host == "" {
		return errors.New("DATABASE_URL must be a postgres:// or postgresql:// URL")
	}
	return nil
}
