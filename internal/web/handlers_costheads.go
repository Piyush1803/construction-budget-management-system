package web

import (
	"net/http"
	"strings"

	"github.com/a-h/templ"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/piyush1803/construction-budget-management-system/internal/auth"
	"github.com/piyush1803/construction-budget-management-system/internal/db/dbgen"
	"github.com/piyush1803/construction-budget-management-system/internal/domain"
	"github.com/piyush1803/construction-budget-management-system/internal/web/views"
)

// respond answers a section request. HTMX gets the section alone; a plain
// browser gets the full page, or a redirect after a successful POST.
func respond(w http.ResponseWriter, r *http.Request, status int, page, section templ.Component, pageURL string) {
	switch {
	case isHTMX(r):
		renderStatus(w, r, status, section)
	case r.Method == http.MethodPost && status == http.StatusOK:
		http.Redirect(w, r, pageURL, http.StatusSeeOther)
	default:
		renderStatus(w, r, status, page)
	}
}

func canEdit(pa projectAccess) bool { return pa.Role.In(auth.Managers...) }

func newCostHeadForm() views.CostHeadForm {
	return views.CostHeadForm{WarnPct: "80", HighPct: "95", TolerancePct: "2"}
}

// renderCostHeads builds the cost-head section; mutate sets form state.
func (s *Server) renderCostHeads(w http.ResponseWriter, r *http.Request, status int, mutate func(*views.CostHeads)) {
	pa := currentProject(r.Context())
	heads, err := s.q.ListCostHeads(r.Context(), pa.Project.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	items, err := s.q.ListBOQItems(r.Context(), pa.Project.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	own := map[uuid.UUID]int64{}
	var total int64
	for _, it := range items {
		own[it.CostHeadID] += it.AmountPaise
		total += it.AmountPaise
	}
	rolled := map[uuid.UUID]int64{}
	for _, h := range heads {
		rolled[h.ID] += own[h.ID]
		if h.ParentID.Valid {
			rolled[h.ParentID.UUID] += own[h.ID]
		}
	}

	d := views.CostHeads{
		Project: projectItem(pa.Project, pa.Role), CanEdit: canEdit(pa),
		New: newCostHeadForm(), Total: domain.FormatINR(domain.Paise(total)),
	}
	nodes := make([]domain.TreeNode, len(heads))
	for i, h := range heads {
		nodes[i] = domain.TreeNode{ID: h.ID.String(), Parent: parentKey(h.ParentID)}
	}
	flat := domain.FlattenTree(nodes)
	ids, parents := make([]string, len(flat)), make([]string, len(flat))
	for k, fn := range flat {
		ids[k], parents[k] = nodes[fn.Index].ID, nodes[fn.Index].Parent
	}
	first, last := siblingEnds(ids, parents)
	for _, fn := range flat {
		h := heads[fn.Index]
		d.Rows = append(d.Rows, views.CostHeadRow{
			ID: h.ID.String(), Code: h.Code, Name: h.Name, NameHi: h.NameHi,
			WarnPct: pct(h.WarnPct), HighPct: pct(h.HighPct), TolerancePct: pct(h.ForecastTolerancePct),
			IsContingency: h.IsContingency, Depth: fn.Depth,
			BOQTotal: domain.FormatINR(domain.Paise(rolled[h.ID])),
			First:    first[h.ID.String()], Last: last[h.ID.String()],
		})
		if !h.ParentID.Valid {
			d.Parents = append(d.Parents, views.Option{Value: h.ID.String(), Label: h.Code + " " + h.Name})
		}
	}
	if id := r.URL.Query().Get("edit"); id != "" && r.Method == http.MethodGet {
		for _, h := range heads {
			if h.ID.String() == id {
				d.EditID = id
				d.Edit = views.CostHeadForm{
					Code: h.Code, Name: h.Name, NameHi: h.NameHi, WarnPct: pct(h.WarnPct),
					HighPct: pct(h.HighPct), TolerancePct: pct(h.ForecastTolerancePct), IsContingency: h.IsContingency,
				}
			}
		}
	}
	if mutate != nil {
		mutate(&d)
	}
	respond(w, r, status, views.CostHeadsPage(viewer(r.Context()), d), views.CostHeadsSection(d), "/projects/"+d.Project.ID+"/cost-heads")
}

// siblingEnds reports, for each id, whether it is the first and the last
// among the ids sharing its parent. ids and parents are in display order.
func siblingEnds(ids, parents []string) (first, last map[string]bool) {
	first, last = map[string]bool{}, map[string]bool{}
	seen := map[string]bool{}
	lastOf := map[string]string{}
	for i, id := range ids {
		if !seen[parents[i]] {
			first[id], seen[parents[i]] = true, true
		}
		lastOf[parents[i]] = id
	}
	for _, id := range lastOf {
		last[id] = true
	}
	return first, last
}

func parentKey(p uuid.NullUUID) string {
	if !p.Valid {
		return ""
	}
	return p.UUID.String()
}

func pct(d decimal.Decimal) string { return d.String() }

type costHeadInput struct {
	Code, Name, NameHi string
	Warn, High, Tol    decimal.Decimal
	IsContingency      bool
}

func readCostHeadForm(r *http.Request) (costHeadInput, views.CostHeadForm) {
	f := views.CostHeadForm{
		ParentID: field(r, "parent_id"), Code: strings.ToUpper(field(r, "code")), Name: field(r, "name"),
		NameHi: field(r, "name_hi"), WarnPct: field(r, "warn_pct"), HighPct: field(r, "high_pct"),
		TolerancePct: field(r, "tolerance_pct"), IsContingency: r.PostFormValue("is_contingency") != "",
		Errors: views.FormErrors{},
	}
	in := costHeadInput{Code: f.Code, Name: f.Name, NameHi: f.NameHi, IsContingency: f.IsContingency}
	if f.Code == "" || len(f.Code) > 20 || strings.ContainsAny(f.Code, " /\\") {
		f.Errors["code"] = "Enter a short code without spaces, like CIV."
	}
	if f.Name == "" || len(f.Name) > 120 {
		f.Errors["name"] = "Enter a name."
	}
	if len(f.NameHi) > 120 {
		f.Errors["name_hi"] = "Keep the Hindi name under 120 characters."
	}
	var err error
	if in.Warn, err = domain.ParsePct(f.WarnPct); err != nil {
		f.Errors["warn_pct"] = err.Error()
	}
	if in.High, err = domain.ParsePct(f.HighPct); err != nil {
		f.Errors["high_pct"] = err.Error()
	}
	if in.Tol, err = domain.ParsePct(f.TolerancePct); err != nil {
		f.Errors["tolerance_pct"] = err.Error()
	}
	if len(f.Errors) == 0 {
		if err := domain.CheckThresholds(in.Warn, in.High, in.Tol); err != nil {
			f.Errors["warn_pct"] = err.Error()
		}
	}
	return in, f
}

const (
	costHeadCodeTaken = "Another cost head in this project already uses this code."
	costHeadInUse     = "This cost head still has sub-heads, BOQ items or entries. Move or remove them first."
)

func (s *Server) handleCostHeads(w http.ResponseWriter, r *http.Request) {
	s.renderCostHeads(w, r, http.StatusOK, nil)
}

func (s *Server) handleCreateCostHead(w http.ResponseWriter, r *http.Request) {
	if !parseForm(w, r) {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	pa := currentProject(r.Context())
	in, f := readCostHeadForm(r)
	parent, ok := formUUID(r, "parent_id")
	if !ok {
		f.Errors["parent_id"] = "Choose a parent from the list."
	}
	if len(f.Errors) > 0 {
		s.renderCostHeads(w, r, http.StatusUnprocessableEntity, func(d *views.CostHeads) { d.New = f })
		return
	}
	err := s.inTx(r.Context(), func(q *dbgen.Queries) error {
		if parent.Valid {
			p, err := q.GetCostHead(r.Context(), dbgen.GetCostHeadParams{ProjectID: pa.Project.ID, ID: parent.UUID})
			if err != nil {
				return invalid("That parent cost head does not exist.")
			}
			if p.ParentID.Valid {
				return invalid("Cost heads have two levels: a sub-head cannot have its own sub-heads.")
			}
		}
		h, err := q.CreateCostHead(r.Context(), dbgen.CreateCostHeadParams{
			ProjectID: pa.Project.ID, ParentID: parent, Code: in.Code, Name: in.Name, NameHi: in.NameHi,
			WarnPct: in.Warn, HighPct: in.High, ForecastTolerancePct: in.Tol, IsContingency: in.IsContingency,
		})
		if err != nil {
			return err
		}
		return audit(r, q, "cost_head", h.ID, "create", nil, h)
	})
	if err != nil {
		msg, ok := userMessage(err, costHeadCodeTaken, costHeadInUse)
		if !ok {
			s.serverError(w, r, err)
			return
		}
		if msg == costHeadCodeTaken {
			f.Errors["code"] = msg
		} else {
			f.Errors[""] = msg
		}
		s.renderCostHeads(w, r, http.StatusUnprocessableEntity, func(d *views.CostHeads) { d.New = f })
		return
	}
	s.renderCostHeads(w, r, http.StatusOK, nil)
}

func (s *Server) handleUpdateCostHead(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "headID")
	if !ok || !parseForm(w, r) {
		s.handleNotFound(w, r)
		return
	}
	pa := currentProject(r.Context())
	in, f := readCostHeadForm(r)
	editState := func(d *views.CostHeads) { d.EditID, d.Edit = id.String(), f }
	if len(f.Errors) > 0 {
		s.renderCostHeads(w, r, http.StatusUnprocessableEntity, editState)
		return
	}
	err := s.inTx(r.Context(), func(q *dbgen.Queries) error {
		before, err := q.GetCostHead(r.Context(), dbgen.GetCostHeadParams{ProjectID: pa.Project.ID, ID: id})
		if err != nil {
			return err
		}
		after, err := q.UpdateCostHead(r.Context(), dbgen.UpdateCostHeadParams{
			ProjectID: pa.Project.ID, ID: id, Code: in.Code, Name: in.Name, NameHi: in.NameHi,
			WarnPct: in.Warn, HighPct: in.High, ForecastTolerancePct: in.Tol, IsContingency: in.IsContingency,
		})
		if err != nil {
			return err
		}
		return audit(r, q, "cost_head", id, "update", before, after)
	})
	if err != nil {
		msg, ok := userMessage(err, costHeadCodeTaken, costHeadInUse)
		if !ok {
			s.serverError(w, r, err)
			return
		}
		if msg == costHeadCodeTaken {
			f.Errors["code"] = msg
		} else {
			f.Errors[""] = msg
		}
		s.renderCostHeads(w, r, http.StatusUnprocessableEntity, editState)
		return
	}
	s.renderCostHeads(w, r, http.StatusOK, nil)
}

func (s *Server) handleMoveCostHead(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "headID")
	if !ok || !parseForm(w, r) {
		s.handleNotFound(w, r)
		return
	}
	pa := currentProject(r.Context())
	up := r.PostFormValue("dir") == "up"
	err := s.inTx(r.Context(), func(q *dbgen.Queries) error {
		heads, err := q.ListCostHeads(r.Context(), pa.Project.ID)
		if err != nil {
			return err
		}
		var moved *dbgen.CostHead
		for i := range heads {
			if heads[i].ID == id {
				moved = &heads[i]
			}
		}
		if moved == nil {
			return invalid("That cost head no longer exists. Reload the page.")
		}
		var ids []string
		for _, h := range heads {
			if h.ParentID == moved.ParentID {
				ids = append(ids, h.ID.String())
			}
		}
		order, changed := domain.MoveSibling(ids, id.String(), up)
		if !changed {
			return nil
		}
		before := *moved
		for i, sid := range order {
			sort := int32((i + 1) * 10)
			if err := q.SetCostHeadSort(r.Context(), dbgen.SetCostHeadSortParams{
				ProjectID: pa.Project.ID, ID: uuid.MustParse(sid), Sort: sort,
			}); err != nil {
				return err
			}
			if sid == id.String() {
				moved.Sort = sort
			}
		}
		return auditMove(r, q, "cost_head", id, up, before, *moved)
	})
	afterSectionChange(s, w, r, err, costHeadInUse, s.renderCostHeads, func(d *views.CostHeads, msg string) { d.Error = msg })
}

func (s *Server) handleDeleteCostHead(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "headID")
	if !ok {
		s.handleNotFound(w, r)
		return
	}
	pa := currentProject(r.Context())
	err := s.inTx(r.Context(), func(q *dbgen.Queries) error {
		h, err := q.DeleteCostHead(r.Context(), dbgen.DeleteCostHeadParams{ProjectID: pa.Project.ID, ID: id})
		if err != nil {
			return err
		}
		return audit(r, q, "cost_head", id, "delete", h, nil)
	})
	afterSectionChange(s, w, r, err, costHeadInUse, s.renderCostHeads, func(d *views.CostHeads, msg string) { d.Error = msg })
}

// afterSectionChange re-renders a section after a move or delete, showing a
// user error at the top of the section (409) or logging a real fault.
func afterSectionChange[D any](s *Server, w http.ResponseWriter, r *http.Request, err error, inUse string,
	render func(http.ResponseWriter, *http.Request, int, func(*D)), setErr func(*D, string)) {
	if err == nil {
		render(w, r, http.StatusOK, nil)
		return
	}
	msg, ok := userMessage(err, inUse, inUse)
	if !ok {
		s.serverError(w, r, err)
		return
	}
	render(w, r, http.StatusConflict, func(d *D) { setErr(d, msg) })
}

func auditMove(r *http.Request, q *dbgen.Queries, entity string, id uuid.UUID, up bool, before, after any) error {
	pa := currentProject(r.Context())
	reason := "moved down"
	if up {
		reason = "moved up"
	}
	return writeAudit(r.Context(), q, auditEntry{
		OrgID: pa.Project.OrgID, ProjectID: pa.Project.ID, Entity: entity, EntityID: id,
		Action: "update", Reason: reason, Before: before, After: after,
	})
}
