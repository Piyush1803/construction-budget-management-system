package web

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/a-h/templ"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/piyush1803/construction-budget-management-system/internal/auth"
	"github.com/piyush1803/construction-budget-management-system/internal/db/dbgen"
	"github.com/piyush1803/construction-budget-management-system/internal/web/views"
)

type ctxKey int

const (
	userKey ctxKey = iota
	projectKey
)

const sessionUserID = "user_id"

// projectAccess is the project a request is about and the viewer's role on it.
type projectAccess struct {
	Project dbgen.Project
	Role    auth.Role
}

func currentUser(ctx context.Context) *dbgen.User {
	u, _ := ctx.Value(userKey).(*dbgen.User)
	return u
}

func currentProject(ctx context.Context) projectAccess {
	p, _ := ctx.Value(projectKey).(projectAccess)
	return p
}

func viewer(ctx context.Context) *views.Viewer {
	u := currentUser(ctx)
	if u == nil {
		return nil
	}
	return &views.Viewer{Name: u.Name, Email: u.Email, IsAdmin: u.IsAdmin}
}

// loadUser puts the logged-in, active user (if any) into the request context.
func (s *Server) loadUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := s.sessions.GetString(r.Context(), sessionUserID)
		if raw == "" {
			next.ServeHTTP(w, r)
			return
		}
		id, err := uuid.Parse(raw)
		var u dbgen.User
		if err == nil {
			u, err = s.q.GetUser(r.Context(), id)
		}
		if err != nil || !u.IsActive {
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				slog.ErrorContext(r.Context(), "load session user", "err", err)
			}
			_ = s.sessions.Destroy(r.Context()) // deleted or deactivated user: end the session
			next.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey, &u)))
	})
}

// requireUser sends anonymous visitors to the login page.
func (s *Server) requireUser(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if currentUser(r.Context()) == nil {
			to := "/login"
			if r.Method == http.MethodGet && r.URL.Path != "/" {
				to += "?next=" + url.QueryEscape(r.URL.RequestURI())
			}
			if r.Header.Get("HX-Request") == "true" {
				w.Header().Set("HX-Redirect", to)
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			http.Redirect(w, r, to, http.StatusSeeOther)
			return
		}
		h(w, r)
	})
}

// requireProject loads the {projectID} project for the current user and checks
// the user's role on it. Membership is enforced in the SQL query itself.
// allowed == nil means any member; admins pass every check within their org.
func (s *Server) requireProject(allowed []auth.Role, h http.HandlerFunc) http.Handler {
	return s.requireUser(func(w http.ResponseWriter, r *http.Request) {
		u := currentUser(r.Context())
		id, err := uuid.Parse(r.PathValue("projectID"))
		if err != nil {
			s.handleNotFound(w, r)
			return
		}

		var pa projectAccess
		if u.IsAdmin {
			p, err := s.q.GetProjectInOrg(r.Context(), dbgen.GetProjectInOrgParams{ID: id, OrgID: u.OrgID})
			if err != nil {
				s.projectLookupFailed(w, r, err)
				return
			}
			pa = projectAccess{Project: p, Role: auth.RoleAdmin}
		} else {
			row, err := s.q.GetProjectForMember(r.Context(), dbgen.GetProjectForMemberParams{ID: id, UserID: u.ID})
			if err != nil {
				s.projectLookupFailed(w, r, err)
				return
			}
			pa = projectAccess{Project: projectFromMemberRow(row), Role: auth.Role(row.Role)}
		}

		if allowed != nil && !pa.Role.In(allowed...) {
			s.forbidden(w, r)
			return
		}
		h(w, r.WithContext(context.WithValue(r.Context(), projectKey, pa)))
		// Any change may move the figures the alert rules watch.
		if r.Method == http.MethodPost {
			s.queueEvaluation(r.Context(), pa.Project.ID)
		}
	})
}

// projectLookupFailed answers 403 when the user has no access. A project the
// user cannot see gets the same answer as one that does not exist, so ids
// cannot be probed.
func (s *Server) projectLookupFailed(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, pgx.ErrNoRows) {
		s.forbidden(w, r)
		return
	}
	s.serverError(w, r, err)
}

func projectFromMemberRow(r dbgen.GetProjectForMemberRow) dbgen.Project {
	return dbgen.Project{
		ID: r.ID, OrgID: r.OrgID, Code: r.Code, Name: r.Name, Location: r.Location,
		StartDate: r.StartDate, EndDate: r.EndDate, BudgetBasis: r.BudgetBasis,
		Status: r.Status, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

func (s *Server) forbidden(w http.ResponseWriter, r *http.Request) {
	renderStatus(w, r, http.StatusForbidden, views.ErrorPage(viewer(r.Context()), http.StatusForbidden,
		"No access", "You do not have access to this page. Ask the project owner to add you."))
}

func (s *Server) handleNotFound(w http.ResponseWriter, r *http.Request) {
	renderStatus(w, r, http.StatusNotFound, views.ErrorPage(viewer(r.Context()), http.StatusNotFound,
		"Page not found", "This page does not exist."))
}

func (s *Server) serverError(w http.ResponseWriter, r *http.Request, err error) {
	slog.ErrorContext(r.Context(), "server error", "err", err, "path", r.URL.Path)
	renderStatus(w, r, http.StatusInternalServerError, views.ErrorPage(viewer(r.Context()), http.StatusInternalServerError,
		"Something went wrong", "The error has been logged. Please try again."))
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// logRequests writes one structured log line per request.
func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		slog.InfoContext(r.Context(), "http",
			"method", r.Method, "path", r.URL.Path, "status", rec.status,
			"duration_ms", time.Since(start).Milliseconds())
	})
}

// recoverPanics turns a handler panic into a 500 instead of a dropped connection.
func recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				slog.ErrorContext(r.Context(), "panic", "value", v, "path", r.URL.Path)
				http.Error(w, "internal error", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// securityHeaders sets conservative browser security headers on every response.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

// render writes a templ component as a 200 HTML response.
func render(w http.ResponseWriter, r *http.Request, c templ.Component) {
	renderStatus(w, r, http.StatusOK, c)
}

func renderStatus(w http.ResponseWriter, r *http.Request, status int, c templ.Component) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := c.Render(r.Context(), w); err != nil {
		slog.ErrorContext(r.Context(), "render", "err", err)
	}
}
