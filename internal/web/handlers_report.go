package web

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/piyush1803/construction-budget-management-system/internal/report"
	"github.com/piyush1803/construction-budget-management-system/internal/web/views"
)

// monthlyReport is the Monthly Cost Report's page model.
func (s *Server) monthlyReport(ctx context.Context) (views.MonthlyReport, error) {
	pa := currentProject(ctx)
	d, err := loadDashboard(ctx, s.q, pa.Project, todayIST())
	if err != nil {
		return views.MonthlyReport{}, err
	}
	m := views.MonthlyReport{
		Dashboard: d.view(pa.Role), Month: d.asOf.Format("January 2006"),
		Generated: time.Now().In(ist).Format("02 Jan 2006 15:04"),
	}
	m.Rows, m.Total = d.cp.rows()
	for _, a := range append(append([]alertView{}, d.openAlerts...), d.seenAlerts...) {
		status := "open"
		if a.Status == "acknowledged" {
			status = "seen"
		}
		m.Alerts = append(m.Alerts, views.AlertRow{ID: a.ID, Level: a.Level, Rule: a.Rule, Title: a.Title, Why: a.Why,
			Link: a.Link, Status: status, When: a.FirstFired.In(ist).Format("02 Jan 2006")})
	}
	return m, nil
}

// handleReport shows the Monthly Cost Report in the browser, as it prints.
func (s *Server) handleReport(w http.ResponseWriter, r *http.Request) {
	m, err := s.monthlyReport(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	render(w, r, views.MonthlyReportPage(m, "/static/css/", "/static/js/"))
}

// handleReportPDF renders the same page to PDF through Gotenberg.
func (s *Server) handleReportPDF(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pa := currentProject(ctx)
	m, err := s.monthlyReport(ctx)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	var html bytes.Buffer
	if err := views.MonthlyReportPage(m, "", "").Render(ctx, &html); err != nil {
		s.serverError(w, r, err)
		return
	}
	var assets []report.Asset
	for name, path := range map[string]string{
		"app.css": "static/css/app.css", "echarts.min.js": "static/js/echarts.min.js", "charts.js": "static/js/charts.js",
	} {
		b, err := staticFS.ReadFile(path)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		assets = append(assets, report.Asset{Name: name, Data: b})
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	start := time.Now()
	pdf, err := s.pdf.PDF(ctx, html.Bytes(), assets, "window.chartsReady === true")
	if err != nil {
		slog.ErrorContext(ctx, "pdf", "err", err)
		msg := "The PDF could not be made just now. Try again in a minute, or open the printable page and print it."
		if errors.Is(err, report.ErrNotConfigured) {
			msg = "PDF export is not set up on this server. Open the printable page and print it instead."
		}
		renderStatus(w, r, http.StatusServiceUnavailable, views.ErrorPage(viewer(ctx), http.StatusServiceUnavailable, "PDF not available", msg))
		return
	}
	slog.InfoContext(ctx, "pdf", "bytes", len(pdf), "ms", time.Since(start).Milliseconds())
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="`+safeFileName(pa.Project.Code+"-cost-report-"+todayIST().Format("2006-01")+".pdf")+`"`)
	_, _ = w.Write(pdf)
}
