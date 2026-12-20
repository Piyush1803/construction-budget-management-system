package web

import (
	"encoding/json"
	"fmt"

	"github.com/shopspring/decimal"

	"github.com/piyush1803/construction-budget-management-system/internal/domain"
	"github.com/piyush1803/construction-budget-management-system/internal/web/views"
)

// Chart colours: the categorical slots in fixed order, a blue/red diverging
// pair with a grey midpoint, and recessive chrome. The light-mode slots
// 2–5 sit below 3:1 against white, so every chart also has a table view.
var (
	series   = []string{"#257de0", "#f47230", "#00b894", "#f2a600", "#ee7fac", "#008a17", "#6a4ce2", "#ec4647"}
	cool     = "#257de0"
	warm     = "#ec4647"
	neutral  = "#9c9c9c"
	inkSoft  = "#666666"
	gridLine = "#e7e7e7"
	axisLine = "#c2c2c2"
)

// rupeesValue is paise as rupees for a chart axis (display only).
func rupeesValue(p domain.Paise) float64 { return float64(p) / 100 }

// opt is an ECharts option. Strings "@inr" and "@pct" are swapped for
// formatter functions by charts.js.
type opt = map[string]any

func baseOption() opt {
	return opt{
		"animation": false,
		"textStyle": opt{"fontFamily": `Inter, system-ui, -apple-system, "Segoe UI", Roboto, sans-serif`, "color": inkSoft},
		"grid":      opt{"left": 20, "right": 28, "top": 44, "bottom": 8, "containLabel": true},
		"legend":    opt{"top": 0, "left": 0, "icon": "roundRect", "itemWidth": 12, "itemHeight": 12, "itemGap": 14, "textStyle": opt{"color": inkSoft}},
		"tooltip":   tooltip("axis"),
	}
}

// tooltip is the hover card: white, rounded, on a soft shadow.
func tooltip(trigger string) opt {
	t := opt{"trigger": trigger, "valueFormatter": "@inr",
		"backgroundColor": "#ffffff", "borderColor": "#e2e8f0", "borderWidth": 1, "padding": []int{10, 14},
		"textStyle":    opt{"color": "#191919", "fontSize": 12},
		"extraCssText": "border-radius:12px;box-shadow:0 12px 32px -12px rgba(15,23,42,.28);"}
	if trigger == "axis" {
		t["axisPointer"] = opt{"type": "line", "lineStyle": opt{"color": axisLine, "type": "dashed"}}
	}
	return t
}

func valueAxis(formatter string) opt {
	return opt{"type": "value", "axisLabel": opt{"formatter": formatter, "color": inkSoft},
		"splitLine": opt{"lineStyle": opt{"color": gridLine}}}
}

func categoryAxis(labels []string) opt {
	return opt{"type": "category", "data": labels, "axisLine": opt{"lineStyle": opt{"color": axisLine}},
		"axisTick": opt{"show": false}, "axisLabel": opt{"color": inkSoft}}
}

func bar(name, color string, data any) opt {
	return opt{"name": name, "type": "bar", "data": data, "barMaxWidth": 18, "barGap": "15%",
		"itemStyle": opt{"color": color, "borderRadius": 4, "borderColor": "#ffffff", "borderWidth": 1}}
}

func line(name, color string, data any, dashed bool) opt {
	style := opt{"color": color, "width": 2}
	if dashed {
		style["type"] = "dashed"
	}
	return opt{"name": name, "type": "line", "data": data, "showSymbol": false, "symbolSize": 8,
		"lineStyle": style, "itemStyle": opt{"color": color}, "connectNulls": false}
}

func toJSON(o opt) string {
	b, err := json.Marshal(o)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func inrCell(p domain.Paise) string { return domain.FormatINR(p) }

// charts builds the dashboard's charts 2–8 (report §4.5).
func (d *dashboardData) charts() []views.Chart {
	return []views.Chart{
		d.chartBudgetByHead(), d.chartWaterfall(), d.chartSCurve(), d.chartCash(),
		d.chartTopItems(), d.chartLabourWeeks(), d.chartHeatmap(),
	}
}

// Chart 2: budget, committed, actual and forecast by top-level cost head.
func (d *dashboardData) chartBudgetByHead() views.Chart {
	c := views.Chart{ID: "by-head", Title: "Budget, committed, actual and forecast by cost head",
		Note: "Revised budget against orders placed, cost booked and the estimate at completion."}
	var names []string
	cols := [4][]float64{}
	for i := len(d.top) - 1; i >= 0; i-- { // ECharts draws a category y-axis bottom-up
		h := d.top[i]
		f := d.cp.rolled[h.ID.String()]
		names = append(names, h.Name)
		for k, v := range []domain.Paise{f.RB, f.Committed, f.Actual, f.EAC} {
			cols[k] = append(cols[k], rupeesValue(v))
		}
	}
	for _, h := range d.top {
		f := d.cp.rolled[h.ID.String()]
		c.Table.Rows = append(c.Table.Rows, []string{h.Code + " " + h.Name, inrCell(f.RB), inrCell(f.Committed), inrCell(f.Actual), inrCell(f.EAC)})
	}
	c.Table.Head = []string{"Cost head", "Revised budget", "Committed", "Actual", "Forecast (EAC)"}
	o := baseOption()
	o["xAxis"] = valueAxis("@inr")
	o["yAxis"] = categoryAxis(names)
	o["series"] = []opt{bar("Revised budget", series[0], cols[0]), bar("Committed", series[1], cols[1]),
		bar("Actual", series[2], cols[2]), bar("Forecast (EAC)", series[3], cols[3])}
	c.Option, c.Height = toJSON(o), 80+len(names)*46
	if len(d.top) == 0 {
		c.Empty = "No cost heads yet."
	}
	return c
}

// Chart 3: original budget → variations → revised budget → each head's
// forecast over or under → estimate at completion.
func (d *dashboardData) chartWaterfall() views.Chart {
	c := views.Chart{ID: "waterfall", Title: "From original budget to forecast",
		Note: "Transfers move budget between heads and net to zero for the project. Red: forecast over; blue: under."}
	steps := []domain.WaterfallStep{
		{Label: "Original budget", Amount: d.obTotal, Total: true},
		{Label: "Variations", Amount: d.variations},
		{Label: "Revised budget", Total: true},
	}
	type delta struct {
		name string
		v    domain.Paise
	}
	var deltas []delta
	for _, h := range d.top {
		f := d.cp.rolled[h.ID.String()]
		if v := f.EAC - f.RB; v != 0 {
			deltas = append(deltas, delta{h.Name, v})
		}
	}
	// The five largest changes by size, the rest as "Other heads".
	abs := func(p domain.Paise) domain.Paise { return max(p, -p) }
	for i := 1; i < len(deltas); i++ {
		for j := i; j > 0 && abs(deltas[j].v) > abs(deltas[j-1].v); j-- {
			deltas[j], deltas[j-1] = deltas[j-1], deltas[j]
		}
	}
	var other domain.Paise
	for i, x := range deltas {
		if i < 5 {
			steps = append(steps, domain.WaterfallStep{Label: x.name, Amount: x.v})
		} else {
			other += x.v
		}
	}
	if other != 0 {
		steps = append(steps, domain.WaterfallStep{Label: "Other heads", Amount: other})
	}
	steps = append(steps, domain.WaterfallStep{Label: "Forecast (EAC)", Total: true})
	bars := domain.Waterfall(steps)
	var labels []string
	base, total, up, down := []any{}, []any{}, []any{}, []any{}
	for _, b := range bars {
		labels = append(labels, b.Label)
		base = append(base, rupeesValue(b.Base))
		t, u, dn := any("-"), any("-"), any("-")
		switch b.Kind {
		case "total":
			t = rupeesValue(b.Value)
		case "up":
			u = rupeesValue(b.Value)
		default:
			dn = rupeesValue(b.Value)
		}
		total, up, down = append(total, t), append(up, u), append(down, dn)
		sign := ""
		switch b.Kind {
		case "up":
			sign = "+"
		case "down":
			sign = "−"
		}
		c.Table.Rows = append(c.Table.Rows, []string{b.Label, sign + inrCell(b.Value), inrCell(b.End)})
	}
	c.Table.Head = []string{"Step", "Change", "Running total"}
	o := baseOption()
	o["tooltip"] = tooltip("item")
	o["legend"] = opt{"show": false}
	o["xAxis"] = categoryAxis(labels)
	o["xAxis"].(opt)["axisLabel"] = opt{"color": inkSoft, "interval": 0, "rotate": 30}
	// The changes are small next to the budget: start the axis just below
	// the lowest running total so they can be seen, and say so.
	lowest, biggest := bars[0].End, domain.Paise(0)
	for _, b := range bars {
		lowest = min(lowest, b.End, b.Base+b.Value)
		if b.Kind != "total" {
			lowest = min(lowest, b.Base)
			biggest = max(biggest, b.Value)
		}
	}
	y := valueAxis("@inr")
	const step = domain.Paise(10_00_000_00) // ₹10 lakh
	if floor := (lowest - 3*biggest) / step * step; biggest > 0 && floor > 0 {
		y["min"] = rupeesValue(floor)
		c.Note += " The axis starts at " + domain.FormatINRCompact(floor) + " so the changes show."
	}
	o["yAxis"] = y
	stack := func(s opt) opt { s["stack"] = "w"; s["barMaxWidth"] = 36; return s }
	invisible := stack(bar("", "transparent", base))
	invisible["itemStyle"] = opt{"color": "transparent"}
	invisible["tooltip"] = opt{"show": false}
	invisible["emphasis"] = opt{"disabled": true}
	o["series"] = []opt{invisible, stack(bar("Total", neutral, total)), stack(bar("Over", warm, up)), stack(bar("Under", cool, down))}
	c.Option, c.Height = toJSON(o), 340
	if d.total.RB == 0 {
		c.Empty = "The original budget is not approved yet."
	}
	return c
}

// Chart 4: cumulative cost by month: planned, earned, actual and forecast.
func (d *dashboardData) chartSCurve() views.Chart {
	c := views.Chart{ID: "s-curve", Title: "Cumulative cost by month",
		Note: "Planned: the revised budget along a standard S-curve between the start and finish dates. Earned: budget value of the work measured. Forecast: a straight line from cost to date to the estimate at completion at the finish date."}
	earned, actual := d.series()
	all := d.endMonths()
	start, end := all[0], all[len(all)-1].AddDate(0, 1, 0)
	if d.project.StartDate.Valid {
		start = d.project.StartDate.Time
	}
	if d.project.EndDate.Valid {
		end = d.project.EndDate.Time
	}
	var labels []string
	pl, ea, ac, fc := []any{}, []any{}, []any{}, []any{}
	last := len(d.months) - 1
	for i, m := range all {
		labels = append(labels, monthLabel(m))
		pl = append(pl, rupeesValue(domain.PlannedSCurve(d.total.RB, start, end, m.AddDate(0, 1, 0))))
		row := []string{monthLabel(m), inrCell(domain.PlannedSCurve(d.total.RB, start, end, m.AddDate(0, 1, 0))), "", "", ""}
		switch {
		case i <= last:
			ea, ac = append(ea, rupeesValue(earned[i])), append(ac, rupeesValue(actual[i]))
			row[2], row[3] = inrCell(earned[i]), inrCell(actual[i])
		default:
			ea, ac = append(ea, "-"), append(ac, "-")
		}
		switch {
		case i < last:
			fc = append(fc, "-")
		case i == last:
			fc = append(fc, rupeesValue(actual[last]))
		default:
			steps := len(all) - 1 - last
			v := actual[last] + (d.total.EAC-actual[last])*domain.Paise(i-last)/domain.Paise(steps)
			fc = append(fc, rupeesValue(v))
			row[4] = inrCell(v)
		}
		c.Table.Rows = append(c.Table.Rows, row)
	}
	c.Table.Head = []string{"Month", "Planned", "Earned", "Actual", "Forecast"}
	o := baseOption()
	o["xAxis"] = categoryAxis(labels)
	o["yAxis"] = valueAxis("@inr")
	planned := line("Planned", series[0], pl, false)
	planned["areaStyle"] = opt{"color": opt{"type": "linear", "x": 0, "y": 0, "x2": 0, "y2": 1,
		"colorStops": []opt{{"offset": 0, "color": "rgba(37,125,224,0.14)"}, {"offset": 1, "color": "rgba(37,125,224,0)"}}}}
	o["series"] = []opt{planned, line("Earned", series[1], ea, false),
		line("Actual", series[2], ac, false), line("Forecast", series[3], fc, true)}
	c.Option, c.Height = toJSON(o), 320
	return c
}

// Chart 5: cost certified and cash paid, by month.
func (d *dashboardData) chartCash() views.Chart {
	c := views.Chart{ID: "cash", Title: "Monthly cost certified and paid",
		Note: "Certified: bills and costs booked in the month. Paid: what has been paid against that month's bills."}
	var labels []string
	cert, paid := []any{}, []any{}
	for _, m := range d.months {
		r := d.costMonth[m]
		labels = append(labels, monthLabel(m))
		cert, paid = append(cert, rupeesValue(domain.Paise(r.ActualPaise))), append(paid, rupeesValue(domain.Paise(r.PaidPaise)))
		c.Table.Rows = append(c.Table.Rows, []string{monthLabel(m), inrCell(domain.Paise(r.ActualPaise)), inrCell(domain.Paise(r.PaidPaise))})
	}
	c.Table.Head = []string{"Month", "Certified", "Paid"}
	o := baseOption()
	o["xAxis"] = categoryAxis(labels)
	o["yAxis"] = valueAxis("@inr")
	o["series"] = []opt{bar("Certified", series[0], cert), bar("Paid", series[1], paid)}
	c.Option, c.Height = toJSON(o), 300
	return c
}

// Chart 6: the BOQ items forecast furthest over their budget.
func (d *dashboardData) chartTopItems() views.Chart {
	c := views.Chart{ID: "top-items", Title: "Top overrun items",
		Note: "BOQ items forecast over budget from their cost per unit so far, largest first."}
	var labels []string
	vals := []any{}
	for i := len(d.itemsOver) - 1; i >= 0; i-- {
		it := d.itemsOver[i]
		labels = append(labels, it.code)
		vals = append(vals, rupeesValue(it.eac-it.budget))
	}
	for _, it := range d.itemsOver {
		c.Table.Rows = append(c.Table.Rows, []string{it.code + " " + it.desc, it.head, inrCell(it.budget), inrCell(it.eac),
			inrCell(it.eac - it.budget), domain.Percent(it.eac-it.budget, it.budget)})
	}
	c.Table.Head = []string{"Item", "Cost head", "Budget", "Forecast", "Over by", "Over %"}
	o := baseOption()
	o["legend"] = opt{"show": false}
	o["xAxis"] = valueAxis("@inr")
	o["yAxis"] = categoryAxis(labels)
	o["series"] = []opt{bar("Forecast over budget", warm, vals)}
	c.Option, c.Height = toJSON(o), 60+len(labels)*36
	if len(d.itemsOver) == 0 {
		c.Empty = "No BOQ item is forecast over its budget."
	}
	return c
}

// Chart 7: man-days worked per week by trade, against the plan for the
// work measured that week.
func (d *dashboardData) chartLabourWeeks() views.Chart {
	c := views.Chart{ID: "labour-weeks", Title: "Labour man-days per week",
		Note: "Bars: man-days worked, by trade. Line: man-days the norms allow for the work measured that week."}
	trades := d.labourTrade
	var other bool
	if len(trades) > 7 {
		trades, other = trades[:6], true
	}
	var labels []string
	cols := make([][]any, len(trades)+1)
	plan := []any{}
	for _, wk := range d.labourWeeks {
		labels = append(labels, wk.Format("02 Jan"))
		var rest int64
		for t, n := range d.labourByWk[wk] {
			if !contains(trades, t) {
				rest += n
			}
		}
		for i, t := range trades {
			cols[i] = append(cols[i], d.labourByWk[wk][t])
		}
		cols[len(trades)] = append(cols[len(trades)], rest)
		e := d.earnedByWk[wk].Round(1)
		plan = append(plan, e.InexactFloat64())
		var total int64
		for _, n := range d.labourByWk[wk] {
			total += n
		}
		c.Table.Rows = append(c.Table.Rows, []string{wk.Format("02 Jan 2006"), fmt.Sprint(total), e.String()})
	}
	c.Table.Head = []string{"Week of", "Man-days worked", "Plan for work measured"}
	o := baseOption()
	o["tooltip"] = tooltip("axis")
	delete(o["tooltip"].(opt), "valueFormatter")
	o["grid"].(opt)["top"] = 72 // the trade legend takes two lines
	o["xAxis"] = categoryAxis(labels)
	o["yAxis"] = valueAxis("{value}")
	var ss []opt
	for i, t := range trades {
		s := bar(t, series[i], cols[i])
		s["stack"], s["barMaxWidth"] = "md", 22
		ss = append(ss, s)
	}
	if other {
		s := bar("Other trades", neutral, cols[len(trades)])
		s["stack"], s["barMaxWidth"] = "md", 22
		ss = append(ss, s)
	}
	ss = append(ss, line("Plan for work measured", "#191919", plan, true))
	o["series"] = ss
	c.Option, c.Height = toJSON(o), 370
	if len(d.labourWeeks) == 0 {
		c.Empty = "No attendance recorded yet."
	}
	return c
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// Chart 8: area × activity, man-days over (red) or under (blue) the plan
// for the work done.
func (d *dashboardData) chartHeatmap() views.Chart {
	c := views.Chart{ID: "labour-heat", Title: "Labour against plan by area and activity",
		Note: "Man-days worked against the plan for the work measured, in %. Over 10% is an alert. Blank: no work measured yet."}
	ai, ci := map[string]int{}, map[string]int{}
	for i, a := range d.heatAreas {
		ai[a] = len(d.heatAreas) - 1 - i // first area at the top
	}
	for i, a := range d.heatActs {
		ci[a] = i
	}
	data := []any{}
	for _, h := range d.heat {
		if !h.hasWorkMeasured {
			continue
		}
		v := h.overPct.InexactFloat64()
		data = append(data, []any{ci[h.activity], ai[h.area], v})
		c.Table.Rows = append(c.Table.Rows, []string{h.area, h.activity, h.earned.Round(1).String(), h.actual.String(), signedPct(h.overPct)})
	}
	c.Table.Head = []string{"Area", "Activity", "Plan for work done (man-days)", "Worked", "Over plan"}
	areasDesc := make([]string, len(d.heatAreas))
	for i, a := range d.heatAreas {
		areasDesc[len(d.heatAreas)-1-i] = a
	}
	o := baseOption()
	o["legend"] = opt{"show": false}
	o["tooltip"] = tooltip("item")
	o["tooltip"].(opt)["valueFormatter"] = "@pct"
	o["grid"] = opt{"left": 8, "right": 16, "top": 8, "bottom": 56, "containLabel": true}
	o["xAxis"] = categoryAxis(d.heatActs)
	o["xAxis"].(opt)["axisLabel"] = opt{"color": inkSoft, "interval": 0, "fontSize": 11}
	o["yAxis"] = categoryAxis(areasDesc)
	o["visualMap"] = opt{"min": -25, "max": 25, "calculable": false, "orient": "horizontal", "left": "center", "bottom": 0,
		"itemWidth": 12, "text": []string{"over plan", "under plan"}, "textStyle": opt{"color": inkSoft},
		"inRange": opt{"color": []string{"#1b64be", "#84b9f3", "#efefef", "#f4a3a3", "#c62f30"}}}
	o["series"] = []opt{{"name": "Over plan", "type": "heatmap", "data": data,
		"label":     opt{"show": true, "formatter": "@pctLabel", "color": "#191919"},
		"itemStyle": opt{"borderColor": "#ffffff", "borderWidth": 2, "borderRadius": 4}}}
	c.Option, c.Height = toJSON(o), 120+len(d.heatAreas)*44
	if len(data) == 0 {
		c.Empty = "No labour plan with measured work yet."
	}
	return c
}

func signedPct(v decimal.Decimal) string {
	if v.Sign() > 0 {
		return "+" + v.StringFixed(1) + "%"
	}
	return v.StringFixed(1) + "%"
}
