package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/piyush1803/construction-budget-management-system/internal/auth"
	"github.com/piyush1803/construction-budget-management-system/internal/db/dbgen"
	"github.com/piyush1803/construction-budget-management-system/internal/domain"
	"github.com/piyush1803/construction-budget-management-system/internal/notify"
	"github.com/piyush1803/construction-budget-management-system/internal/web/views"
)

// alertMetric is stored in alerts.metric: the latest figures and the
// explanation shown on the alert and in its email.
type alertMetric struct {
	Value     string `json:"value"`
	Threshold string `json:"threshold"`
	Title     string `json:"title"`
	Why       string `json:"why"`
	Link      string `json:"link"` // under /projects/{id}/
}

func readMetric(b []byte) alertMetric {
	var m alertMetric
	_ = json.Unmarshal(b, &m)
	return m
}

// labourScope names an area × item × trade line with one stable id, since
// an alert's scope is a single uuid.
var labourScope = uuid.MustParse("6f1c2a51-3d0e-4f7a-9a51-c0b1a1e7a5e0")

// alertSnapshot gathers what the rules need from the cost report and the
// labour report, so an alert always agrees with the page it links to.
func alertSnapshot(ctx context.Context, q *dbgen.Queries, p dbgen.Project) (domain.AlertSnapshot, error) {
	snap := domain.AlertSnapshot{ProjectID: p.ID.String()}
	cp, err := loadCostPosition(ctx, q, p)
	if err != nil {
		return snap, err
	}
	snap.Total = domain.TotalForecast(cp.own)
	for _, h := range cp.budget.heads {
		k := h.ID.String()
		if cp.hasChild[k] || h.IsContingency {
			continue
		}
		snap.Heads = append(snap.Heads, domain.AlertHead{
			ID: k, Name: h.Code + " " + h.Name, Forecast: cp.own[k],
			WarnPct: h.WarnPct, HighPct: h.HighPct, TolerancePct: h.ForecastTolerancePct,
		})
	}
	for _, it := range cp.items {
		snap.Items = append(snap.Items, domain.AlertItem{
			ID: it.ID.String(), HeadID: it.CostHeadID.String(), Name: it.Code + " " + truncate(it.Description, 40),
			Unit: it.Unit, Progress: cp.progress[it.ID],
		})
	}

	li, err := loadLabourInputs(ctx, q, p)
	if err != nil {
		return snap, err
	}
	stored, err := q.ListPlanLines(ctx, p.ID)
	if err != nil {
		return snap, err
	}
	att, err := q.AttendanceByDay(ctx, p.ID)
	if err != nil {
		return snap, err
	}
	prog, err := q.ProgressByItemArea(ctx, p.ID)
	if err != nil {
		return snap, err
	}
	for k, a := range aggregateLabour(stored, att, prog) {
		if !a.hasPlan {
			continue
		}
		area, item := "Area not set", "General"
		if k.area.Valid {
			area = li.areaName[k.area.UUID]
		}
		if k.item.Valid {
			item = li.itemByID[k.item.UUID].Code
		}
		snap.Labour = append(snap.Labour, domain.AlertLabour{
			ID:     uuid.NewSHA1(labourScope, []byte(k.area.UUID.String()+"|"+k.item.UUID.String()+"|"+k.trade.String())).String(),
			Name:   area + " · " + item + " · " + li.tradeByID[k.trade].Name,
			Earned: a.earned, Actual: a.actual,
		})
	}
	sort.Slice(snap.Labour, func(i, j int) bool { return snap.Labour[i].Name < snap.Labour[j].Name })
	return snap, nil
}

// alertRoute is who hears about an alert (report §2.3): the PM hears about
// everything, the owner about critical and forecast alerts, the supervisor
// about labour only and in the app only.
func alertRoute(role auth.Role, rule, level string) (inapp, email bool) {
	switch role {
	case auth.RolePM:
		return true, true
	case auth.RoleOwner:
		if level == domain.LevelCritical || rule == domain.RuleForecastOverrun {
			return true, true
		}
	case auth.RoleSupervisor:
		if rule == domain.RuleLabourOverrun {
			return true, false
		}
	}
	return false, false
}

// EvaluateProject runs the rules on one project: it opens alerts that fire,
// escalates open ones, resolves those that have cleared by more than the
// hysteresis band, and notifies only on open or escalation. Running it again
// with nothing changed sends nothing.
func (s *Server) EvaluateProject(ctx context.Context, projectID uuid.UUID) error {
	err := s.inTx(ctx, func(q *dbgen.Queries) error {
		if err := q.LockProjectAlerts(ctx, projectID); err != nil {
			return err
		}
		p, err := q.GetProjectByID(ctx, projectID)
		if err != nil {
			return err
		}
		snap, err := alertSnapshot(ctx, q, p)
		if err != nil {
			return err
		}
		existing, err := q.ListProjectAlerts(ctx, p.ID)
		if err != nil {
			return err
		}
		byKey := map[string]dbgen.Alert{}
		for _, a := range existing {
			byKey[a.DedupeKey] = a
		}
		recipients, err := q.ListAlertRecipients(ctx, p.ID)
		if err != nil {
			return err
		}
		notifyAll := func(alertID uuid.UUID, rule, level string) error {
			for _, u := range recipients {
				inapp, email := alertRoute(auth.Role(u.Role), rule, level)
				if inapp {
					if err := q.CreateNotification(ctx, dbgen.CreateNotificationParams{AlertID: alertID, UserID: u.ID, Channel: "inapp", Status: "sent"}); err != nil {
						return err
					}
				}
				if email && u.EmailAlerts {
					if err := q.CreateNotification(ctx, dbgen.CreateNotificationParams{AlertID: alertID, UserID: u.ID, Channel: "email", Status: "pending"}); err != nil {
						return err
					}
				}
			}
			return nil
		}

		seen := map[string]bool{}
		for _, f := range domain.Evaluate(snap) {
			key := f.Key()
			seen[key] = true
			metric, err := json.Marshal(alertMetric{
				Value: f.Value.StringFixed(2), Threshold: f.Threshold.String(), Title: f.Title, Why: f.Why, Link: f.Link,
			})
			if err != nil {
				return err
			}
			a, ok := byKey[key]
			if !ok || a.Status == "resolved" {
				if f.Level == "" {
					continue // inside the band: holds an open alert, never opens one
				}
				scope, err := uuid.Parse(f.ScopeID)
				if err != nil {
					return err
				}
				a, err = q.OpenAlert(ctx, dbgen.OpenAlertParams{
					ProjectID: p.ID, RuleType: f.Rule, ScopeType: f.ScopeType, ScopeID: scope,
					Level: f.Level, DedupeKey: key, Metric: metric,
				})
				if err != nil {
					return err
				}
				if err := notifyAll(a.ID, f.Rule, f.Level); err != nil {
					return err
				}
				continue
			}
			lvl := domain.NextLevel(a.Level, f.Level)
			up := domain.Escalates(a.Level, lvl)
			if err := q.RefreshAlert(ctx, dbgen.RefreshAlertParams{Level: lvl, Metric: metric, Escalated: up, ID: a.ID}); err != nil {
				return err
			}
			if up {
				if err := notifyAll(a.ID, f.Rule, lvl); err != nil {
					return err
				}
			}
		}
		for _, a := range existing {
			if a.Status != "resolved" && !seen[a.DedupeKey] {
				if err := q.ResolveAlert(ctx, a.ID); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("evaluate project %s: %w", projectID, err)
	}
	return s.sendAlertEmails(ctx, true)
}

// SweepAlerts evaluates every live project: the hourly safety net for
// changes that did not come through a form, and for missed evaluations.
func (s *Server) SweepAlerts(ctx context.Context) error {
	ids, err := s.q.ListProjectsToSweep(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, id := range ids {
		if err := s.EvaluateProject(ctx, id); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// SendDigest is the 08:00 IST job: every alert email still waiting, one
// email per person, and on Mondays each owner's summary of open alerts.
func (s *Server) SendDigest(ctx context.Context, now time.Time) error {
	if err := s.sendAlertEmails(ctx, false); err != nil {
		return err
	}
	if now.In(ist).Weekday() != time.Monday {
		return nil
	}
	rows, err := s.q.ListOwnerOpenAlerts(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for i := 0; i < len(rows); {
		j := i
		var b strings.Builder
		fmt.Fprintf(&b, "Hello %s,\n\nThese alerts are open on your projects this week:\n\n", rows[i].UserName)
		for ; j < len(rows) && rows[j].Email == rows[i].Email; j++ {
			fmt.Fprintf(&b, "- %s · %s: %s\n", rows[j].ProjectName, strings.ToUpper(rows[j].Level), readMetric(rows[j].Metric).Title)
		}
		b.WriteString("\n" + s.baseURL + "/projects\n")
		msg := notify.Message{To: rows[i].Email, Subject: fmt.Sprintf("[CBMS] Weekly summary: %d open alerts", j-i), Body: b.String()}
		if err := s.mailer.Send(ctx, msg); err != nil {
			errs = append(errs, fmt.Errorf("weekly summary to %s: %w", rows[i].Email, err))
		}
		i = j
	}
	return errors.Join(errs...)
}

// sendAlertEmails sends pending alert emails. immediate sends only those that
// may not wait (critical and forecast alerts), one email each; otherwise it
// is the digest: everything pending, one email per person. Rows are locked
// while sending, so two senders never send the same email.
func (s *Server) sendAlertEmails(ctx context.Context, immediate bool) error {
	return s.inTx(ctx, func(q *dbgen.Queries) error {
		rows, err := q.ClaimPendingEmails(ctx, immediate)
		if err != nil {
			return err
		}
		mark := func(ids []uuid.UUID, sendErr error) error {
			for _, id := range ids {
				var err error
				if sendErr != nil {
					err = q.MarkNotificationFailed(ctx, dbgen.MarkNotificationFailedParams{ID: id, Error: optText(sendErr.Error())})
				} else {
					err = q.MarkNotificationSent(ctx, id)
				}
				if err != nil {
					return err
				}
			}
			return nil
		}
		for i := 0; i < len(rows); {
			j := i + 1
			if !immediate {
				for j < len(rows) && rows[j].Email == rows[i].Email {
					j++
				}
			}
			group := rows[i:j]
			msg := s.alertEmail(group, immediate)
			sendErr := s.mailer.Send(ctx, msg)
			if sendErr != nil {
				slog.ErrorContext(ctx, "alert email failed", "to", msg.To, "err", sendErr)
			}
			ids := make([]uuid.UUID, len(group))
			for k, r := range group {
				ids[k] = r.ID
			}
			if err := mark(ids, sendErr); err != nil {
				return err
			}
			i = j
		}
		return nil
	})
}

func (s *Server) alertEmail(rows []dbgen.ClaimPendingEmailsRow, immediate bool) notify.Message {
	first := rows[0]
	var b strings.Builder
	if immediate {
		m := readMetric(first.Metric)
		fmt.Fprintf(&b, "%s\n\n%s\n\nWhy: %s\n\nSee the figures: %s/projects/%s/%s\nAll alerts: %s/projects/%s/alerts\n",
			first.ProjectName, m.Title, m.Why, s.baseURL, first.ProjectID, m.Link, s.baseURL, first.ProjectID)
		b.WriteString("\nYou can turn alert emails off on the Alerts page.\n")
		return notify.Message{To: first.Email, Subject: "[CBMS] " + strings.ToUpper(first.Level) + ": " + oneLine(m.Title, 150), Body: b.String()}
	}
	fmt.Fprintf(&b, "Hello %s,\n\nNew alerts since the last digest:\n", first.UserName)
	project := ""
	for _, r := range rows {
		if r.ProjectName != project {
			project = r.ProjectName
			fmt.Fprintf(&b, "\n%s (%s/projects/%s/alerts)\n", project, s.baseURL, r.ProjectID)
		}
		line := "- " + strings.ToUpper(r.Level) + ": " + readMetric(r.Metric).Title
		if r.AlertStatus == "resolved" {
			line += " (resolved since)"
		}
		b.WriteString(line + "\n")
	}
	b.WriteString("\nYou can turn alert emails off on the Alerts page.\n")
	return notify.Message{To: first.Email, Subject: fmt.Sprintf("[CBMS] Daily digest: %d alerts", len(rows)), Body: b.String()}
}

// oneLine makes s safe for a subject: no line breaks, at most n runes.
func oneLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// queueEvaluation asks for the project's alerts to be re-evaluated after a
// change. Tests evaluate at once; the app debounces through the job runner.
func (s *Server) queueEvaluation(ctx context.Context, projectID uuid.UUID) {
	switch {
	case s.syncAlerts:
		if err := s.EvaluateProject(context.WithoutCancel(ctx), projectID); err != nil {
			slog.ErrorContext(ctx, "alert evaluation", "err", err)
		}
	case s.enqueue != nil:
		s.enqueue(projectID)
	}
}

// SetEnqueue connects the server to the job runner.
func (s *Server) SetEnqueue(f func(uuid.UUID)) { s.enqueue = f }

// ---- alert centre ----

var ruleLabels = map[string]string{
	domain.RuleConsumption:     "Budget used",
	domain.RuleForecastOverrun: "Forecast overrun",
	domain.RuleBurnVsProgress:  "Spend ahead of work",
	domain.RuleRateDrift:       "Rate drift",
	domain.RuleLabourOverrun:   "Labour overrun",
}

// seesMoneyAlerts: site staff see labour alerts only, as on the labour page.
func seesMoneyAlerts(pa projectAccess) bool { return canEdit(pa) }

func (s *Server) renderAlerts(w http.ResponseWriter, r *http.Request, status int, mutate func(*views.Alerts)) {
	ctx := r.Context()
	pa := currentProject(ctx)
	u := currentUser(ctx)
	rows, err := s.q.ListAlertsForPage(ctx, pa.Project.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if err := s.q.MarkInAppRead(ctx, dbgen.MarkInAppReadParams{ProjectID: pa.Project.ID, UserID: u.ID}); err != nil {
		s.serverError(w, r, err)
		return
	}
	d := views.Alerts{Project: projectItem(pa.Project, pa.Role), CanAck: canEdit(pa), EmailAlerts: u.EmailAlerts}
	base := "/projects/" + pa.Project.ID.String() + "/"
	for _, a := range rows {
		if !seesMoneyAlerts(pa) && a.RuleType != domain.RuleLabourOverrun {
			continue
		}
		m := readMetric(a.Metric)
		row := views.AlertRow{
			ID: a.ID.String(), Level: a.Level, Rule: ruleLabels[a.RuleType], Title: m.Title, Why: m.Why,
			Link: base + m.Link, Status: a.Status,
		}
		switch a.Status {
		case "open":
			row.When = "Open since " + a.FirstFiredAt.In(ist).Format("02 Jan 2006 15:04")
		case "acknowledged":
			row.When = "Seen by " + a.AcknowledgedByName + " on " + a.AcknowledgedAt.Time.In(ist).Format("02 Jan 2006 15:04")
		default:
			row.When = "Resolved on " + a.ResolvedAt.Time.In(ist).Format("02 Jan 2006 15:04")
		}
		if a.Status == "resolved" {
			d.Resolved = append(d.Resolved, row)
		} else {
			d.Open = append(d.Open, row)
		}
	}
	if mutate != nil {
		mutate(&d)
	}
	respond(w, r, status, views.AlertsPage(viewer(ctx), d), views.AlertsSection(d), base+"alerts")
}

func (s *Server) handleAlerts(w http.ResponseWriter, r *http.Request) {
	s.renderAlerts(w, r, http.StatusOK, nil)
}

func (s *Server) handleAcknowledgeAlert(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "alertID")
	if !ok {
		s.handleNotFound(w, r)
		return
	}
	ctx := r.Context()
	pa := currentProject(ctx)
	err := s.inTx(ctx, func(q *dbgen.Queries) error {
		after, err := q.AcknowledgeAlert(ctx, dbgen.AcknowledgeAlertParams{ID: id, ProjectID: pa.Project.ID, AcknowledgedBy: nullUUID(currentUser(ctx).ID)})
		if errors.Is(err, pgx.ErrNoRows) {
			return invalid("This alert is no longer open.")
		}
		if err != nil {
			return err
		}
		return audit(r, q, "alert", id, "update", map[string]string{"status": "open"}, after)
	})
	afterSectionChange(s, w, r, err, "", s.renderAlerts, func(d *views.Alerts, msg string) { d.Error = msg })
}

func (s *Server) handleEmailAlerts(w http.ResponseWriter, r *http.Request) {
	if !parseForm(w, r) {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	u := currentUser(ctx)
	on := field(r, "email_alerts") == "on"
	if err := s.q.SetEmailAlerts(ctx, dbgen.SetEmailAlertsParams{ID: u.ID, EmailAlerts: on}); err != nil {
		s.serverError(w, r, err)
		return
	}
	u.EmailAlerts = on
	saved := "Alert emails are off. You will still see alerts here."
	if on {
		saved = "Alert emails are on."
	}
	s.renderAlerts(w, r, http.StatusOK, func(d *views.Alerts) { d.Saved = saved })
}
