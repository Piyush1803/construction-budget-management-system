package web

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"github.com/piyush1803/construction-budget-management-system/internal/db/dbgen"
	"github.com/piyush1803/construction-budget-management-system/internal/domain"
	"github.com/piyush1803/construction-budget-management-system/internal/web/views"
)

// costPosition is every head's budget, commitments, actuals and forecast.
type costPosition struct {
	budget    budgetState
	parent    map[string]string // head -> parent ("" at the top)
	hasChild  map[string]bool
	items     []dbgen.ItemProgressRow
	progress  map[uuid.UUID]domain.ItemProgress
	overrides map[string]dbgen.ListForecastOverridesRow
	own       map[string]domain.Forecast // each head's own figures
	rolled    map[string]domain.Forecast // parents include their sub-heads
	ob        map[string]domain.HeadBudget
}

func loadCostPosition(ctx context.Context, q *dbgen.Queries, p dbgen.Project) (costPosition, error) {
	var cp costPosition
	var err error
	if cp.budget, err = loadBudget(ctx, q, p.ID); err != nil {
		return cp, err
	}
	incl := gstInclusive(p)
	actuals, err := q.ActualByHeadItem(ctx, dbgen.ActualByHeadItemParams{IncludeGst: incl, ProjectID: p.ID})
	if err != nil {
		return cp, err
	}
	commitments, err := q.ListCommitments(ctx, dbgen.ListCommitmentsParams{IncludeGst: incl, ProjectID: p.ID})
	if err != nil {
		return cp, err
	}
	if cp.items, err = q.ItemProgress(ctx, p.ID); err != nil {
		return cp, err
	}
	overrides, err := q.ListForecastOverrides(ctx, p.ID)
	if err != nil {
		return cp, err
	}

	itemHead := map[uuid.UUID]uuid.UUID{}
	for _, it := range cp.items {
		itemHead[it.ID] = it.CostHeadID
	}
	// A cost counts against an item only while the item is still on the
	// head it was booked on; otherwise it stays with the head.
	onItem := func(head uuid.UUID, item uuid.NullUUID) (uuid.UUID, bool) {
		if item.Valid && itemHead[item.UUID] == head {
			return item.UUID, true
		}
		return uuid.Nil, false
	}
	heads := map[string]*domain.HeadCost{}
	head := func(id uuid.UUID) *domain.HeadCost {
		k := id.String()
		if heads[k] == nil {
			heads[k] = &domain.HeadCost{}
		}
		return heads[k]
	}
	itemActual, itemOut := map[uuid.UUID]domain.Paise{}, map[uuid.UUID]domain.Paise{}
	for _, a := range actuals {
		head(a.CostHeadID).Actual += domain.Paise(a.ActualPaise)
		if it, ok := onItem(a.CostHeadID, a.BoqItemID); ok {
			itemActual[it] += domain.Paise(a.ActualPaise)
		}
	}
	for _, c := range commitments {
		if c.Status == domain.CommitCancelled {
			continue
		}
		out := domain.Outstanding(domain.Paise(c.AmountPaise), domain.Paise(c.BilledPaise), c.Status)
		h := head(c.CostHeadID)
		h.Committed += domain.Paise(c.AmountPaise)
		h.Outstanding += out
		if it, ok := onItem(c.CostHeadID, c.BoqItemID); ok {
			itemOut[it] += out
		}
	}
	cp.progress = map[uuid.UUID]domain.ItemProgress{}
	for _, it := range cp.items {
		ip := domain.ItemProgress{
			Budget: domain.Paise(it.ObPaise + it.VariationPaise), Qty: it.Qty, Done: it.QtyDone,
			Actual: itemActual[it.ID], Outstanding: itemOut[it.ID],
		}
		cp.progress[it.ID] = ip
		h := head(it.CostHeadID)
		h.Items = append(h.Items, ip)
	}
	cp.overrides = map[string]dbgen.ListForecastOverridesRow{}
	for _, o := range overrides {
		cp.overrides[o.CostHeadID.String()] = o
	}

	cp.parent, cp.hasChild = map[string]string{}, map[string]bool{}
	for _, h := range cp.budget.heads {
		cp.parent[h.ID.String()] = parentKey(h.ParentID)
		if h.ParentID.Valid {
			cp.hasChild[h.ParentID.UUID.String()] = true
		}
	}
	cp.own = map[string]domain.Forecast{}
	for _, h := range cp.budget.heads {
		k := h.ID.String()
		hc := head(h.ID)
		hc.RB = cp.budget.byHead[k].RB
		if o, ok := cp.overrides[k]; ok && !cp.hasChild[k] {
			etc := domain.Paise(o.EtcPaise)
			hc.ManualETC = &etc
		}
		cp.own[k] = domain.ForecastHead(*hc)
	}
	cp.rolled = domain.RollUpForecast(cp.own, cp.parent)
	cp.ob = domain.RollUp(cp.budget.byHead, cp.parent)
	return cp, nil
}

func (cp costPosition) row(h dbgen.CostHead, depth int) views.CostReportRow {
	k := h.ID.String()
	r := costRow(cp.rolled[k], cp.ob[k].OB)
	r.ID, r.Code, r.Name, r.Depth, r.IsContingency, r.IsLeaf = k, h.Code, h.Name, depth, h.IsContingency, !cp.hasChild[k]
	if o, ok := cp.overrides[k]; ok && r.IsLeaf {
		r.OverrideNote = inr(o.EtcPaise) + " by " + o.SetByName + " on " + o.SetAt.In(ist).Format("02 Jan 2006") + ": " + o.Note
	}
	return r
}

// rows is every head in tree order, and the project total.
func (cp costPosition) rows() ([]views.CostReportRow, views.CostReportRow) {
	nodes := make([]domain.TreeNode, len(cp.budget.heads))
	for i, h := range cp.budget.heads {
		nodes[i] = domain.TreeNode{ID: h.ID.String(), Parent: parentKey(h.ParentID)}
	}
	var out []views.CostReportRow
	for _, fn := range domain.FlattenTree(nodes) {
		out = append(out, cp.row(cp.budget.heads[fn.Index], fn.Depth))
	}
	var obTotal domain.Paise
	for _, b := range cp.budget.byHead {
		obTotal += b.OB
	}
	return out, costRow(domain.TotalForecast(cp.own), obTotal)
}

func costRow(f domain.Forecast, ob domain.Paise) views.CostReportRow {
	return views.CostReportRow{
		OB: domain.FormatINR(ob), RB: domain.FormatINR(f.RB), Committed: domain.FormatINR(f.Committed),
		Actual: domain.FormatINR(f.Actual), Outstanding: domain.FormatINR(f.Outstanding),
		ETC: domain.FormatINR(f.ETC), EAC: domain.FormatINR(f.EAC), VAC: domain.FormatINR(f.VAC),
		Consumed: domain.Percent(f.Actual+f.Outstanding, f.RB), Progress: domain.Percent(f.Earned, f.ItemBudget),
		Method: f.Method, Overrun: f.VAC < 0,
	}
}

func (s *Server) renderCostReport(w http.ResponseWriter, r *http.Request, status int, mutate func(*views.CostReport)) {
	ctx := r.Context()
	pa := currentProject(ctx)
	cp, err := loadCostPosition(ctx, s.q, pa.Project)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	d := views.CostReport{
		Project: projectItem(pa.Project, pa.Role), Frozen: cp.budget.frozen != nil, Basis: basisLabel(pa.Project),
		CanOverride: canEdit(pa),
	}
	d.Rows, d.Total = cp.rows()
	if edit := r.URL.Query().Get("edit"); edit != "" && r.Method == http.MethodGet {
		if f, ok := cp.own[edit]; ok && !cp.hasChild[edit] {
			d.EditID = edit
			d.Edit = views.OverrideForm{ETC: rupeesInput(int64(f.ETC))}
			if o, ok := cp.overrides[edit]; ok {
				d.Edit.Note = o.Note
			}
		}
	}
	if mutate != nil {
		mutate(&d)
	}
	respond(w, r, status, views.CostReportPage(viewer(ctx), d), views.CostReportSection(d), "/projects/"+d.Project.ID+"/cost-report")
}

func (s *Server) handleCostReport(w http.ResponseWriter, r *http.Request) {
	s.renderCostReport(w, r, http.StatusOK, nil)
}

// handleSetForecast stores the PM's own estimate to complete for a head.
func (s *Server) handleSetForecast(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "headID")
	if !ok {
		s.handleNotFound(w, r)
		return
	}
	if !parseForm(w, r) {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	pa := currentProject(ctx)
	u := currentUser(ctx)
	f := views.OverrideForm{ETC: field(r, "etc"), Note: field(r, "note"), Errors: views.FormErrors{}}
	etc, err := domain.ParseRupees(f.ETC)
	if err != nil || etc < 0 {
		f.Errors["etc"] = "Enter the cost still to come in rupees, like 33,00,000."
	}
	if f.Note == "" || len(f.Note) > 300 {
		f.Errors["note"] = "Say why (up to 300 characters): it is shown on the report and in the audit log."
	}
	formState := func(d *views.CostReport) { d.EditID, d.Edit = id.String(), f }
	if len(f.Errors) > 0 {
		s.renderCostReport(w, r, http.StatusUnprocessableEntity, formState)
		return
	}
	err = s.inTx(ctx, func(q *dbgen.Queries) error {
		if err := leafHead(ctx, q, pa.Project.ID, id); err != nil {
			return err
		}
		var before any
		if o, err := q.GetForecastOverride(ctx, dbgen.GetForecastOverrideParams{ProjectID: pa.Project.ID, CostHeadID: id}); err == nil {
			before = o
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		after, err := q.UpsertForecastOverride(ctx, dbgen.UpsertForecastOverrideParams{
			ProjectID: pa.Project.ID, CostHeadID: id, EtcPaise: int64(etc), Note: f.Note, SetBy: nullUUID(u.ID),
		})
		if err != nil {
			return err
		}
		return audit(r, q, "forecast", id, "update", before, after)
	})
	if err != nil {
		msg, ok := userMessage(err, "", "That cost head is not part of this project.")
		if !ok {
			s.serverError(w, r, err)
			return
		}
		f.Errors[""] = msg
		s.renderCostReport(w, r, http.StatusUnprocessableEntity, formState)
		return
	}
	s.renderCostReport(w, r, http.StatusOK, nil)
}

// leafHead checks the head is in the project and has no sub-heads: a
// parent's forecast is the sum of its sub-heads'.
func leafHead(ctx context.Context, q *dbgen.Queries, projectID, id uuid.UUID) error {
	heads, err := q.ListCostHeads(ctx, projectID)
	if err != nil {
		return err
	}
	found := false
	for _, h := range heads {
		if h.ID == id {
			found = true
		}
		if h.ParentID.Valid && h.ParentID.UUID == id {
			return invalid("This head has sub-heads: set the forecast on each sub-head.")
		}
	}
	if !found {
		return pgx.ErrNoRows
	}
	return nil
}

func (s *Server) handleClearForecast(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "headID")
	if !ok {
		s.handleNotFound(w, r)
		return
	}
	ctx := r.Context()
	pa := currentProject(ctx)
	err := s.inTx(ctx, func(q *dbgen.Queries) error {
		o, err := q.DeleteForecastOverride(ctx, dbgen.DeleteForecastOverrideParams{ProjectID: pa.Project.ID, CostHeadID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		return audit(r, q, "forecast", id, "delete", o, nil)
	})
	afterSectionChange(s, w, r, err, "", s.renderCostReport, func(d *views.CostReport, msg string) { d.Error = msg })
}

// handleCostHeadDetail shows why a head is where it is: its BOQ items with
// progress, cost per unit against the budget rate, and their forecasts.
func (s *Server) handleCostHeadDetail(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "headID")
	if !ok {
		s.handleNotFound(w, r)
		return
	}
	ctx := r.Context()
	pa := currentProject(ctx)
	cp, err := loadCostPosition(ctx, s.q, pa.Project)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	var head *dbgen.CostHead
	inHead := map[uuid.UUID]bool{}
	for i, h := range cp.budget.heads {
		if h.ID == id {
			head = &cp.budget.heads[i]
		}
		if h.ID == id || (h.ParentID.Valid && h.ParentID.UUID == id) {
			inHead[h.ID] = true
		}
	}
	if head == nil {
		s.handleNotFound(w, r)
		return
	}
	d := views.CostHeadDetail{
		Project: projectItem(pa.Project, pa.Role), Basis: basisLabel(pa.Project), Head: cp.row(*head, 0),
		Rest: "Items with less than 10% measured, and costs not booked on a BOQ item, are forecast with the rest of the head: the larger of its remaining budget and what is ordered but not billed.",
	}
	for _, it := range cp.items {
		if !inHead[it.CostHeadID] {
			continue
		}
		ip := cp.progress[it.ID]
		row := views.ItemForecastRow{
			Code: it.Code, Description: truncate(it.Description, 60), Unit: it.Unit,
			Qty: qtyString(it.Qty), Done: qtyString(it.QtyDone), Progress: qtyPct(it.QtyDone, it.Qty),
			Budget: inr(int64(ip.Budget)), Rate: inr(it.RatePaise), Actual: inr(int64(ip.Actual)),
			Outstanding: inr(int64(ip.Outstanding)), UnitCost: "—", ETC: "with the head", EAC: "—", VAC: "—",
		}
		if it.QtyDone.Sign() > 0 && ip.Actual > 0 {
			unit := decimal.NewFromInt(int64(ip.Actual)).Div(it.QtyDone).Round(0)
			row.UnitCost = inr(unit.IntPart())
			if it.RatePaise > 0 {
				drift := unit.Sub(decimal.NewFromInt(it.RatePaise)).Mul(decimal.NewFromInt(100)).Div(decimal.NewFromInt(it.RatePaise))
				sign := ""
				if drift.Sign() > 0 {
					sign = "+"
				}
				row.Drift = sign + drift.StringFixed(1) + "% vs budget rate"
			}
		}
		if etc, ok := domain.QuantityETC(ip); ok {
			eac := ip.Actual + etc
			row.QtyBased, row.ETC, row.EAC, row.VAC = true, domain.FormatINR(etc), domain.FormatINR(eac), domain.FormatINR(ip.Budget-eac)
			row.Overrun = eac > ip.Budget
		}
		d.Items = append(d.Items, row)
	}
	entries, err := s.q.ListCostEntries(ctx, dbgen.ListCostEntriesParams{ProjectID: pa.Project.ID, MaxRows: 500})
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	for _, e := range entries {
		if inHead[e.CostHeadID] && len(d.Entries) < 20 {
			d.Entries = append(d.Entries, costEntryRow(pa.Project.ID, e))
		}
	}
	render(w, r, views.CostHeadDetailPage(viewer(ctx), d))
}
