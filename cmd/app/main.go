// Command app runs the CBMS web server.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/alexedwards/scs/pgxstore"

	"github.com/piyush1803/construction-budget-management-system/internal/config"
	"github.com/piyush1803/construction-budget-management-system/internal/db"
	"github.com/piyush1803/construction-budget-management-system/internal/jobs"
	"github.com/piyush1803/construction-budget-management-system/internal/notify"
	"github.com/piyush1803/construction-budget-management-system/internal/web"
)

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	var handler slog.Handler
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	if cfg.IsProd() {
		handler = slog.NewJSONHandler(os.Stdout, opts)
	} else {
		handler = slog.NewTextHandler(os.Stdout, opts)
	}
	slog.SetDefault(slog.New(handler))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}

	sessionStore := pgxstore.NewWithCleanupInterval(pool, 30*time.Minute)
	defer sessionStore.StopCleanup()
	var mailer notify.Mailer = notify.Log{}
	if cfg.SMTPHost != "" {
		mailer = notify.SMTP{Host: cfg.SMTPHost, Port: cfg.SMTPPort, Username: cfg.SMTPUsername, Password: cfg.SMTPPassword, From: cfg.SMTPFrom}
	} else {
		slog.Warn("SMTP_HOST is not set: alert emails go to the log")
	}
	app := web.NewServer(pool, web.Options{
		SessionStore: sessionStore, SecureCookies: cfg.IsProd(), AttachmentDir: cfg.AttachmentDir,
		Mailer: mailer, BaseURL: cfg.BaseURL, GotenbergURL: cfg.GotenbergURL,
	})

	// Alerts: evaluated 5 s after the last change to a project, swept
	// hourly, and emailed in a digest at 08:00 IST.
	runner := jobs.New(jobs.Work{Evaluate: app.EvaluateProject, Sweep: app.SweepAlerts, Digest: app.SendDigest}, 5*time.Second, time.Hour)
	app.SetEnqueue(runner.Enqueue)
	go runner.Run(ctx)

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           app.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		slog.Info("listening", "addr", cfg.Addr, "env", cfg.Env)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	slog.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
