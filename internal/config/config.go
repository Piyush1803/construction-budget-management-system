// Package config loads runtime settings from environment variables.
package config

import (
	"fmt"
	"log/slog"
	"os"
	"strings"
)

// Config holds all runtime settings. Secrets come only from the environment.
type Config struct {
	Env         string // "dev" or "prod"
	Addr        string // listen address, e.g. ":8080"
	DatabaseURL string // postgres connection string
	// AttachmentDir is where uploaded bill photos are stored.
	AttachmentDir string
	LogLevel      slog.Level
}

// Load reads the configuration from the environment and validates it.
func Load() (Config, error) {
	c := Config{
		Env:         getenv("APP_ENV", "dev"),
		Addr:        getenv("ADDR", ":8080"),
		DatabaseURL: os.Getenv("DATABASE_URL"),
		// Under /data/, which git ignores.
		AttachmentDir: getenv("ATTACHMENT_DIR", "data/attachments"),
	}
	if c.DatabaseURL == "" {
		return c, fmt.Errorf("DATABASE_URL is not set")
	}
	if err := c.LogLevel.UnmarshalText([]byte(strings.ToUpper(getenv("LOG_LEVEL", "INFO")))); err != nil {
		return c, fmt.Errorf("LOG_LEVEL: %w", err)
	}
	return c, nil
}

// IsProd reports whether the app runs in production mode.
func (c Config) IsProd() bool { return c.Env == "prod" }

func getenv(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}
