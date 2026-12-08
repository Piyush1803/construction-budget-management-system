// Package web holds the HTTP handlers, middleware and templ views.
package web

import (
	"context"
	"embed"
	"io/fs"
	"net/http"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/piyush1803/construction-budget-management-system/internal/auth"
	"github.com/piyush1803/construction-budget-management-system/internal/db/dbgen"
)

//go:embed static
var staticFS embed.FS

// Options configure a Server.
type Options struct {
	// SessionStore keeps sessions server-side (pgxstore in production).
	SessionStore scs.Store
	// SecureCookies marks the session cookie Secure; true behind HTTPS.
	SecureCookies bool
}

// Server wires dependencies into HTTP handlers.
type Server struct {
	pool     *pgxpool.Pool
	q        *dbgen.Queries
	sessions *scs.SessionManager
	limiter  *auth.LoginLimiter
}

// NewServer builds a Server from an open pool.
func NewServer(pool *pgxpool.Pool, opts Options) *Server {
	sm := scs.New()
	sm.Store = opts.SessionStore
	sm.Lifetime = 30 * 24 * time.Hour   // supervisors stay logged in on their phones
	sm.IdleTimeout = 7 * 24 * time.Hour // but not if the phone is unused for a week
	sm.Cookie.Name = "cbms_session"
	sm.Cookie.HttpOnly = true
	sm.Cookie.SameSite = http.SameSiteLaxMode
	sm.Cookie.Secure = opts.SecureCookies

	return &Server{
		pool:     pool,
		q:        dbgen.New(pool),
		sessions: sm,
		limiter:  auth.NewLoginLimiter(10, 15*time.Minute),
	}
}

// Routes returns the application's handler with middleware applied.
func (s *Server) Routes() http.Handler {
	app := http.NewServeMux()
	app.HandleFunc("GET /login", s.handleLoginForm)
	app.HandleFunc("POST /login", s.handleLogin)
	app.Handle("POST /logout", s.requireUser(s.handleLogout))

	app.Handle("GET /{$}", s.requireUser(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/projects", http.StatusSeeOther)
	}))
	app.Handle("GET /projects", s.requireUser(s.handleProjects))
	app.Handle("GET /projects/{projectID}", s.requireProject(nil, s.handleProject))
	app.Handle("GET /projects/{projectID}/members", s.requireProject(auth.Managers, s.handleMembers))
	app.HandleFunc("/", s.handleNotFound)

	csrf := http.NewCrossOriginProtection()
	csrf.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "cross-origin request refused", http.StatusForbidden)
	}))

	// Static files and health checks skip the session lookup.
	root := http.NewServeMux()
	static, _ := fs.Sub(staticFS, "static")
	root.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	root.HandleFunc("GET /healthz", s.handleHealth)
	root.Handle("/", csrf.Handler(s.sessions.LoadAndSave(s.loadUser(app))))

	return logRequests(recoverPanics(securityHeaders(root)))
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
