package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/piyush1803/construction-budget-management-system/internal/auth"
	"github.com/piyush1803/construction-budget-management-system/internal/db/dbgen"
	"github.com/piyush1803/construction-budget-management-system/internal/domain"
	"github.com/piyush1803/construction-budget-management-system/internal/web/views"
)

// boqLockMessage returns why the BOQ cannot change ("" when it can): once
// the original budget is approved, the BOQ it was copied from is frozen.
func boqLockMessage(ctx context.Context, q *dbgen.Queries, projectID uuid.UUID) (string, error) {
	v, err := q.GetOriginalBudget(ctx, projectID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("The original budget was approved on %s, so the BOQ is locked. Change the budget with a variation or a transfer on the Budget page.",
		v.ApprovedAt.Time.In(ist).Format("02 Jan 2006")), nil
}

// lockedBOQ checks the lock inside a write transaction, after LockProject.
func lockedBOQ(ctx context.Context, q *dbgen.Queries, projectID uuid.UUID) error {
	if err := q.LockProject(ctx, projectID); err != nil {
		return err
	}
	msg, err := boqLockMessage(ctx, q, projectID)
	if err != nil {
		return err
	}
	if msg != "" {
		return invalid(msg)
	}
	return nil
}

// budgetState is everything needed to compute budgets for a project.
type budgetState struct {
	heads   []dbgen.CostHead
	frozen  *dbgen.BudgetVersion
	changes []dbgen.ListBudgetChangesRow
	byHead  map[string]domain.HeadBudget // per head, not rolled up
}

func loadBudget(ctx context.Context, q *dbgen.Queries, projectID uuid.UUID) (budgetState, error) {
	var st budgetState
	var err error
	if st.heads, err = q.ListCostHeads(ctx, projectID); err != nil {
		return st, err
	}
	v, err := q.GetOriginalBudget(ctx, projectID)
	switch {
	case err == nil:
		st.frozen = &v
	case !errors.Is(err, pgx.ErrNoRows):
		return st, err
	}
	ob := map[string]domain.Paise{}
	if st.frozen != nil {
		lines, err := q.OriginalBudgetByHead(ctx, projectID)
		if err != nil {
			return st, err
		}
		for _, l := range lines {
			ob[l.CostHeadID.String()] = domain.Paise(l.AmountPaise)
		}
	}
	if st.changes, err = q.ListBudgetChanges(ctx, projectID); err != nil {
		return st, err
	}
	changes := make([]domain.BudgetChange, 0, len(st.changes))
	for _, c := range st.changes {
		changes = append(changes, domain.BudgetChange{
			Type: c.Type, From: parentKey(c.FromCostHeadID), To: c.ToCostHeadID.String(),
			Amount: domain.Paise(c.AmountPaise), Status: c.Status,
		})
	}
	st.byHead = domain.RevisedBudget(ob, changes)
	return st, nil
}

func budgetRow(b domain.HeadBudget) views.BudgetRow {
	f := func(p domain.Paise) string {
		if p == 0 {
			return "—"
		}
		return domain.FormatINR(p)
	}
	return views.BudgetRow{
		OB: domain.FormatINR(b.OB), Variations: f(b.Variations), In: f(b.TransfersIn), Out: f(b.TransfersOut),
		RB: domain.FormatINR(b.RB), Pending: f(b.Pending),
	}
}

func (s *Server) renderBudget(w http.ResponseWriter, r *http.Request, status int, mutate func(*views.Budget)) {
	ctx := r.Context()
	pa := currentProject(ctx)
	st, err := loadBudget(ctx, s.q, pa.Project.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	sum, err := s.q.ProjectBOQSummary(ctx, pa.Project.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	d := views.Budget{
		Project:  projectItem(pa.Project, pa.Role),
		Frozen:   st.frozen != nil,
		BOQTotal: domain.FormatINR(domain.Paise(sum.BoqTotalPaise)),
		Form:     views.ChangeForm{ClientUUID: uuid.NewString(), Type: domain.Variation},
	}
	isApprover := pa.Role.In(auth.Approvers...)
	d.CanFreeze = !d.Frozen && isApprover
	d.CanRequest = d.Frozen && pa.Role.In(auth.Managers...)
	d.CanDecide = isApprover
	if st.frozen != nil {
		d.FrozenInfo = "Original budget approved on " + st.frozen.ApprovedAt.Time.In(ist).Format("02 Jan 2006") +
			". Revised = original + approved variations + transfers in − transfers out."
	}

	parent := map[string]string{}
	nodes := make([]domain.TreeNode, len(st.heads))
	label := map[string]string{}
	for i, h := range st.heads {
		id := h.ID.String()
		nodes[i] = domain.TreeNode{ID: id, Parent: parentKey(h.ParentID)}
		parent[id] = parentKey(h.ParentID)
		label[id] = h.Code + " " + h.Name
	}
	rolled := domain.RollUp(st.byHead, parent)
	for _, fn := range domain.FlattenTree(nodes) {
		h := st.heads[fn.Index]
		row := budgetRow(rolled[h.ID.String()])
		row.ID, row.Code, row.Name, row.Depth, row.IsContingency = h.ID.String(), h.Code, h.Name, fn.Depth, h.IsContingency
		d.Rows = append(d.Rows, row)
		d.Heads = append(d.Heads, views.Option{Value: h.ID.String(), Label: label[h.ID.String()]})
	}
	d.Total = budgetRow(domain.Total(st.byHead))
	for _, c := range st.changes {
		row := views.ChangeRow{
			ID: c.ID.String(), Type: changeTypeLabel(c.Type, c.AmountPaise), Ref: c.RefNo,
			To: label[c.ToCostHeadID.String()], Amount: domain.FormatINR(domain.Paise(c.AmountPaise)),
			Reason: c.Reason, Status: c.Status, RequestedBy: c.RequestedByName, DecidedBy: c.DecidedByName,
			When: c.CreatedAt.In(ist).Format("02 Jan 2006"),
		}
		if c.FromCostHeadID.Valid {
			row.From = label[c.FromCostHeadID.UUID.String()]
		}
		d.Changes = append(d.Changes, row)
	}
	if mutate != nil {
		mutate(&d)
	}
	respond(w, r, status, views.BudgetPage(viewer(ctx), d), views.BudgetSection(d), "/projects/"+d.Project.ID+"/budget")
}

func changeTypeLabel(t string, amount int64) string {
	switch {
	case t == domain.Transfer:
		return "Transfer"
	case amount < 0:
		return "Omission"
	}
	return "Variation"
}

func (s *Server) handleBudget(w http.ResponseWriter, r *http.Request) {
	s.renderBudget(w, r, http.StatusOK, nil)
}

// handleFreezeBudget approves the original budget: version 1 is a copy of
// the BOQ as it stands now.
func (s *Server) handleFreezeBudget(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pa := currentProject(ctx)
	u := currentUser(ctx)
	err := s.inTx(ctx, func(q *dbgen.Queries) error {
		if err := lockedBOQ(ctx, q, pa.Project.ID); err != nil {
			return err
		}
		sum, err := q.ProjectBOQSummary(ctx, pa.Project.ID)
		if err != nil {
			return err
		}
		if sum.BoqItems == 0 {
			return invalid("Add BOQ items before approving the original budget. Lump sums such as contingency can be BOQ items with unit LS.")
		}
		v, err := q.CreateOriginalBudget(ctx, dbgen.CreateOriginalBudgetParams{ProjectID: pa.Project.ID, ApprovedBy: nullUUID(u.ID)})
		if err != nil {
			return err
		}
		n, err := q.SnapshotBOQIntoBudget(ctx, dbgen.SnapshotBOQIntoBudgetParams{VersionID: v.ID, ProjectID: pa.Project.ID})
		if err != nil {
			return err
		}
		return audit(r, q, "budget_version", v.ID, "approve", nil, map[string]any{
			"label": v.Label, "version_no": v.VersionNo, "lines": n, "total_paise": sum.BoqTotalPaise,
		})
	})
	s.afterBudgetChange(w, r, err)
}

func (s *Server) afterBudgetChange(w http.ResponseWriter, r *http.Request, err error) {
	afterSectionChange(s, w, r, err, "That cost head is not part of this project.", s.renderBudget,
		func(d *views.Budget, msg string) { d.Error = msg })
}

func (s *Server) handleRequestChange(w http.ResponseWriter, r *http.Request) {
	if !parseForm(w, r) {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	pa := currentProject(ctx)
	u := currentUser(ctx)
	f := views.ChangeForm{
		ClientUUID: field(r, "client_uuid"), Type: field(r, "type"), From: field(r, "from_head"),
		To: field(r, "to_head"), Amount: field(r, "amount"), Reason: field(r, "reason"), RefNo: field(r, "ref_no"),
		Errors: views.FormErrors{},
	}
	clientID, err := uuid.Parse(f.ClientUUID)
	if err != nil {
		f.Errors[""] = "The form has expired. Reload the page and try again."
	}
	if f.Type != domain.Variation && f.Type != domain.Transfer {
		f.Errors["type"] = "Choose variation or transfer."
	}
	to, ok := formUUID(r, "to_head")
	if !ok || !to.Valid {
		f.Errors["to_head"] = "Choose the cost head."
	}
	from, ok := formUUID(r, "from_head")
	if !ok {
		f.Errors["from_head"] = "Choose a cost head from the list."
	}
	if f.Type == domain.Transfer && !from.Valid {
		f.Errors["from_head"] = "A transfer needs a head to take the budget from."
	}
	if f.Type == domain.Variation {
		from = uuid.NullUUID{}
	}
	amount, err := domain.ParseRupees(f.Amount)
	switch {
	case err != nil:
		f.Errors["amount"] = "Enter an amount in rupees, like 2,50,000."
	case amount == 0:
		f.Errors["amount"] = "The amount cannot be zero."
	case f.Type == domain.Transfer && amount < 0:
		f.Errors["amount"] = "A transfer amount must be positive: choose the heads the other way round."
	}
	if f.Reason == "" || len(f.Reason) > 500 {
		f.Errors["reason"] = "Give the reason (up to 500 characters): it is shown to the approver and in the audit log."
	}
	if len(f.RefNo) > 40 {
		f.Errors["ref_no"] = "Keep the reference under 40 characters."
	}
	formState := func(d *views.Budget) { d.Form = f }
	if len(f.Errors) > 0 {
		s.renderBudget(w, r, http.StatusUnprocessableEntity, formState)
		return
	}
	err = s.inTx(ctx, func(q *dbgen.Queries) error {
		if _, err := q.GetOriginalBudget(ctx, pa.Project.ID); errors.Is(err, pgx.ErrNoRows) {
			return invalid("Approve the original budget before requesting changes.")
		} else if err != nil {
			return err
		}
		c, err := q.CreateBudgetChange(ctx, dbgen.CreateBudgetChangeParams{
			ProjectID: pa.Project.ID, Type: f.Type, RefNo: f.RefNo, FromCostHeadID: from, ToCostHeadID: to.UUID,
			AmountPaise: int64(amount), Reason: f.Reason, RequestedBy: nullUUID(u.ID), ClientUuid: clientID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // the same form was already submitted: nothing to do
		}
		if err != nil {
			return err
		}
		return audit(r, q, "budget_change", c.ID, "create", nil, c)
	})
	if err != nil {
		msg, ok := userMessage(err, "This request was already sent.", "Choose cost heads of this project.")
		if !ok {
			s.serverError(w, r, err)
			return
		}
		f.Errors[""] = msg
		s.renderBudget(w, r, http.StatusUnprocessableEntity, formState)
		return
	}
	s.renderBudget(w, r, http.StatusOK, nil)
}

// handleDecideChange approves or rejects a pending change. Approval
// re-checks the change against the budget as it stands, with the project
// locked so two approvals cannot both spend the same headroom.
func (s *Server) handleDecideChange(approve bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(r, "changeID")
		if !ok {
			s.handleNotFound(w, r)
			return
		}
		ctx := r.Context()
		pa := currentProject(ctx)
		u := currentUser(ctx)
		err := s.inTx(ctx, func(q *dbgen.Queries) error {
			if err := q.LockProject(ctx, pa.Project.ID); err != nil {
				return err
			}
			c, err := q.GetBudgetChange(ctx, dbgen.GetBudgetChangeParams{ProjectID: pa.Project.ID, ID: id})
			if err != nil {
				return err
			}
			if c.Status != domain.Pending {
				return invalid("This change has already been decided.")
			}
			status, action := domain.Rejected, "reject"
			if approve {
				status, action = domain.Approved, "approve"
				st, err := loadBudget(ctx, q, pa.Project.ID)
				if err != nil {
					return err
				}
				if err := domain.CheckChange(domain.BudgetChange{
					Type: c.Type, From: parentKey(c.FromCostHeadID), To: c.ToCostHeadID.String(), Amount: domain.Paise(c.AmountPaise),
				}, st.byHead); err != nil {
					return invalid("Cannot approve: " + err.Error() + ".")
				}
			}
			after, err := q.DecideBudgetChange(ctx, dbgen.DecideBudgetChangeParams{
				ProjectID: pa.Project.ID, ID: id, Status: status, DecidedBy: nullUUID(u.ID),
			})
			if err != nil {
				return err
			}
			return audit(r, q, "budget_change", id, action, c, after)
		})
		s.afterBudgetChange(w, r, err)
	}
}
