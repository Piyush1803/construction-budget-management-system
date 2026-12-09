package web

import (
	"context"
	"encoding/json"
	"slices"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/piyush1803/construction-budget-management-system/internal/db/dbgen"
	"github.com/piyush1803/construction-budget-management-system/internal/domain"
)

// dashboardData is everything the owner dashboard, the monthly PDF report
// and the exports show for one project, loaded once (report §4.5).
type dashboardData struct {
	project dbgen.Project
	asOf    time.Time // today, IST date
	cp      costPosition
	total   domain.Forecast
	obTotal domain.Paise
	top     []dbgen.CostHead // top-level heads, in tree order

	variations domain.Paise // approved, whole project
	months     []time.Time  // project start month to this month
	costMonth  map[time.Time]dbgen.CostByMonthRow
	earnMonth  map[time.Time]domain.Paise // budget value of work measured in the month

	openAlerts []alertView
	seenAlerts []alertView
	itemsOver  []itemOverrun

	labourWeeks []time.Time
	labourTrade []string                       // trades, most man-days first
	labourByWk  map[time.Time]map[string]int64 // week -> trade -> man-days
	earnedByWk  map[time.Time]decimal.Decimal  // plan for the work done, man-days
	heat        []heatCell
	labourAgg   map[labourKey]*labourAgg
	li          labourInputs
	heatAreas   []string
	heatActs    []string
}

type alertView struct {
	ID, Rule, Level, Status, Title, Why, Link string
	FirstFired                                time.Time
}

type itemOverrun struct {
	code, desc, head string
	headID           uuid.UUID
	budget, eac      domain.Paise
}

type heatCell struct {
	area, activity  string
	earned, actual  decimal.Decimal
	overPct         decimal.Decimal
	plannedMandays  decimal.Decimal
	hasWorkMeasured bool
}

func todayIST() time.Time {
	t := time.Now().In(ist)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func monthStart(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

func weekStart(t time.Time) time.Time {
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	return d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7))
}

func loadDashboard(ctx context.Context, q *dbgen.Queries, p dbgen.Project, asOf time.Time) (*dashboardData, error) {
	d := &dashboardData{project: p, asOf: asOf}
	var err error
	if d.cp, err = loadCostPosition(ctx, q, p); err != nil {
		return nil, err
	}
	d.total = domain.TotalForecast(d.cp.own)
	for _, b := range d.cp.budget.byHead {
		d.obTotal += b.OB
	}
	for _, h := range d.cp.budget.heads {
		if !h.ParentID.Valid {
			d.top = append(d.top, h)
		}
	}
	changes, err := q.ListBudgetChanges(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	for _, c := range changes {
		if c.Status == "approved" && c.Type == "variation" {
			d.variations += domain.Paise(c.AmountPaise)
		}
	}

	// Money by month.
	costs, err := q.CostByMonth(ctx, dbgen.CostByMonthParams{IncludeGst: gstInclusive(p), ProjectID: p.ID})
	if err != nil {
		return nil, err
	}
	d.costMonth = map[time.Time]dbgen.CostByMonthRow{}
	first := monthStart(asOf)
	if p.StartDate.Valid {
		first = monthStart(p.StartDate.Time)
	}
	for _, c := range costs {
		d.costMonth[monthStart(c.Month)] = c
		if c.Month.Before(first) {
			first = monthStart(c.Month)
		}
	}
	prog, err := q.ProgressByItemMonth(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	d.earnMonth = map[time.Time]domain.Paise{}
	for _, m := range prog {
		ip, ok := d.cp.progress[m.BoqItemID]
		if !ok || ip.Qty.Sign() <= 0 {
			continue
		}
		v := decimal.NewFromInt(int64(ip.Budget)).Mul(m.QtyDone).Div(ip.Qty).Round(0).IntPart()
		d.earnMonth[monthStart(m.Month)] += domain.Paise(v)
		if m.Month.Before(first) {
			first = monthStart(m.Month)
		}
	}
	d.months = domain.Months(first, asOf)

	if err := d.loadAlerts(ctx, q); err != nil {
		return nil, err
	}
	d.itemsOverrun(ctx, q)
	if err := d.loadLabour(ctx, q); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *dashboardData) loadAlerts(ctx context.Context, q *dbgen.Queries) error {
	rows, err := q.ListProjectAlerts(ctx, d.project.ID)
	if err != nil {
		return err
	}
	for _, a := range rows {
		if a.Status == "resolved" {
			continue
		}
		var m alertMetric
		_ = json.Unmarshal(a.Metric, &m)
		v := alertView{ID: a.ID.String(), Rule: a.RuleType, Level: a.Level, Status: a.Status, Title: m.Title, Why: m.Why,
			Link: "/projects/" + d.project.ID.String() + "/" + m.Link, FirstFired: a.FirstFiredAt}
		if a.Status == "open" {
			d.openAlerts = append(d.openAlerts, v)
		} else {
			d.seenAlerts = append(d.seenAlerts, v)
		}
	}
	byLevel := func(s []alertView) {
		sort.SliceStable(s, func(i, j int) bool { return domain.Escalates(s[j].Level, s[i].Level) })
	}
	byLevel(d.openAlerts)
	byLevel(d.seenAlerts)
	return nil
}

// itemsOverrun lists BOQ items whose quantity-based forecast is over their
// budget, worst first (chart 6).
func (d *dashboardData) itemsOverrun(_ context.Context, _ *dbgen.Queries) {
	headName := map[uuid.UUID]string{}
	for _, h := range d.cp.budget.heads {
		headName[h.ID] = h.Name
	}
	for _, it := range d.cp.items {
		ip := d.cp.progress[it.ID]
		etc, ok := domain.QuantityETC(ip)
		if !ok {
			continue
		}
		if eac := ip.Actual + etc; eac > ip.Budget {
			d.itemsOver = append(d.itemsOver, itemOverrun{code: it.Code, desc: it.Description, head: headName[it.CostHeadID],
				headID: it.CostHeadID, budget: ip.Budget, eac: eac})
		}
	}
	sort.SliceStable(d.itemsOver, func(i, j int) bool {
		return d.itemsOver[i].eac-d.itemsOver[i].budget > d.itemsOver[j].eac-d.itemsOver[j].budget
	})
	if len(d.itemsOver) > 10 {
		d.itemsOver = d.itemsOver[:10]
	}
}

// loadLabour builds the weekly histogram (chart 7) and the area × activity
// heat-map (chart 8) from the same figures as the labour page.
func (d *dashboardData) loadLabour(ctx context.Context, q *dbgen.Queries) error {
	li, err := loadLabourInputs(ctx, q, d.project)
	if err != nil {
		return err
	}
	stored, err := q.ListPlanLines(ctx, d.project.ID)
	if err != nil {
		return err
	}
	att, err := q.AttendanceByDay(ctx, d.project.ID)
	if err != nil {
		return err
	}
	prog, err := q.ProgressByItemArea(ctx, d.project.ID)
	if err != nil {
		return err
	}
	weekly, err := q.ProgressByItemAreaWeek(ctx, d.project.ID)
	if err != nil {
		return err
	}
	agg := aggregateLabour(stored, att, prog)
	d.labourAgg, d.li = agg, li

	// Actual man-days by week and trade.
	d.labourByWk = map[time.Time]map[string]int64{}
	tradeTotal := map[string]int64{}
	for _, x := range att {
		wk, t := weekStart(x.WorkDate), li.tradeByID[x.TradeID].Name
		if d.labourByWk[wk] == nil {
			d.labourByWk[wk] = map[string]int64{}
		}
		d.labourByWk[wk][t] += x.Headcount
		tradeTotal[t] += x.Headcount
	}
	for t := range tradeTotal {
		d.labourTrade = append(d.labourTrade, t)
	}
	sort.SliceStable(d.labourTrade, func(i, j int) bool {
		a, b := d.labourTrade[i], d.labourTrade[j]
		if tradeTotal[a] != tradeTotal[b] {
			return tradeTotal[a] > tradeTotal[b]
		}
		return a < b
	})

	// Plan for the work done, by week: each week's measured quantity × the
	// planned man-days per unit of every trade on that item and area.
	type itemArea struct{ item, area uuid.NullUUID }
	perUnit := map[itemArea]decimal.Decimal{}
	for k, a := range agg {
		if a.hasPlan && a.plannedQty.Sign() > 0 {
			ia := itemArea{k.item, k.area}
			perUnit[ia] = perUnit[ia].Add(a.planned.Div(a.plannedQty))
		}
	}
	d.earnedByWk = map[time.Time]decimal.Decimal{}
	for _, w := range weekly {
		if pu, ok := perUnit[itemArea{nullUUID(w.BoqItemID), w.AreaID}]; ok {
			wk := weekStart(w.Week)
			d.earnedByWk[wk] = d.earnedByWk[wk].Add(w.QtyDone.Mul(pu))
		}
	}
	var lo, hi time.Time
	for wk := range d.labourByWk {
		if lo.IsZero() || wk.Before(lo) {
			lo = wk
		}
		if wk.After(hi) {
			hi = wk
		}
	}
	for wk := range d.earnedByWk {
		if lo.IsZero() || wk.Before(lo) {
			lo = wk
		}
		if wk.After(hi) {
			hi = wk
		}
	}
	for wk := lo; !lo.IsZero() && !wk.After(hi); wk = wk.AddDate(0, 0, 7) {
		d.labourWeeks = append(d.labourWeeks, wk)
	}

	// Heat-map: area × activity, actual against the plan for the work done.
	type cellKey struct{ area, act string }
	cells := map[cellKey]*heatCell{}
	areaOrder, actOrder := map[string]int{}, map[string]int{}
	for i, a := range li.areas {
		areaOrder[a.Name] = i
	}
	for k, a := range agg {
		if !a.hasPlan || !k.item.Valid {
			continue
		}
		it := li.itemByID[k.item.UUID]
		act := it.ActivityCode.String
		if act == "" {
			continue
		}
		area := "Area not set"
		if k.area.Valid {
			area = li.areaName[k.area.UUID]
		}
		if _, ok := actOrder[act]; !ok {
			actOrder[act] = int(it.Sort)*1000 + len(actOrder)
		}
		ck := cellKey{area, act}
		c := cells[ck]
		if c == nil {
			c = &heatCell{area: area, activity: act}
			cells[ck] = c
		}
		c.plannedMandays = c.plannedMandays.Add(a.planned)
		c.earned = c.earned.Add(a.earned)
		c.actual = c.actual.Add(a.actual)
	}
	areasSeen, actsSeen := map[string]bool{}, map[string]bool{}
	for _, c := range cells {
		if c.earned.Sign() > 0 {
			c.hasWorkMeasured = true
			c.overPct = c.actual.Sub(c.earned).Mul(decimal.NewFromInt(100)).Div(c.earned).Round(1)
		}
		d.heat = append(d.heat, *c)
		areasSeen[c.area], actsSeen[c.activity] = true, true
	}
	for a := range areasSeen {
		d.heatAreas = append(d.heatAreas, a)
	}
	for a := range actsSeen {
		d.heatActs = append(d.heatActs, a)
	}
	rank := func(order map[string]int, s string) int {
		if v, ok := order[s]; ok {
			return v
		}
		return 1 << 30
	}
	slices.SortFunc(d.heatAreas, func(a, b string) int { return rank(areaOrder, a) - rank(areaOrder, b) })
	slices.SortFunc(d.heatActs, func(a, b string) int { return rank(actOrder, a) - rank(actOrder, b) })
	slices.SortFunc(d.heat, func(a, b heatCell) int {
		if x := rank(areaOrder, a.area) - rank(areaOrder, b.area); x != 0 {
			return x
		}
		return rank(actOrder, a.activity) - rank(actOrder, b.activity)
	})
	return nil
}

// series is the earned value and the actual cost, cumulative to the end of
// each month to date.
func (d *dashboardData) series() (earned, actual []domain.Paise) {
	var e, a domain.Paise
	for _, m := range d.months {
		e += d.earnMonth[m]
		a += domain.Paise(d.costMonth[m].ActualPaise)
		earned = append(earned, e)
		actual = append(actual, a)
	}
	return earned, actual
}

// endMonths are the months from the project start to its planned end, for
// the S-curve's planned and forecast lines.
func (d *dashboardData) endMonths() []time.Time {
	if !d.project.EndDate.Valid || d.project.EndDate.Time.Before(d.asOf) {
		return d.months
	}
	return domain.Months(d.months[0], d.project.EndDate.Time)
}

func monthLabel(m time.Time) string { return m.Format("Jan 06") }
