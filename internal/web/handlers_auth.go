package web

import (
	"errors"
	"net"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/piyush1803/construction-budget-management-system/internal/auth"
	"github.com/piyush1803/construction-budget-management-system/internal/web/views"
)

const loginFailedMsg = "Email or password is incorrect."

func (s *Server) handleLoginForm(w http.ResponseWriter, r *http.Request) {
	if currentUser(r.Context()) != nil {
		http.Redirect(w, r, "/projects", http.StatusSeeOther)
		return
	}
	render(w, r, views.Login(views.LoginForm{Next: safeNext(r.URL.Query().Get("next"))}))
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	email := strings.TrimSpace(r.PostFormValue("email"))
	password := r.PostFormValue("password")
	form := views.LoginForm{Email: email, Next: safeNext(r.PostFormValue("next"))}

	key := strings.ToLower(email) + "|" + clientIP(r)
	if s.limiter.Blocked(key) {
		form.Error = "Too many failed attempts. Try again in 15 minutes."
		renderStatus(w, r, http.StatusTooManyRequests, views.Login(form))
		return
	}

	u, err := s.q.GetUserByEmail(r.Context(), email)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		auth.CheckDummy(password) // same timing as a real check
	case err != nil:
		s.serverError(w, r, err)
		return
	}
	ok := false
	if err == nil && u.IsActive {
		ok, err = auth.CheckPassword(password, u.PasswordHash)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
	}
	if !ok {
		s.limiter.Fail(key)
		form.Error = loginFailedMsg
		renderStatus(w, r, http.StatusUnauthorized, views.Login(form))
		return
	}

	s.limiter.Reset(key)
	// A new session token on login prevents session fixation.
	if err := s.sessions.RenewToken(r.Context()); err != nil {
		s.serverError(w, r, err)
		return
	}
	s.sessions.Put(r.Context(), sessionUserID, u.ID.String())
	if err := s.q.TouchLastLogin(r.Context(), u.ID); err != nil {
		s.serverError(w, r, err)
		return
	}

	to := form.Next
	if to == "" {
		to = "/projects"
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if err := s.sessions.Destroy(r.Context()); err != nil {
		s.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// safeNext accepts only a same-site path, so ?next= cannot redirect off-site.
func safeNext(next string) string {
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, "/\\") ||
		strings.ContainsAny(next, "\r\n") {
		return ""
	}
	return next
}

// clientIP is the TCP peer address. Behind Caddy, the proxy is the peer; the
// limiter then keys mostly on email, which is still the main protection.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
