// Package web holds the HTTP handlers, middleware and templ views.
package web

import (
	"context"
	"embed"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/piyush1803/construction-budget-management-system/internal/db/dbgen"
	"github.com/piyush1803/construction-budget-management-system/internal/web/views"
)

//go:embed static
var staticFS embed.FS

// Server wires dependencies into HTTP handlers.
type Server struct {
	pool    *pgxpool.Pool
	queries *dbgen.Queries
}

// NewServer builds a Server from an open pool.
func NewServer(pool *pgxpool.Pool) *Server {
	return &Server{pool: pool, queries: dbgen.New(pool)}
}

// Routes returns the application's handler with middleware applied.
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()

	static, _ := fs.Sub(staticFS, "static")
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))

	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /{$}", s.handleHome)

	return logRequests(recoverPanics(mux))
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.pool.Ping(ctx); err != nil {
		http.Error(w, "database unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ok"))
}

func (s *Server) handleHome(w http.ResponseWriter, r *http.Request) {
	org, err := s.queries.FirstOrg(r.Context())
	if err != nil {
		slog.ErrorContext(r.Context(), "load org", "err", err)
		http.Error(w, "could not load organisation", http.StatusInternalServerError)
		return
	}
	render(w, r, views.Home(org.Name))
}
