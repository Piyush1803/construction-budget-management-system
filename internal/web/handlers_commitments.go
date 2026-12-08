package web

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/shopspring/decimal"

	"github.com/piyush1803/construction-budget-management-system/internal/db/dbgen"
	"github.com/piyush1803/construction-budget-management-system/internal/domain"
	"github.com/piyush1803/construction-budget-management-system/internal/web/views"
)

// gstInclusive reports whether the project's budget, and so its actual
// cost, includes GST.
func gstInclusive(p dbgen.Project) bool { return p.BudgetBasis != "gst_exclusive" }

func basisLabel(p dbgen.Project) string {
	if gstInclusive(p) {
		return "incl. GST"
	}
	return "excl. GST"
}

// money formats paise, or "" for zero (for optional amounts).
func moneyOrBlank(p int64) string {
	if p == 0 {
		return ""
	}
	return domain.FormatINR(domain.Paise(p))
}

func inr(p int64) string { return domain.FormatINR(domain.Paise(p)) }

// qtyString shows a quantity without trailing zeros: 66.000 -> "66".
func qtyString(d decimal.Decimal) string { return d.String() }

// costRefs are the cost heads, BOQ items, areas and vendors a cost form
// refers to.
type costRefs struct {
	heads     []dbgen.CostHead
	headByID  map[uuid.UUID]dbgen.CostHead
	hasChild  map[uuid.UUID]bool
	items     []dbgen.BoqItem
	itemByID  map[uuid.UUID]dbgen.BoqItem
	areas     []dbgen.Area
	vendors   []dbgen.Vendor
	vendorMap map[uuid.UUID]dbgen.Vendor
}

func loadCostRefs(ctx context.Context, q *dbgen.Queries, p dbgen.Project) (costRefs, error) {
	var c costRefs
	var err error
	if c.heads, err = q.ListCostHeads(ctx, p.ID); err != nil {
		return c, err
	}
	if c.items, err = q.ListBOQItems(ctx, p.ID); err != nil {
		return c, err
	}
	if c.areas, err = q.ListAreas(ctx, p.ID); err != nil {
		return c, err
	}
	if c.vendors, err = q.ListVendors(ctx, p.OrgID); err != nil {
		return c, err
	}
	c.headByID, c.hasChild = map[uuid.UUID]dbgen.CostHead{}, map[uuid.UUID]bool{}
	for _, h := range c.heads {
		c.headByID[h.ID] = h
		if h.ParentID.Valid {
			c.hasChild[h.ParentID.UUID] = true
		}
	}
	c.itemByID = map[uuid.UUID]dbgen.BoqItem{}
	for _, it := range c.items {
		c.itemByID[it.ID] = it
	}
	c.vendorMap = map[uuid.UUID]dbgen.Vendor{}
	for _, v := range c.vendors {
		c.vendorMap[v.ID] = v
	}
	return c, nil
}

func (c costRefs) headLabel(id uuid.UUID) string {
	h := c.headByID[id]
	return h.Code + " " + h.Name
}

// headOptions lists the heads costs can be booked on: those without sub-heads,
// in tree order.
func (c costRefs) headOptions() []views.Option {
	nodes := make([]domain.TreeNode, len(c.heads))
	for i, h := range c.heads {
		nodes[i] = domain.TreeNode{ID: h.ID.String(), Parent: parentKey(h.ParentID)}
	}
	var out []views.Option
	for _, fn := range domain.FlattenTree(nodes) {
		h := c.heads[fn.Index]
		if !c.hasChild[h.ID] {
			out = append(out, views.Option{Value: h.ID.String(), Label: h.Code + " " + h.Name})
		}
	}
	return out
}

func (c costRefs) itemOptions() []views.Option {
	out := make([]views.Option, 0, len(c.items))
	for _, it := range c.items {
		out = append(out, views.Option{Value: it.ID.String(), Label: it.Code + " · " + truncate(it.Description, 50) + " (" + it.Unit + ")"})
	}
	return out
}

func (c costRefs) vendorOptions() []views.Option {
	out := make([]views.Option, 0, len(c.vendors))
	for _, v := range c.vendors {
		out = append(out, views.Option{Value: v.ID.String(), Label: v.Name})
	}
	return out
}

// target is where a commitment or cost entry is booked.
type target struct {
	head uuid.UUID
	item uuid.NullUUID
}

// resolveTarget works out the head from the form: a BOQ item decides its
// head; otherwise the chosen head must be one without sub-heads.
func (c costRefs) resolveTarget(headID, itemID uuid.NullUUID, errs views.FormErrors) target {
	var t target
	if itemID.Valid {
		it, ok := c.itemByID[itemID.UUID]
		if !ok {
			errs["item_id"] = "Choose a BOQ item from the list."
			return t
		}
		if headID.Valid && headID.UUID != it.CostHeadID {
			errs["head_id"] = "This BOQ item belongs to " + c.headLabel(it.CostHeadID) + ". Leave the cost head empty or choose that one."
			return t
		}
		return target{head: it.CostHeadID, item: itemID}
	}
	if !headID.Valid {
		errs["head_id"] = "Choose a cost head or a BOQ item."
		return t
	}
	if _, ok := c.headByID[headID.UUID]; !ok {
		errs["head_id"] = "Choose a cost head from the list."
		return t
	}
	if c.hasChild[headID.UUID] {
		errs["head_id"] = "This head has sub-heads: book the cost on one of them."
		return t
	}
	t.head = headID.UUID
	return t
}

// formDate reads a required yyyy-mm-dd date that is not in the future.
func formDate(s, name string, errs views.FormErrors) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	switch {
	case s == "":
		errs[name] = "Enter the date."
	case err != nil:
		errs[name] = "Enter a date like 2026-04-01."
	case t.Year() < 2000:
		errs[name] = "That date is too far back."
	case t.After(time.Now().In(ist).AddDate(0, 0, 1)):
		errs[name] = "The date cannot be in the future."
	}
	return t
}

func today() string { return time.Now().In(ist).Format(time.DateOnly) }

// optionalUUID reads an optional id field, recording an error if it is not
// a valid id.
func optionalUUID(r *http.Request, name string, errs views.FormErrors) uuid.NullUUID {
	id, ok := formUUID(r, name)
	if !ok {
		errs[name] = "Choose from the list."
	}
	return id
}

// ---- Vendors ----

func (s *Server) renderVendors(w http.ResponseWriter, r *http.Request, status int, mutate func(*views.Vendors)) {
	ctx := r.Context()
	pa := currentProject(ctx)
	vendors, err := s.q.ListVendors(ctx, pa.Project.OrgID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	d := views.Vendors{Project: projectItem(pa.Project, pa.Role), Form: views.VendorForm{Type: "supplier"}}
	for _, v := range vendors {
		d.Rows = append(d.Rows, views.VendorRow{
			ID: v.ID.String(), Name: v.Name, Type: v.Type, GSTIN: v.Gstin.String, PAN: v.Pan.String, Phone: v.Phone.String,
		})
	}
	if mutate != nil {
		mutate(&d)
	}
	respond(w, r, status, views.VendorsPage(viewer(ctx), d), views.VendorsSection(d), "/projects/"+d.Project.ID+"/vendors")
}

func (s *Server) handleVendors(w http.ResponseWriter, r *http.Request) {
	s.renderVendors(w, r, http.StatusOK, nil)
}

func optText(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

func (s *Server) handleCreateVendor(w http.ResponseWriter, r *http.Request) {
	if !parseForm(w, r) {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	pa := currentProject(ctx)
	f := views.VendorForm{
		Name: field(r, "name"), Type: field(r, "type"), GSTIN: field(r, "gstin"), PAN: field(r, "pan"),
		Phone: field(r, "phone"), Errors: views.FormErrors{},
	}
	if f.Name == "" || len(f.Name) > 120 {
		f.Errors["name"] = "Enter the vendor's name (up to 120 characters)."
	}
	switch f.Type {
	case "supplier", "contractor", "thekedar":
	default:
		f.Errors["type"] = "Choose a type."
	}
	gstin, pan, err := domain.CheckTaxIDs(f.GSTIN, f.PAN)
	if err != nil {
		f.Errors["gstin"] = "Check the GSTIN and PAN: " + err.Error() + "."
	}
	if len(f.Phone) > 20 {
		f.Errors["phone"] = "Keep the phone number under 20 characters."
	}
	formState := func(d *views.Vendors) { d.Form = f }
	if len(f.Errors) > 0 {
		s.renderVendors(w, r, http.StatusUnprocessableEntity, formState)
		return
	}
	err = s.inTx(ctx, func(q *dbgen.Queries) error {
		v, err := q.CreateVendor(ctx, dbgen.CreateVendorParams{
			OrgID: pa.Project.OrgID, Name: f.Name, Type: f.Type, Gstin: optText(gstin), Pan: optText(pan), Phone: optText(f.Phone),
		})
		if err != nil {
			return err
		}
		return audit(r, q, "vendor", v.ID, "create", nil, v)
	})
	if err != nil {
		msg, ok := userMessage(err, "A vendor with this name already exists.", "")
		if !ok {
			s.serverError(w, r, err)
			return
		}
		f.Errors[""] = msg
		s.renderVendors(w, r, http.StatusUnprocessableEntity, formState)
		return
	}
	s.renderVendors(w, r, http.StatusOK, nil)
}

// ---- Commitments ----

func newCommitmentForm() views.CommitmentForm {
	return views.CommitmentForm{ClientUUID: uuid.NewString(), Kind: "po", Date: today()}
}

func (s *Server) renderCommitments(w http.ResponseWriter, r *http.Request, status int, mutate func(*views.Commitments)) {
	ctx := r.Context()
	pa := currentProject(ctx)
	refs, err := loadCostRefs(ctx, s.q, pa.Project)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	rows, err := s.q.ListCommitments(ctx, dbgen.ListCommitmentsParams{IncludeGst: gstInclusive(pa.Project), ProjectID: pa.Project.ID})
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	d := views.Commitments{
		Project: projectItem(pa.Project, pa.Role), Basis: basisLabel(pa.Project), Form: newCommitmentForm(),
		Vendors: refs.vendorOptions(), Heads: refs.headOptions(), Items: refs.itemOptions(),
	}
	var open int64
	for _, c := range rows {
		out := int64(domain.Outstanding(domain.Paise(c.AmountPaise), domain.Paise(c.BilledPaise), c.Status))
		open += out
		row := views.CommitmentRow{
			ID: c.ID.String(), Ref: c.RefNo, Kind: c.Kind, Date: c.CommitDate.Format("02 Jan 2006"), Vendor: c.VendorName,
			Head: refs.headLabel(c.CostHeadID), Description: c.Description, Amount: inr(c.AmountPaise),
			Billed: inr(c.BilledPaise), Outstanding: inr(out), Status: c.Status,
		}
		if c.BoqItemID.Valid {
			row.Item = refs.itemByID[c.BoqItemID.UUID].Code
		}
		d.Rows = append(d.Rows, row)
	}
	d.Open = inr(open)
	if mutate != nil {
		mutate(&d)
	}
	respond(w, r, status, views.CommitmentsPage(viewer(ctx), d), views.CommitmentsSection(d), "/projects/"+d.Project.ID+"/commitments")
}

func (s *Server) handleCommitments(w http.ResponseWriter, r *http.Request) {
	s.renderCommitments(w, r, http.StatusOK, nil)
}

func (s *Server) handleCreateCommitment(w http.ResponseWriter, r *http.Request) {
	if !parseForm(w, r) {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	pa := currentProject(ctx)
	u := currentUser(ctx)
	f := views.CommitmentForm{
		ClientUUID: field(r, "client_uuid"), Kind: field(r, "kind"), RefNo: field(r, "ref_no"), Date: field(r, "date"),
		VendorID: field(r, "vendor_id"), HeadID: field(r, "head_id"), ItemID: field(r, "item_id"),
		Description: field(r, "description"), Amount: field(r, "amount"), Errors: views.FormErrors{},
	}
	formState := func(d *views.Commitments) { d.Form = f }
	refs, err := loadCostRefs(ctx, s.q, pa.Project)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	clientID, err := uuid.Parse(f.ClientUUID)
	if err != nil {
		f.Errors[""] = "The form has expired. Reload the page and try again."
	}
	switch f.Kind {
	case "po", "work_order", "labour_contract":
	default:
		f.Errors["kind"] = "Choose a type."
	}
	if f.RefNo == "" || len(f.RefNo) > 40 {
		f.Errors["ref_no"] = "Enter the order number (up to 40 characters)."
	}
	date := formDate(f.Date, "date", f.Errors)
	vendor := optionalUUID(r, "vendor_id", f.Errors)
	if _, ok := refs.vendorMap[vendor.UUID]; !vendor.Valid || !ok {
		f.Errors["vendor_id"] = "Choose the vendor."
	}
	t := refs.resolveTarget(optionalUUID(r, "head_id", f.Errors), optionalUUID(r, "item_id", f.Errors), f.Errors)
	amount, err := domain.ParseRupees(f.Amount)
	if err != nil || amount <= 0 {
		f.Errors["amount"] = "Enter the order value in rupees, like 93,60,000."
	}
	if len(f.Description) > 300 {
		f.Errors["description"] = "Keep the description under 300 characters."
	}
	if len(f.Errors) > 0 {
		s.renderCommitments(w, r, http.StatusUnprocessableEntity, formState)
		return
	}
	err = s.inTx(ctx, func(q *dbgen.Queries) error {
		c, err := q.CreateCommitment(ctx, dbgen.CreateCommitmentParams{
			ProjectID: pa.Project.ID, VendorID: vendor.UUID, CostHeadID: t.head, BoqItemID: t.item, Kind: f.Kind,
			RefNo: f.RefNo, CommitDate: date, Description: f.Description, AmountPaise: int64(amount),
			CreatedBy: nullUUID(u.ID), ClientUuid: clientID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // already saved by an earlier submit of the same form
		}
		if err != nil {
			return err
		}
		return audit(r, q, "commitment", c.ID, "create", nil, c)
	})
	if err != nil {
		msg, ok := userMessage(err, "Another commitment in this project already uses this number.", "Choose a cost head and BOQ item of this project.")
		if !ok {
			s.serverError(w, r, err)
			return
		}
		f.Errors[""] = msg
		s.renderCommitments(w, r, http.StatusUnprocessableEntity, formState)
		return
	}
	s.renderCommitments(w, r, http.StatusOK, nil)
}

// handleCommitmentStatus closes, cancels or reopens a commitment.
func (s *Server) handleCommitmentStatus(status string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(r, "commitmentID")
		if !ok {
			s.handleNotFound(w, r)
			return
		}
		ctx := r.Context()
		pa := currentProject(ctx)
		err := s.inTx(ctx, func(q *dbgen.Queries) error {
			before, err := q.GetCommitment(ctx, dbgen.GetCommitmentParams{ProjectID: pa.Project.ID, ID: id})
			if err != nil {
				return err
			}
			if before.Status == status {
				return nil
			}
			after, err := q.SetCommitmentStatus(ctx, dbgen.SetCommitmentStatusParams{ProjectID: pa.Project.ID, ID: id, Status: status})
			if err != nil {
				return err
			}
			return audit(r, q, "commitment", id, "update", before, after)
		})
		afterSectionChange(s, w, r, err, "", s.renderCommitments, func(d *views.Commitments, msg string) { d.Error = msg })
	}
}
