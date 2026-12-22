package config

import (
	"errors"
	"os"
	"strconv"
	"strings"
)

const (
	defaultMaxUploadMB = 25
	maxAllowedUploadMB = 512
)

type Config struct {
	Address        string
	DatabasePath   string
	UploadsDir     string
	MaxUploadBytes int64
	CookieSecure   bool
	AllowSignup    bool
}

func Load() (Config, error) {
	cookieSecure := false
	if raw := valueOrDefault("COOKIE_SECURE", ""); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			return Config{}, errors.New("COOKIE_SECURE must be a boolean")
		}
		cookieSecure = parsed
	}

	allowSignup := true
	if raw := valueOrDefault("ALLOW_SIGNUP", ""); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			return Config{}, errors.New("ALLOW_SIGNUP must be a boolean")
		}
		allowSignup = parsed
	}

	maxUploadMB := defaultMaxUploadMB
	if raw := valueOrDefault("MAX_UPLOAD_MB", ""); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > maxAllowedUploadMB {
			return Config{}, errors.New("MAX_UPLOAD_MB must be an integer between 1 and 512")
		}
		maxUploadMB = parsed
	}

	cfg := Config{
		Address:        valueOrDefault("APP_ADDRESS", ":8080"),
		DatabasePath:   valueOrDefault("DATABASE_PATH", "./kibinotes.db"),
		UploadsDir:     valueOrDefault("UPLOADS_DIR", "./uploads"),
		MaxUploadBytes: int64(maxUploadMB) * 1024 * 1024,
		CookieSecure:   cookieSecure,
		AllowSignup:    allowSignup,
	}
	if cfg.Address == "" {
		return Config{}, errors.New("APP_ADDRESS cannot be empty")
	}
	if cfg.DatabasePath == "" {
		return Config{}, errors.New("DATABASE_PATH cannot be empty")
	}
	if cfg.UploadsDir == "" {
		return Config{}, errors.New("UPLOADS_DIR cannot be empty")
	}
	return cfg, nil
}

func valueOrDefault(name, fallback string) string {
	value, ok := os.LookupEnv(name)
	if !ok {
		return fallback
	}
	return strings.TrimSpace(value)
}
