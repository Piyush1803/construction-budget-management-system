package web

import (
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/shopspring/decimal"

	"github.com/piyush1803/construction-budget-management-system/internal/db/dbgen"
	"github.com/piyush1803/construction-budget-management-system/internal/domain"
	"github.com/piyush1803/construction-budget-management-system/internal/web/views"
)

const (
	boqCodeTaken = "Another BOQ item in this project already uses this item number."
	boqInUse     = "This BOQ item is used by the budget, progress or entries and cannot be deleted."
)

func (s *Server) renderBOQ(w http.ResponseWriter, r *http.Request, status int, mutate func(*views.BOQ)) {
	pa := currentProject(r.Context())
	ctx := r.Context()
	heads, err := s.q.ListCostHeads(ctx, pa.Project.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	areas, err := s.q.ListAreas(ctx, pa.Project.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	items, err := s.q.ListBOQItems(ctx, pa.Project.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}

	lock, err := boqLockMessage(ctx, s.q, pa.Project.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	d := views.BOQ{Project: projectItem(pa.Project, pa.Role), CanEdit: canEdit(pa) && lock == "", Locked: lock, Areas: areaOptions(areas, -1)}
	areaName := map[uuid.UUID]string{}
	for _, a := range areas {
		areaName[a.ID] = a.Name
	}
	// Heads in tree order; items grouped under the head they belong to.
	nodes := make([]domain.TreeNode, len(heads))
	for i, h := range heads {
		nodes[i] = domain.TreeNode{ID: h.ID.String(), Parent: parentKey(h.ParentID)}
	}
	byHead := map[uuid.UUID][]dbgen.BoqItem{}
	var total int64
	for _, it := range items {
		byHead[it.CostHeadID] = append(byHead[it.CostHeadID], it)
		total += it.AmountPaise
	}
	for _, fn := range domain.FlattenTree(nodes) {
		h := heads[fn.Index]
		label := h.Code + " " + h.Name
		opt := label
		if fn.Depth > 0 {
			opt = "— " + label
		}
		d.Heads = append(d.Heads, views.Option{Value: h.ID.String(), Label: opt})
		if len(byHead[h.ID]) == 0 {
			continue
		}
		g := views.BOQGroup{Head: label}
		var sub int64
		for _, it := range byHead[h.ID] {
			sub += it.AmountPaise
			g.Items = append(g.Items, views.BOQRow{
				ID: it.ID.String(), Code: it.Code, Description: it.Description, Unit: it.Unit,
				Qty: it.Qty.String(), Rate: domain.FormatINR(domain.Paise(it.RatePaise)),
				Amount: domain.FormatINR(domain.Paise(it.AmountPaise)),
				Area:   areaName[it.AreaID.UUID], DsrRef: it.DsrRef.String,
			})
		}
		g.Subtotal = domain.FormatINR(domain.Paise(sub))
		d.Groups = append(d.Groups, g)
	}
	d.Total = domain.FormatINR(domain.Paise(total))
	if len(heads) > 0 {
		d.New.CostHeadID = r.URL.Query().Get("head")
	}
	if id := r.URL.Query().Get("edit"); id != "" && r.Method == http.MethodGet {
		for _, it := range items {
			if it.ID.String() == id {
				d.EditID = id
				d.Edit = views.BOQForm{
					CostHeadID: it.CostHeadID.String(), AreaID: parentKey(it.AreaID), Code: it.Code,
					Description: it.Description, Unit: it.Unit, Qty: it.Qty.String(),
					Rate: rupeesInput(it.RatePaise), DsrRef: it.DsrRef.String,
				}
			}
		}
	}
	if mutate != nil {
		mutate(&d)
	}
	respond(w, r, status, views.BOQPage(viewer(ctx), d), views.BOQSection(d), "/projects/"+d.Project.ID+"/boq")
}

// rupeesInput shows paise as a plain number for an input: 72000.5 -> "72000.50".
func rupeesInput(p int64) string {
	return decimal.New(p, -2).StringFixed(2)
}

type boqInput struct {
	CostHead          uuid.UUID
	Area              uuid.NullUUID
	Code, Description string
	Unit              string
	Qty               decimal.Decimal
	Rate, Amount      domain.Paise
	DsrRef            pgtype.Text
}

func readBOQForm(r *http.Request) (boqInput, views.BOQForm) {
	f := views.BOQForm{
		CostHeadID: field(r, "cost_head_id"), AreaID: field(r, "area_id"),
		Code: strings.ToUpper(field(r, "code")), Description: field(r, "description"),
		Unit: field(r, "unit"), Qty: field(r, "qty"), Rate: field(r, "rate"), DsrRef: field(r, "dsr_ref"),
		Errors: views.FormErrors{},
	}
	in := boqInput{Code: f.Code, Description: f.Description, Unit: f.Unit}
	head, err := uuid.Parse(f.CostHeadID)
	if err != nil {
		f.Errors["cost_head_id"] = "Choose a cost head."
	}
	in.CostHead = head
	var ok bool
	if in.Area, ok = formUUID(r, "area_id"); !ok {
		f.Errors["area_id"] = "Choose an area from the list."
	}
	if f.Code == "" || len(f.Code) > 20 || strings.ContainsAny(f.Code, " /\\") {
		f.Errors["code"] = "Enter an item number without spaces, like 2.1."
	}
	if f.Description == "" || len(f.Description) > 500 {
		f.Errors["description"] = "Describe the item (up to 500 characters)."
	}
	if f.Unit == "" || len(f.Unit) > 10 {
		f.Errors["unit"] = "Enter a unit, like cum or sqm."
	}
	if in.Qty, err = domain.ParseQty(f.Qty); err != nil {
		f.Errors["qty"] = err.Error()
	}
	if in.Rate, err = domain.ParseRupees(f.Rate); err != nil || in.Rate < 0 {
		f.Errors["rate"] = "Enter a rate in rupees, like 6500 or 6,500.50."
	}
	if len(f.DsrRef) > 30 {
		f.Errors["dsr_ref"] = "Keep the DSR reference under 30 characters."
	}
	in.DsrRef = pgtype.Text{String: f.DsrRef, Valid: f.DsrRef != ""}
	if len(f.Errors) == 0 {
		in.Amount = domain.AmountFromQtyRate(in.Qty, in.Rate)
		if in.Amount < 0 {
			f.Errors["qty"] = "Quantity × rate is too large."
		}
	}
	return in, f
}

func (s *Server) handleBOQ(w http.ResponseWriter, r *http.Request) {
	s.renderBOQ(w, r, http.StatusOK, nil)
}

// boqError puts a save error on the right field of the form.
func boqError(f *views.BOQForm, msg string) {
	switch msg {
	case boqCodeTaken:
		f.Errors["code"] = msg
	case boqInUse:
		f.Errors["cost_head_id"] = "Choose a cost head and area of this project."
	default:
		f.Errors[""] = msg
	}
}

func (s *Server) handleCreateBOQItem(w http.ResponseWriter, r *http.Request) {
	if !parseForm(w, r) {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	pa := currentProject(r.Context())
	in, f := readBOQForm(r)
	if len(f.Errors) > 0 {
		s.renderBOQ(w, r, http.StatusUnprocessableEntity, func(d *views.BOQ) { d.New = f })
		return
	}
	err := s.inTx(r.Context(), func(q *dbgen.Queries) error {
		if err := lockedBOQ(r.Context(), q, pa.Project.ID); err != nil {
			return err
		}
		it, err := q.CreateBOQItem(r.Context(), dbgen.CreateBOQItemParams{
			ProjectID: pa.Project.ID, CostHeadID: in.CostHead, AreaID: in.Area, Code: in.Code,
			Description: in.Description, Unit: in.Unit, Qty: in.Qty, RatePaise: int64(in.Rate),
			AmountPaise: int64(in.Amount), DsrRef: in.DsrRef,
		})
		if err != nil {
			return err
		}
		return audit(r, q, "boq_item", it.ID, "create", nil, it)
	})
	if err != nil {
		// A foreign-key failure here means the head or area is not in this project.
		msg, ok := userMessage(err, boqCodeTaken, boqInUse)
		if !ok {
			s.serverError(w, r, err)
			return
		}
		boqError(&f, msg)
		s.renderBOQ(w, r, http.StatusUnprocessableEntity, func(d *views.BOQ) { d.New = f })
		return
	}
	s.renderBOQ(w, r, http.StatusOK, nil)
}

func (s *Server) handleUpdateBOQItem(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "itemID")
	if !ok || !parseForm(w, r) {
		s.handleNotFound(w, r)
		return
	}
	pa := currentProject(r.Context())
	in, f := readBOQForm(r)
	editState := func(d *views.BOQ) { d.EditID, d.Edit = id.String(), f }
	if len(f.Errors) > 0 {
		s.renderBOQ(w, r, http.StatusUnprocessableEntity, editState)
		return
	}
	err := s.inTx(r.Context(), func(q *dbgen.Queries) error {
		if err := lockedBOQ(r.Context(), q, pa.Project.ID); err != nil {
			return err
		}
		before, err := q.GetBOQItem(r.Context(), dbgen.GetBOQItemParams{ProjectID: pa.Project.ID, ID: id})
		if err != nil {
			return err
		}
		after, err := q.UpdateBOQItem(r.Context(), dbgen.UpdateBOQItemParams{
			ProjectID: pa.Project.ID, ID: id, CostHeadID: in.CostHead, AreaID: in.Area, Code: in.Code,
			Description: in.Description, Unit: in.Unit, Qty: in.Qty, RatePaise: int64(in.Rate),
			AmountPaise: int64(in.Amount), DsrRef: in.DsrRef,
		})
		if err != nil {
			return err
		}
		return audit(r, q, "boq_item", id, "update", before, after)
	})
	if err != nil {
		msg, ok := userMessage(err, boqCodeTaken, boqInUse)
		if !ok {
			s.serverError(w, r, err)
			return
		}
		boqError(&f, msg)
		s.renderBOQ(w, r, http.StatusUnprocessableEntity, editState)
		return
	}
	s.renderBOQ(w, r, http.StatusOK, nil)
}

func (s *Server) handleDeleteBOQItem(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "itemID")
	if !ok {
		s.handleNotFound(w, r)
		return
	}
	pa := currentProject(r.Context())
	err := s.inTx(r.Context(), func(q *dbgen.Queries) error {
		if err := lockedBOQ(r.Context(), q, pa.Project.ID); err != nil {
			return err
		}
		it, err := q.DeleteBOQItem(r.Context(), dbgen.DeleteBOQItemParams{ProjectID: pa.Project.ID, ID: id})
		if err != nil {
			return err
		}
		return audit(r, q, "boq_item", id, "delete", it, nil)
	})
	afterSectionChange(s, w, r, err, boqInUse, s.renderBOQ, func(d *views.BOQ, msg string) { d.Error = msg })
}
