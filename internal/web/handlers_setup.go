package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/piyush1803/construction-budget-management-system/internal/auth"
	"github.com/piyush1803/construction-budget-management-system/internal/db/dbgen"
	"github.com/piyush1803/construction-budget-management-system/internal/domain"
	"github.com/piyush1803/construction-budget-management-system/internal/web/views"
)

// projectInput is a validated project form.
type projectInput struct {
	Code, Name, Location string
	Start, End           pgtype.Date
	BudgetBasis, Status  string
}

var (
	budgetBases     = map[string]bool{"gst_inclusive": true, "gst_exclusive": true}
	projectStatuses = map[string]bool{"planning": true, "active": true, "on_hold": true, "completed": true, "archived": true}
)

// readProjectForm validates the project form. withStatus is false on create,
// where the status is always "active".
func readProjectForm(r *http.Request, withStatus bool) (projectInput, views.ProjectForm) {
	f := views.ProjectForm{
		Code: strings.ToUpper(field(r, "code")), Name: field(r, "name"), Location: field(r, "location"),
		StartDate: field(r, "start_date"), EndDate: field(r, "end_date"),
		BudgetBasis: field(r, "budget_basis"), Status: field(r, "status"),
		Errors: views.FormErrors{},
	}
	in := projectInput{Code: f.Code, Name: f.Name, Location: f.Location, BudgetBasis: f.BudgetBasis, Status: "active"}
	if f.Code == "" || len(f.Code) > 12 || strings.ContainsAny(f.Code, " /\\") {
		f.Errors["code"] = "Enter a short code without spaces, like AH."
	}
	if f.Name == "" || len(f.Name) > 120 {
		f.Errors["name"] = "Enter the project name."
	}
	if len(f.Location) > 120 {
		f.Errors["location"] = "Keep the location under 120 characters."
	}
	in.Start = parseDate(f.StartDate, "start_date", f.Errors)
	in.End = parseDate(f.EndDate, "end_date", f.Errors)
	if in.Start.Valid && in.End.Valid && in.End.Time.Before(in.Start.Time) {
		f.Errors["end_date"] = "The finish date is before the start date."
	}
	if !budgetBases[f.BudgetBasis] {
		f.Errors["budget_basis"] = "Choose a budget basis."
	}
	if withStatus {
		if !projectStatuses[f.Status] {
			f.Errors["status"] = "Choose a status."
		}
		in.Status = f.Status
	}
	return in, f
}

func parseDate(s, name string, errs views.FormErrors) pgtype.Date {
	if s == "" {
		return pgtype.Date{}
	}
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		errs[name] = "Enter a date like 2026-04-01."
		return pgtype.Date{}
	}
	return pgtype.Date{Time: t, Valid: true}
}

func dateString(d pgtype.Date) string {
	if !d.Valid {
		return ""
	}
	return d.Time.Format(time.DateOnly)
}

func (s *Server) handleNewProjectForm(w http.ResponseWriter, r *http.Request) {
	render(w, r, views.ProjectFormPage(viewer(r.Context()), nil, views.ProjectForm{BudgetBasis: "gst_inclusive"}))
}

// handleCreateProject creates a project; its creator becomes the owner.
func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request) {
	if !parseForm(w, r) {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	u := currentUser(r.Context())
	in, f := readProjectForm(r, false)
	if len(f.Errors) > 0 {
		renderStatus(w, r, http.StatusUnprocessableEntity, views.ProjectFormPage(viewer(r.Context()), nil, f))
		return
	}
	var p dbgen.Project
	err := s.inTx(r.Context(), func(q *dbgen.Queries) error {
		var err error
		p, err = q.CreateProject(r.Context(), dbgen.CreateProjectParams{
			OrgID: u.OrgID, Code: in.Code, Name: in.Name, Location: in.Location,
			StartDate: in.Start, EndDate: in.End, BudgetBasis: in.BudgetBasis, Status: in.Status,
		})
		if err != nil {
			return err
		}
		if err := q.UpsertProjectMember(r.Context(), dbgen.UpsertProjectMemberParams{
			ProjectID: p.ID, UserID: u.ID, Role: string(auth.RoleOwner),
		}); err != nil {
			return err
		}
		return writeAudit(r.Context(), q, auditEntry{
			OrgID: u.OrgID, ProjectID: p.ID, Entity: "project", EntityID: p.ID, Action: "create", After: p,
		})
	})
	if err != nil {
		if pgCode(err) == pgUniqueViolation {
			f.Errors["code"] = "Another project already uses this code."
			renderStatus(w, r, http.StatusUnprocessableEntity, views.ProjectFormPage(viewer(r.Context()), nil, f))
			return
		}
		s.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, "/projects/"+p.ID.String(), http.StatusSeeOther)
}

func (s *Server) handleSettingsForm(w http.ResponseWriter, r *http.Request) {
	pa := currentProject(r.Context())
	p := pa.Project
	item := projectItem(p, pa.Role)
	render(w, r, views.ProjectFormPage(viewer(r.Context()), &item, views.ProjectForm{
		Code: p.Code, Name: p.Name, Location: p.Location,
		StartDate: dateString(p.StartDate), EndDate: dateString(p.EndDate),
		BudgetBasis: p.BudgetBasis, Status: p.Status,
	}))
}

func (s *Server) handleSaveSettings(w http.ResponseWriter, r *http.Request) {
	if !parseForm(w, r) {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	pa := currentProject(r.Context())
	item := projectItem(pa.Project, pa.Role)
	in, f := readProjectForm(r, true)
	if len(f.Errors) > 0 {
		renderStatus(w, r, http.StatusUnprocessableEntity, views.ProjectFormPage(viewer(r.Context()), &item, f))
		return
	}
	err := s.inTx(r.Context(), func(q *dbgen.Queries) error {
		p, err := q.UpdateProject(r.Context(), dbgen.UpdateProjectParams{
			ID: pa.Project.ID, OrgID: pa.Project.OrgID, Code: in.Code, Name: in.Name, Location: in.Location,
			StartDate: in.Start, EndDate: in.End, BudgetBasis: in.BudgetBasis, Status: in.Status,
		})
		if err != nil {
			return err
		}
		return audit(r, q, "project", p.ID, "update", pa.Project, p)
	})
	if err != nil {
		if pgCode(err) == pgUniqueViolation {
			f.Errors["code"] = "Another project already uses this code."
			renderStatus(w, r, http.StatusUnprocessableEntity, views.ProjectFormPage(viewer(r.Context()), &item, f))
			return
		}
		s.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, "/projects/"+pa.Project.ID.String(), http.StatusSeeOther)
}

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
	pa := currentProject(r.Context())
	rows, err := s.q.ListAuditForProject(r.Context(), dbgen.ListAuditForProjectParams{
		ProjectID: nullUUID(pa.Project.ID), Limit: 200,
	})
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	out := make([]views.AuditRow, 0, len(rows))
	for _, a := range rows {
		user := a.UserName
		if user == "" {
			user = "System"
		}
		out = append(out, views.AuditRow{
			At: a.At.In(ist).Format("02 Jan 2006, 15:04"), User: user,
			Action: auditVerb(a.Action), Entity: strings.ReplaceAll(a.Entity, "_", " "),
			Summary: auditSummary(a.Before, a.After), Reason: a.Reason,
		})
	}
	render(w, r, views.AuditPage(viewer(r.Context()), projectItem(pa.Project, pa.Role), out))
}

var ist = time.FixedZone("IST", 5*3600+1800)

func auditVerb(action string) string {
	switch action {
	case "create":
		return "created"
	case "update":
		return "changed"
	case "delete":
		return "deleted"
	case "approve":
		return "approved"
	case "reject":
		return "rejected"
	case "import":
		return "imported"
	}
	return action
}

// auditSummary describes a change in one line: the fields that differ for an
// update, or the identifying fields of a created or deleted row.
func auditSummary(before, after []byte) string {
	var b, a map[string]any
	_ = json.Unmarshal(before, &b)
	_ = json.Unmarshal(after, &a)
	skip := map[string]bool{"id": true, "project_id": true, "org_id": true, "created_at": true, "updated_at": true}
	switch {
	case b == nil && a == nil:
		return ""
	case b == nil || a == nil:
		row := a
		if row == nil {
			row = b
		}
		var parts []string
		for _, k := range []string{"code", "name", "description"} {
			if v, ok := row[k]; ok && v != "" {
				parts = append(parts, fmt.Sprint(v))
			}
		}
		return strings.Join(parts, " · ")
	}
	var keys []string
	for k := range a {
		if !skip[k] && fmt.Sprint(a[k]) != fmt.Sprint(b[k]) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s: %s → %s", strings.ReplaceAll(k, "_", " "), auditValue(b[k]), auditValue(a[k])))
	}
	if len(parts) == 0 {
		return "no field changed"
	}
	return strings.Join(parts, "; ")
}

func auditValue(v any) string {
	if v == nil {
		return "—"
	}
	if m, ok := v.(map[string]any); ok { // pgtype / NullUUID shapes
		if valid, ok := m["Valid"].(bool); ok && !valid {
			return "—"
		}
		for _, k := range []string{"UUID", "String", "Time"} {
			if x, ok := m[k]; ok {
				return fmt.Sprint(x)
			}
		}
	}
	return fmt.Sprint(v)
}

// overviewCounts fills the overview stats.
func (s *Server) overviewCounts(r *http.Request, item *views.ProjectItem) error {
	sum, err := s.q.ProjectBOQSummary(r.Context(), currentProject(r.Context()).Project.ID)
	if err != nil {
		return err
	}
	item.CostHeads, item.BOQItems = int(sum.CostHeads), int(sum.BoqItems)
	item.BOQTotal = domain.FormatINR(domain.Paise(sum.BoqTotalPaise))
	return nil
}
