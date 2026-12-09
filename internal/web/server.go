// Package web holds the HTTP handlers, middleware and templ views.
package web

import (
	"context"
	"embed"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/piyush1803/construction-budget-management-system/internal/auth"
	"github.com/piyush1803/construction-budget-management-system/internal/db/dbgen"
	"github.com/piyush1803/construction-budget-management-system/internal/notify"
	"github.com/piyush1803/construction-budget-management-system/internal/report"
)

//go:embed static
var staticFS embed.FS

// Options configure a Server.
type Options struct {
	// SessionStore keeps sessions server-side (pgxstore in production).
	SessionStore scs.Store
	// SecureCookies marks the session cookie Secure; true behind HTTPS.
	SecureCookies bool
	// AttachmentDir is the folder for uploaded bill photos and PDFs.
	AttachmentDir string
	// Mailer sends alert emails; nil logs them instead.
	Mailer notify.Mailer
	// BaseURL is the app's public address, for links in emails.
	BaseURL string
	// GotenbergURL is the PDF service; empty turns PDF export off.
	GotenbergURL string
	// SyncAlerts evaluates alerts inside the request that changed the
	// figures, instead of through the job runner. For tests.
	SyncAlerts bool
}

// Server wires dependencies into HTTP handlers.
type Server struct {
	pool     *pgxpool.Pool
	q        *dbgen.Queries
	sessions *scs.SessionManager
	limiter  *auth.LoginLimiter
	files    string // attachment store root

	mailer     notify.Mailer
	baseURL    string
	syncAlerts bool
	enqueue    func(uuid.UUID) // set by SetEnqueue
	pdf        report.Gotenberg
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

	mailer := opts.Mailer
	if mailer == nil {
		mailer = notify.Log{}
	}
	return &Server{
		pool:       pool,
		q:          dbgen.New(pool),
		sessions:   sm,
		limiter:    auth.NewLoginLimiter(10, 15*time.Minute),
		files:      opts.AttachmentDir,
		mailer:     mailer,
		baseURL:    strings.TrimRight(opts.BaseURL, "/"),
		syncAlerts: opts.SyncAlerts,
		pdf:        report.Gotenberg{URL: opts.GotenbergURL},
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
	app.Handle("GET /projects/new", s.requireUser(s.handleNewProjectForm))
	app.Handle("POST /projects/new", s.requireUser(s.handleCreateProject))
	app.Handle("GET /projects/{projectID}", s.requireProject(nil, s.handleProject))
	// Dashboards, the monthly PDF report and Excel exports: managers only, as
	// they show money (report §4.5).
	app.Handle("GET /portfolio", s.requireUser(s.handlePortfolio))
	app.Handle("GET /projects/{projectID}/dashboard", s.requireProject(auth.Managers, s.handleDashboard))
	app.Handle("GET /projects/{projectID}/report", s.requireProject(auth.Managers, s.handleReport))
	app.Handle("GET /projects/{projectID}/report.pdf", s.requireProject(auth.Managers, s.handleReportPDF))
	app.Handle("GET /projects/{projectID}/report.xlsx", s.requireProject(auth.Managers, s.handleReportXLSX))
	app.Handle("GET /projects/{projectID}/members", s.requireProject(auth.Managers, s.handleMembers))
	app.Handle("GET /projects/{projectID}/settings", s.requireProject(auth.Managers, s.handleSettingsForm))
	app.Handle("POST /projects/{projectID}/settings", s.requireProject(auth.Managers, s.handleSaveSettings))
	app.Handle("GET /projects/{projectID}/audit", s.requireProject(auth.Managers, s.handleAudit))

	// Every member can read the budget setup; only owners and PMs change it.
	app.Handle("GET /projects/{projectID}/cost-heads", s.requireProject(nil, s.handleCostHeads))
	app.Handle("POST /projects/{projectID}/cost-heads", s.requireProject(auth.Managers, s.handleCreateCostHead))
	app.Handle("POST /projects/{projectID}/cost-heads/{headID}", s.requireProject(auth.Managers, s.handleUpdateCostHead))
	app.Handle("POST /projects/{projectID}/cost-heads/{headID}/move", s.requireProject(auth.Managers, s.handleMoveCostHead))
	app.Handle("POST /projects/{projectID}/cost-heads/{headID}/delete", s.requireProject(auth.Managers, s.handleDeleteCostHead))

	app.Handle("GET /projects/{projectID}/areas", s.requireProject(nil, s.handleAreas))
	app.Handle("POST /projects/{projectID}/areas", s.requireProject(auth.Managers, s.handleCreateArea))
	app.Handle("POST /projects/{projectID}/areas/{areaID}", s.requireProject(auth.Managers, s.handleRenameArea))
	app.Handle("POST /projects/{projectID}/areas/{areaID}/move", s.requireProject(auth.Managers, s.handleMoveArea))
	app.Handle("POST /projects/{projectID}/areas/{areaID}/delete", s.requireProject(auth.Managers, s.handleDeleteArea))

	app.Handle("GET /projects/{projectID}/boq", s.requireProject(nil, s.handleBOQ))
	app.Handle("POST /projects/{projectID}/boq", s.requireProject(auth.Managers, s.handleCreateBOQItem))
	app.Handle("POST /projects/{projectID}/boq/{itemID}", s.requireProject(auth.Managers, s.handleUpdateBOQItem))
	app.Handle("POST /projects/{projectID}/boq/{itemID}/delete", s.requireProject(auth.Managers, s.handleDeleteBOQItem))
	app.Handle("GET /projects/{projectID}/boq.xlsx", s.requireProject(nil, s.handleBOQExport(false)))
	app.Handle("GET /projects/{projectID}/boq/template.xlsx", s.requireProject(nil, s.handleBOQExport(true)))

	// Excel import: upload -> map columns and preview -> commit.
	app.Handle("GET /projects/{projectID}/boq/import", s.requireProject(auth.Managers, s.handleImportForm))
	app.Handle("POST /projects/{projectID}/boq/import", s.requireProject(auth.Managers, s.handleImportUpload))
	app.Handle("GET /projects/{projectID}/boq/import/{importID}", s.requireProject(auth.Managers, s.handleImportPreview))
	app.Handle("POST /projects/{projectID}/boq/import/{importID}/commit", s.requireProject(auth.Managers, s.handleImportCommit))
	app.Handle("POST /projects/{projectID}/boq/import/{importID}/cancel", s.requireProject(auth.Managers, s.handleImportCancel))

	// Budget: managers see it and request changes; the owner approves.
	app.Handle("GET /projects/{projectID}/budget", s.requireProject(auth.Managers, s.handleBudget))
	app.Handle("POST /projects/{projectID}/budget/freeze", s.requireProject(auth.Approvers, s.handleFreezeBudget))
	app.Handle("POST /projects/{projectID}/budget/changes", s.requireProject(auth.Managers, s.handleRequestChange))
	app.Handle("POST /projects/{projectID}/budget/changes/{changeID}/approve", s.requireProject(auth.Approvers, s.handleDecideChange(true)))
	app.Handle("POST /projects/{projectID}/budget/changes/{changeID}/reject", s.requireProject(auth.Approvers, s.handleDecideChange(false)))
	// Cost tracking. Site staff record bills and progress; managers see the
	// money position, place orders and correct mistakes.
	app.Handle("GET /projects/{projectID}/costs", s.requireProject(nil, s.handleCosts))
	app.Handle("POST /projects/{projectID}/costs", s.requireProject(auth.Recorders, s.handleCreateCostEntry))
	app.Handle("POST /projects/{projectID}/costs/{entryID}/delete", s.requireProject(auth.Managers, s.handleDeleteCostEntry))
	app.Handle("GET /projects/{projectID}/attachments/{attachmentID}", s.requireProject(nil, s.handleAttachment))
	app.Handle("GET /projects/{projectID}/progress", s.requireProject(nil, s.handleProgress))
	app.Handle("POST /projects/{projectID}/progress", s.requireProject(auth.Recorders, s.handleCreateMeasurement))
	app.Handle("POST /projects/{projectID}/progress/{measurementID}/delete", s.requireProject(auth.Managers, s.handleDeleteMeasurement))
	app.Handle("GET /projects/{projectID}/vendors", s.requireProject(auth.Managers, s.handleVendors))
	app.Handle("POST /projects/{projectID}/vendors", s.requireProject(auth.Managers, s.handleCreateVendor))
	app.Handle("GET /projects/{projectID}/commitments", s.requireProject(auth.Managers, s.handleCommitments))
	app.Handle("POST /projects/{projectID}/commitments", s.requireProject(auth.Managers, s.handleCreateCommitment))
	app.Handle("POST /projects/{projectID}/commitments/{commitmentID}/close", s.requireProject(auth.Managers, s.handleCommitmentStatus("closed")))
	app.Handle("POST /projects/{projectID}/commitments/{commitmentID}/cancel", s.requireProject(auth.Managers, s.handleCommitmentStatus("cancelled")))
	app.Handle("POST /projects/{projectID}/commitments/{commitmentID}/reopen", s.requireProject(auth.Managers, s.handleCommitmentStatus("open")))
	app.Handle("GET /projects/{projectID}/cost-report", s.requireProject(auth.Managers, s.handleCostReport))
	app.Handle("GET /projects/{projectID}/cost-report/{headID}", s.requireProject(auth.Managers, s.handleCostHeadDetail))
	app.Handle("POST /projects/{projectID}/cost-report/{headID}/forecast", s.requireProject(auth.Managers, s.handleSetForecast))
	app.Handle("POST /projects/{projectID}/cost-report/{headID}/forecast/clear", s.requireProject(auth.Managers, s.handleClearForecast))
	// Labour. Site staff record attendance and see man-days; managers set up
	// trades, wages and norms, generate the plan and see the money.
	app.Handle("GET /projects/{projectID}/attendance", s.requireProject(nil, s.handleAttendance))
	app.Handle("POST /projects/{projectID}/attendance", s.requireProject(auth.Recorders, s.handleCreateAttendance))
	app.Handle("POST /projects/{projectID}/attendance/{attendanceID}/delete", s.requireProject(auth.Managers, s.handleDeleteAttendance))
	app.Handle("GET /projects/{projectID}/labour", s.requireProject(nil, s.handleLabour))
	app.Handle("GET /projects/{projectID}/labour/setup", s.requireProject(auth.Managers, s.handleLabourSetup))
	app.Handle("POST /projects/{projectID}/labour/setup/defaults", s.requireProject(auth.Managers, s.handleLoadLabourDefaults))
	app.Handle("POST /projects/{projectID}/labour/setup/trades", s.requireProject(auth.Managers, s.handleCreateTrade))
	app.Handle("POST /projects/{projectID}/labour/setup/norms", s.requireProject(auth.Managers, s.handleSaveNorm))
	app.Handle("POST /projects/{projectID}/labour/setup/norms/{normID}/delete", s.requireProject(auth.Managers, s.handleDeleteNorm))
	app.Handle("POST /projects/{projectID}/labour/setup/wages", s.requireProject(auth.Managers, s.handleCreateWage))
	app.Handle("POST /projects/{projectID}/labour/setup/wages/{wageID}/delete", s.requireProject(auth.Managers, s.handleDeleteWage))
	app.Handle("POST /projects/{projectID}/labour/setup/items/{itemID}/activity", s.requireProject(auth.Managers, s.handleSetItemActivity))
	app.Handle("POST /projects/{projectID}/labour/setup/items/{itemID}/areas", s.requireProject(auth.Managers, s.handleSetItemAreas))
	app.Handle("POST /projects/{projectID}/labour/setup/plan", s.requireProject(auth.Managers, s.handleGeneratePlan))
	// Alerts: everyone sees them (site staff only labour ones); managers
	// mark them seen.
	app.Handle("GET /projects/{projectID}/alerts", s.requireProject(nil, s.handleAlerts))
	app.Handle("POST /projects/{projectID}/alerts/email", s.requireProject(nil, s.handleEmailAlerts))
	app.Handle("POST /projects/{projectID}/alerts/{alertID}/ack", s.requireProject(auth.Managers, s.handleAcknowledgeAlert))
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
