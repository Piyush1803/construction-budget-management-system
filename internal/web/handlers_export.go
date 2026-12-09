package web

import (
	"bytes"
	"net/http"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/piyush1803/construction-budget-management-system/internal/db/dbgen"
	"github.com/piyush1803/construction-budget-management-system/internal/domain"
	"github.com/piyush1803/construction-budget-management-system/internal/report"
)

func rs(p domain.Paise) float64 { return float64(p) / 100 } // rupees, for a spreadsheet cell

func pctValue(num, den domain.Paise) any {
	if den == 0 {
		return nil
	}
	return decimal.NewFromInt(int64(num)).Mul(decimal.NewFromInt(100)).Div(decimal.NewFromInt(int64(den))).Round(1).InexactFloat64()
}

func decCell(d decimal.Decimal) float64 { return d.InexactFloat64() }

// handleReportXLSX exports every table of the project as one workbook
// (report §4.5 item 13): values, not formatted text, so they can be summed.
func (s *Server) handleReportXLSX(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pa := currentProject(ctx)
	p := pa.Project
	d, err := loadDashboard(ctx, s.q, p, todayIST())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	commitments, err := s.q.ListCommitments(ctx, dbgen.ListCommitmentsParams{IncludeGst: gstInclusive(p), ProjectID: p.ID})
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	entries, err := s.q.ListCostEntries(ctx, dbgen.ListCostEntriesParams{ProjectID: p.ID, MaxRows: 100_000})
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	changes, err := s.q.ListBudgetChanges(ctx, p.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	title := func(what string) string {
		return p.Name + " (" + p.Code + ") · " + what + " · amounts in Rs " + basisLabel(p) + " · as of " + d.asOf.Format("02 Jan 2006")
	}
	head := map[uuid.UUID]dbgen.CostHead{}
	for _, h := range d.cp.budget.heads {
		head[h.ID] = h
	}
	itemCode := map[uuid.UUID]string{}
	for _, it := range d.cp.items {
		itemCode[it.ID] = it.Code
	}
	headLabel := func(id uuid.UUID) string { return head[id].Code + " " + head[id].Name }

	// Cost report.
	cost := report.Sheet{Name: "Cost report", Title: title("Cost report"), Columns: []report.Column{
		{Name: "Code", Width: 8}, {Name: "Cost head", Width: 32}, {Name: "Original budget", Kind: report.Money},
		{Name: "Revised budget", Kind: report.Money}, {Name: "Committed", Kind: report.Money}, {Name: "Actual", Kind: report.Money},
		{Name: "Committed, not billed", Kind: report.Money}, {Name: "Estimate to complete", Kind: report.Money},
		{Name: "Forecast (EAC)", Kind: report.Money}, {Name: "Variance (RB − EAC)", Kind: report.Money},
		{Name: "Consumed %", Kind: report.Pct}, {Name: "Work done %", Kind: report.Pct}, {Name: "Forecast method", Width: 12},
	}}
	nodes := make([]domain.TreeNode, len(d.cp.budget.heads))
	for i, h := range d.cp.budget.heads {
		nodes[i] = domain.TreeNode{ID: h.ID.String(), Parent: parentKey(h.ParentID)}
	}
	costRowVals := func(code, name string, f domain.Forecast, ob domain.Paise, method string) []any {
		return []any{code, name, rs(ob), rs(f.RB), rs(f.Committed), rs(f.Actual), rs(f.Outstanding), rs(f.ETC), rs(f.EAC), rs(f.VAC),
			pctValue(f.Actual+f.Outstanding, f.RB), pctValue(f.Earned, f.ItemBudget), method}
	}
	for _, fn := range domain.FlattenTree(nodes) {
		h := d.cp.budget.heads[fn.Index]
		k := h.ID.String()
		name := h.Name
		if fn.Depth > 0 {
			name = "    " + name
		}
		cost.Rows = append(cost.Rows, costRowVals(h.Code, name, d.cp.rolled[k], d.cp.ob[k].OB, d.cp.rolled[k].Method))
	}
	cost.Rows = append(cost.Rows, costRowVals("", "Total", d.total, d.obTotal, ""))

	// Commitments register.
	orders := report.Sheet{Name: "Commitments", Title: title("Commitments register"), Columns: []report.Column{
		{Name: "Ref", Width: 14}, {Name: "Type", Width: 14}, {Name: "Date", Kind: report.Date}, {Name: "Vendor", Width: 28},
		{Name: "Cost head", Width: 28}, {Name: "BOQ item", Width: 10}, {Name: "Amount", Kind: report.Money},
		{Name: "Billed", Kind: report.Money}, {Name: "Not billed", Kind: report.Money}, {Name: "Status", Width: 10},
	}}
	for _, c := range commitments {
		item := ""
		if c.BoqItemID.Valid {
			item = itemCode[c.BoqItemID.UUID]
		}
		out := domain.Outstanding(domain.Paise(c.AmountPaise), domain.Paise(c.BilledPaise), c.Status)
		orders.Rows = append(orders.Rows, []any{c.RefNo, c.Kind, c.CommitDate, c.VendorName, headLabel(c.CostHeadID), item,
			rs(domain.Paise(c.AmountPaise)), rs(domain.Paise(c.BilledPaise)), rs(out), c.Status})
	}

	// Bills and costs.
	bills := report.Sheet{Name: "Bills & costs", Title: title("Bills and costs"), Columns: []report.Column{
		{Name: "Date", Kind: report.Date}, {Name: "Type", Width: 10}, {Name: "Ref", Width: 12}, {Name: "RA no", Width: 6},
		{Name: "Vendor", Width: 28}, {Name: "Cost head", Width: 28}, {Name: "BOQ item", Width: 10}, {Name: "Order", Width: 14},
		{Name: "Description", Width: 36}, {Name: "Taxable", Kind: report.Money}, {Name: "GST", Kind: report.Money},
		{Name: "TDS", Kind: report.Money}, {Name: "Retention", Kind: report.Money}, {Name: "Other deductions", Kind: report.Money},
		{Name: "Net payable", Kind: report.Money}, {Name: "Paid", Kind: report.Money},
	}}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].EntryDate.Before(entries[j].EntryDate) })
	for _, e := range entries {
		var ra any
		if e.RaBillNo.Valid {
			ra = int64(e.RaBillNo.Int32)
		}
		bills.Rows = append(bills.Rows, []any{e.EntryDate, e.Kind, e.RefNo, ra, e.VendorName, e.HeadCode + " " + e.HeadName, e.ItemCode,
			e.CommitmentRef, e.Description, rs(domain.Paise(e.TaxablePaise)), rs(domain.Paise(e.GstPaise)), rs(domain.Paise(e.TdsPaise)),
			rs(domain.Paise(e.RetentionPaise)), rs(domain.Paise(e.OtherDeductionsPaise)), rs(domain.Paise(e.NetPayablePaise)),
			rs(domain.Paise(e.PaidPaise))})
	}

	// Variation register.
	vars := report.Sheet{Name: "Variations", Title: title("Variations and transfers"), Columns: []report.Column{
		{Name: "Ref", Width: 10}, {Name: "Type", Width: 10}, {Name: "From head", Width: 28}, {Name: "To head", Width: 28},
		{Name: "Amount", Kind: report.Money}, {Name: "Reason", Width: 44}, {Name: "Status", Width: 10},
		{Name: "Requested by", Width: 22}, {Name: "Decided by", Width: 22}, {Name: "Decided on", Kind: report.Date},
	}}
	for _, c := range changes {
		from := ""
		if c.FromCostHeadID.Valid {
			from = headLabel(c.FromCostHeadID.UUID)
		}
		var decided time.Time
		if c.DecidedAt.Valid {
			decided = c.DecidedAt.Time.In(ist)
			decided = time.Date(decided.Year(), decided.Month(), decided.Day(), 0, 0, 0, 0, time.UTC)
		}
		vars.Rows = append(vars.Rows, []any{c.RefNo, c.Type, from, headLabel(c.ToCostHeadID), rs(domain.Paise(c.AmountPaise)),
			c.Reason, c.Status, c.RequestedByName, c.DecidedByName, decided})
	}

	// Labour: planned against actual by area, BOQ item and trade.
	labour := report.Sheet{Name: "Labour", Title: title("Labour planned against actual (man-days)"), Columns: []report.Column{
		{Name: "Area", Width: 20}, {Name: "BOQ item", Width: 32}, {Name: "Trade", Width: 14}, {Name: "Planned", Kind: report.Qty},
		{Name: "Plan for work done", Kind: report.Qty}, {Name: "Worked", Kind: report.Qty}, {Name: "Over plan %", Kind: report.Pct},
	}}
	type lrow struct {
		area, item, trade string
		a                 *labourAgg
	}
	var lrows []lrow
	for k, a := range d.labourAgg {
		area, item := "Area not set", "General (no BOQ item)"
		if k.area.Valid {
			area = d.li.areaName[k.area.UUID]
		}
		if k.item.Valid {
			it := d.li.itemByID[k.item.UUID]
			item = it.Code + " " + it.Description
		}
		lrows = append(lrows, lrow{area, item, d.li.tradeByID[k.trade].Name, a})
	}
	sort.SliceStable(lrows, func(i, j int) bool {
		a, b := lrows[i], lrows[j]
		if a.area != b.area {
			return a.area < b.area
		}
		if a.item != b.item {
			return a.item < b.item
		}
		return a.trade < b.trade
	})
	for _, l := range lrows {
		var planned, earned, over any
		if l.a.hasPlan {
			planned, earned = decCell(l.a.planned), decCell(l.a.earned)
			if l.a.earned.Sign() > 0 {
				over = l.a.actual.Sub(l.a.earned).Mul(decimal.NewFromInt(100)).Div(l.a.earned).Round(1).InexactFloat64()
			}
		}
		labour.Rows = append(labour.Rows, []any{l.area, l.item, l.trade, planned, earned, decCell(l.a.actual), over})
	}

	// Monthly figures behind the S-curve and the cash chart.
	monthly := report.Sheet{Name: "Monthly", Title: title("Cost by month"), Columns: []report.Column{
		{Name: "Month", Kind: report.Date}, {Name: "Certified in month", Kind: report.Money}, {Name: "Paid in month", Kind: report.Money},
		{Name: "Earned in month", Kind: report.Money}, {Name: "Actual to date", Kind: report.Money}, {Name: "Earned to date", Kind: report.Money},
	}}
	earned, actual := d.series()
	for i, m := range d.months {
		c := d.costMonth[m]
		monthly.Rows = append(monthly.Rows, []any{m, rs(domain.Paise(c.ActualPaise)), rs(domain.Paise(c.PaidPaise)),
			rs(d.earnMonth[m]), rs(actual[i]), rs(earned[i])})
	}

	// Alerts log.
	alerts := report.Sheet{Name: "Alerts", Title: title("Alerts log"), Columns: []report.Column{
		{Name: "Level", Width: 9}, {Name: "Rule", Width: 18}, {Name: "Alert", Width: 70}, {Name: "Status", Width: 12},
		{Name: "First fired", Kind: report.Date}, {Name: "Why", Width: 90},
	}}
	for _, a := range append(append([]alertView{}, d.openAlerts...), d.seenAlerts...) {
		f := a.FirstFired.In(ist)
		alerts.Rows = append(alerts.Rows, []any{a.Level, a.Rule, a.Title, a.Status,
			time.Date(f.Year(), f.Month(), f.Day(), 0, 0, 0, 0, time.UTC), a.Why})
	}

	var buf bytes.Buffer
	if err := report.WriteXLSX(&buf, []report.Sheet{cost, orders, bills, vars, labour, monthly, alerts}); err != nil {
		s.serverError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="`+safeFileName(p.Code+"-report-"+d.asOf.Format("2006-01-02")+".xlsx")+`"`)
	_, _ = w.Write(buf.Bytes())
}
