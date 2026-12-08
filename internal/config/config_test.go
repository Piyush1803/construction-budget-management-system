package config

import (
	"log/slog"
	"testing"
)

func TestLoadRequiresDatabaseURL(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	if _, err := Load(); err == nil {
		t.Fatal("expected an error when DATABASE_URL is empty")
	}
}

func TestLoadDefaults(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("ADDR", "")
	t.Setenv("APP_ENV", "")
	t.Setenv("LOG_LEVEL", "debug")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Addr != ":8080" || c.Env != "dev" || c.IsProd() || c.LogLevel != slog.LevelDebug {
		t.Fatalf("unexpected config: %+v", c)
	}
}

func TestLoadSMTPNeedsFrom(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("SMTP_HOST", "smtp.example.com")
	t.Setenv("SMTP_FROM", "")
	if _, err := Load(); err == nil {
		t.Fatal("expected an error when SMTP_HOST is set without SMTP_FROM")
	}
	t.Setenv("SMTP_FROM", "CBMS <alerts@example.com>")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.SMTPPort != "587" || c.BaseURL != "http://localhost:8080" {
		t.Fatalf("unexpected config: %+v", c)
	}
}
