// Package config loads runtime settings from environment variables.
package config

import (
	"fmt"
	"log/slog"
	"net/mail"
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
	// BaseURL is the public address used in email links.
	BaseURL string
	// SMTP settings for alert emails. With no SMTPHost the emails are
	// written to the log instead.
	SMTPHost, SMTPPort, SMTPUsername, SMTPPassword, SMTPFrom string
	// GotenbergURL is the HTML-to-PDF service for the monthly report.
	GotenbergURL string
}

// Load reads the configuration from the environment and validates it.
func Load() (Config, error) {
	c := Config{
		Env:         getenv("APP_ENV", "dev"),
		Addr:        getenv("ADDR", ":8080"),
		DatabaseURL: os.Getenv("DATABASE_URL"),
		// Under /data/, which git ignores.
		AttachmentDir: getenv("ATTACHMENT_DIR", "data/attachments"),
		BaseURL:       getenv("APP_BASE_URL", "http://localhost:8080"),
		SMTPHost:      os.Getenv("SMTP_HOST"),
		SMTPPort:      getenv("SMTP_PORT", "587"),
		SMTPUsername:  os.Getenv("SMTP_USERNAME"),
		SMTPPassword:  os.Getenv("SMTP_PASSWORD"),
		SMTPFrom:      os.Getenv("SMTP_FROM"),
		GotenbergURL:  os.Getenv("GOTENBERG_URL"),
	}
	if c.DatabaseURL == "" {
		return c, fmt.Errorf("DATABASE_URL is not set")
	}
	if c.SMTPHost != "" {
		if _, err := mail.ParseAddress(c.SMTPFrom); err != nil {
			return c, fmt.Errorf("SMTP_FROM must be an address such as \"CBMS <alerts@example.com>\" when SMTP_HOST is set: %w", err)
		}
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
