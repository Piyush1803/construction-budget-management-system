// Command seed loads the deterministic demo data (SEED_STORIES.md): the demo
// logins, two projects, and six months of figures on Aravali Heights. Safe to
// re-run: logins and projects are upserted, and a project that already has
// data is left alone.
//
// Needs DATABASE_URL and SEED_PASSWORD (the password for every demo login).
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/piyush1803/construction-budget-management-system/internal/db"
	"github.com/piyush1803/construction-budget-management-system/internal/seed"
)

func main() {
	if err := run(context.Background()); err != nil {
		slog.Error("seed failed", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	dsn, password := os.Getenv("DATABASE_URL"), os.Getenv("SEED_PASSWORD")
	if dsn == "" || len(password) < 8 {
		return errors.New("set DATABASE_URL and SEED_PASSWORD (at least 8 characters)")
	}
	// The in-process app logs every request; only warnings matter here.
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn})))
	pool, err := db.Connect(ctx, dsn)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}
	fmt.Println("Seeding the demo data…")
	res, err := seed.Run(ctx, pool, seed.Options{Password: password, Log: os.Stdout})
	if err != nil {
		return err
	}
	fmt.Println("Seeded. Demo logins (password = SEED_PASSWORD):")
	for _, role := range []string{"admin", "owner", "pm", "supervisor"} {
		fmt.Printf("  %-12s %s\n", role, res.Emails[role])
	}
	return nil
}
