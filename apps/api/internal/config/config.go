// Package config loads the API configuration from environment variables.
package config

import (
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"
)

// Config holds runtime settings. Every field maps to one environment variable.
type Config struct {
	// Addr is the listen address (CVOPS_ADDR, default ":8080").
	Addr string
	// LogLevel is one of debug, info, warn, error (CVOPS_LOG_LEVEL, default "info").
	LogLevel slog.Level
	// ShutdownTimeout bounds graceful shutdown (CVOPS_SHUTDOWN_TIMEOUT, default "10s").
	ShutdownTimeout time.Duration
}

// Load reads the configuration using the given lookup function (os.LookupEnv in production).
func Load(lookup func(string) (string, bool)) (Config, error) {
	cfg := Config{
		Addr:            ":8080",
		LogLevel:        slog.LevelInfo,
		ShutdownTimeout: 10 * time.Second,
	}

	if v, ok := lookup("CVOPS_ADDR"); ok && v != "" {
		cfg.Addr = v
	}
	if v, ok := lookup("CVOPS_LOG_LEVEL"); ok && v != "" {
		if err := cfg.LogLevel.UnmarshalText([]byte(strings.ToLower(v))); err != nil {
			return Config{}, fmt.Errorf("CVOPS_LOG_LEVEL: %w", err)
		}
	}
	if v, ok := lookup("CVOPS_SHUTDOWN_TIMEOUT"); ok && v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return Config{}, fmt.Errorf("CVOPS_SHUTDOWN_TIMEOUT: %w", err)
		}
		cfg.ShutdownTimeout = d
	}
	return cfg, nil
}

// FromEnv loads the configuration from the process environment.
func FromEnv() (Config, error) {
	return Load(os.LookupEnv)
}
