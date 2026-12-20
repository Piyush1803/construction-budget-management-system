package web

import (
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/google/uuid"

	"github.com/piyush1803/construction-budget-management-system/internal/auth"
	"github.com/piyush1803/construction-budget-management-system/internal/db/dbgen"
	"github.com/piyush1803/construction-budget-management-system/internal/domain"
	"github.com/piyush1803/construction-budget-management-system/internal/web/views"
)

var levelWords = map[string][2]string{
	domain.LevelCritical: {"critical", "critical"},
	domain.LevelHigh:     {"high", "high"},
	domain.LevelWarn:     {"warning", "warnings"},
}

// alertSummary says "1 high, 2 warnings".
func alertSummary(alerts []alertView) string {
	n := map[string]int{}
	for _, a := range alerts {
		n[a.Level]++
	}
	var parts []string
	for _, l := range []string{domain.LevelCritical, domain.LevelHigh, domain.LevelWarn} {
		if n[l] == 0 {
			continue
		}
		w := levelWords[l][0]
		if n[l] > 1 {
			w = levelWords[l][1]
		}
		parts = append(parts, fmt.Sprintf("%d %s", n[l], w))
	}
	if len(parts) == 0 {
		return "none open"
	}
	return strings.Join(parts, ", ")
}

// view turns the loaded figures into the dashboard page model.
func (d *dashboardData) view(role auth.Role) views.Dashboard {
	t := d.total
	p := "/projects/" + d.project.ID.String()
	v := views.Dashboard{
		Project: projectItem(d.project, role), AsOf: d.asOf.Format("02 Jan 2006"), Basis: basisLabel(d.project),
		Frozen: d.cp.budget.frozen != nil, Seen: len(d.seenAlerts), Charts: d.charts(),
	}
	vacNote, vacTone := "on budget", ""
	switch {
	case t.VAC < 0:
		vacNote, vacTone = domain.FormatINRCompact(-t.VAC)+" over budget ("+domain.Percent(-t.VAC, t.RB)+")", "bad"
	case t.VAC > 0:
		vacNote, vacTone = domain.FormatINRCompact(t.VAC)+" under budget", "good"
	}
	alertTone := ""
	if len(d.openAlerts) > 0 {
		alertTone = "bad"
	}
	v.KPIs = []views.KPI{
		{Label: "Revised budget", Value: domain.FormatINRCompact(t.RB), Note: "original " + domain.FormatINRCompact(d.obTotal), TestID: "kpi-rb"},
		{Label: "Forecast at completion", Value: domain.FormatINRCompact(t.EAC), Note: vacNote, Tone: vacTone, TestID: "kpi-eac"},
		{Label: "Spent to date", Value: domain.FormatINRCompact(t.Actual), Note: "orders placed " + domain.FormatINRCompact(t.Committed), TestID: "kpi-actual"},
		{Label: "Work done", Value: domain.Percent(t.Earned, t.ItemBudget), Note: domain.Percent(t.Actual, t.RB) + " of the budget spent", TestID: "kpi-progress"},
		{Label: "Open alerts", Value: fmt.Sprint(len(d.openAlerts)), Note: alertSummary(d.openAlerts), Tone: alertTone, TestID: "kpi-alerts"},
	}
	v.WorkDonePct, v.WorkDoneLabel = domain.GaugePercent(t.Earned, t.ItemBudget), domain.Percent(t.Earned, t.ItemBudget)
	v.SpentPct, v.SpentLabel = domain.GaugePercent(t.Actual, t.RB), domain.Percent(t.Actual, t.RB)
	for _, a := range d.openAlerts {
		v.Open = append(v.Open, views.AttentionItem{Level: a.Level, Title: a.Title, Why: a.Why, Link: a.Link})
	}
	for _, h := range d.top {
		f := d.cp.rolled[h.ID.String()]
		if f.VAC == 0 || h.IsContingency {
			continue
		}
		hl := views.HeadLine{Code: h.Code, Name: h.Name, Link: p + "/cost-report/" + h.ID.String(), Over: f.VAC < 0}
		if hl.Over {
			hl.VAC, hl.Pct = domain.FormatINRCompact(-f.VAC)+" over", domain.Percent(-f.VAC, f.RB)
			v.Overruns = append(v.Overruns, hl)
		} else {
			hl.VAC, hl.Pct = domain.FormatINRCompact(f.VAC)+" under", domain.Percent(f.VAC, f.RB)
			v.Savings = append(v.Savings, hl)
		}
	}
	sortByVAC := func(s []views.HeadLine, over bool) {
		vac := map[string]domain.Paise{}
		for _, h := range d.top {
			vac[h.Code] = d.cp.rolled[h.ID.String()].VAC
		}
		sort.SliceStable(s, func(i, j int) bool {
			if over {
				return vac[s[i].Code] < vac[s[j].Code]
			}
			return vac[s[i].Code] > vac[s[j].Code]
		})
	}
	sortByVAC(v.Overruns, true)
	sortByVAC(v.Savings, false)
	return v
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pa := currentProject(ctx)
	d, err := loadDashboard(ctx, s.q, pa.Project, todayIST())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	render(w, r, views.DashboardPage(viewer(ctx), d.view(pa.Role)))
}

// handlePortfolio is the owner's page across projects (chart 1): KPI cards
// and a table of every project the user manages.
func (s *Server) handlePortfolio(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := currentUser(ctx)
	type managed struct {
		p    dbgen.Project
		role auth.Role
	}
	var ps []managed
	if u.IsAdmin {
		all, err := s.q.ListProjectsInOrg(ctx, u.OrgID)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		for _, p := range all {
			ps = append(ps, managed{p, auth.RoleAdmin})
		}
	} else {
		rows, err := s.q.ListProjectsForMember(ctx, u.ID)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		for _, row := range rows {
			if role := auth.Role(row.Role); role.In(auth.Managers...) {
				ps = append(ps, managed{projectFromListRow(row), role})
			}
		}
	}
	ids := make([]uuid.UUID, len(ps))
	for i, m := range ps {
		ids[i] = m.p.ID
	}
	counts, err := s.q.AlertCountsByProject(ctx, ids)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	open := map[uuid.UUID][]alertView{}
	for _, c := range counts {
		if c.Status == "open" {
			for range c.N {
				open[c.ProjectID] = append(open[c.ProjectID], alertView{Level: c.Level})
			}
		}
	}
	var page views.Portfolio
	var tot domain.Forecast
	var openTotal []alertView
	for _, m := range ps {
		cp, err := loadCostPosition(ctx, s.q, m.p)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		f := domain.TotalForecast(cp.own)
		tot = tot.Add(f)
		openTotal = append(openTotal, open[m.p.ID]...)
		row := views.PortfolioRow{
			ID: m.p.ID.String(), Code: m.p.Code, Name: m.p.Name, Location: m.p.Location, HasBudget: f.RB > 0,
			RB: domain.FormatINRCompact(f.RB), EAC: domain.FormatINRCompact(f.EAC), VAC: domain.FormatINRCompact(f.VAC),
			Progress: domain.Percent(f.Earned, f.ItemBudget), Over: f.VAC < 0,
			OpenAlerts: fmt.Sprint(len(open[m.p.ID])), OpenAlertsNote: alertSummary(open[m.p.ID]),
		}
		page.Rows = append(page.Rows, row)
	}
	vacTone := ""
	if tot.VAC < 0 {
		vacTone = "bad"
	}
	page.KPIs = []views.KPI{
		{Label: "Projects", Value: fmt.Sprint(len(ps)), TestID: "kpi-projects"},
		{Label: "Revised budget", Value: domain.FormatINRCompact(tot.RB), TestID: "kpi-rb"},
		{Label: "Forecast at completion", Value: domain.FormatINRCompact(tot.EAC), Note: "variance " + domain.FormatINRCompact(tot.VAC), Tone: vacTone, TestID: "kpi-eac"},
		{Label: "Spent to date", Value: domain.FormatINRCompact(tot.Actual), Note: domain.Percent(tot.Earned, tot.ItemBudget) + " of the work done", TestID: "kpi-actual"},
		{Label: "Open alerts", Value: fmt.Sprint(len(openTotal)), Note: alertSummary(openTotal), TestID: "kpi-alerts"},
	}
	render(w, r, views.PortfolioPage(viewer(ctx), page))
}
