package domain

import (
	"fmt"

	"github.com/shopspring/decimal"
)

// Alert rules (report §2.3). Rule 6, a commitment over budget, is a warning
// at entry time, not an alert.
const (
	RuleConsumption     = "consumption"
	RuleForecastOverrun = "forecast_overrun"
	RuleBurnVsProgress  = "burn_vs_progress"
	RuleRateDrift       = "rate_drift"
	RuleLabourOverrun   = "labour_overrun"
)

// Alert levels, lowest first.
const (
	LevelWarn     = "warn"
	LevelHigh     = "high"
	LevelCritical = "critical"
)

// What an alert is about.
const (
	ScopeProject      = "project"
	ScopeCostHead     = "cost_head"
	ScopeBOQItem      = "boq_item"
	ScopeAreaActivity = "area_activity"
)

// Hysteresis is how far, in percentage points, a metric must fall below the
// lowest firing threshold before an open alert resolves. It stops an alert
// flapping when a figure hovers around a threshold.
var Hysteresis = decimal.NewFromInt(2)

// ProjectTolerancePct is the forecast tolerance for the project as a whole.
var ProjectTolerancePct = decimal.NewFromInt(2)

var (
	pct10, pct15, pct25, pct30 = decimal.NewFromInt(10), decimal.NewFromInt(15), decimal.NewFromInt(25), decimal.NewFromInt(30)
)

// AlertHead is a leaf cost head with its forecast and thresholds.
type AlertHead struct {
	ID, Name                       string
	Forecast                       Forecast
	WarnPct, HighPct, TolerancePct decimal.Decimal
}

// AlertItem is a BOQ item with its progress and booked cost.
type AlertItem struct {
	ID, HeadID, Name, Unit string
	Progress               ItemProgress
}

// AlertLabour is one area × item × trade line of the labour report.
type AlertLabour struct {
	ID, Name       string
	Earned, Actual decimal.Decimal // man-days
}

// AlertSnapshot is everything the rules look at for one project.
type AlertSnapshot struct {
	ProjectID string
	Total     Forecast
	Heads     []AlertHead
	Items     []AlertItem
	Labour    []AlertLabour
}

// Finding is a rule's verdict on one scope. Level is empty when the metric is
// below the firing threshold but still inside the hysteresis band: such a
// finding keeps an open alert open but never opens one.
type Finding struct {
	Rule, ScopeType, ScopeID string
	Level                    string
	Value                    decimal.Decimal // the metric, in % or points
	Threshold                decimal.Decimal // the lowest firing threshold
	Title, Why               string
	Link                     string // page in the project that explains it
}

// Key identifies the alert a finding belongs to. The level is not part of it:
// an alert keeps one row and its level only goes up.
func (f Finding) Key() string { return f.Rule + "|" + f.ScopeType + "|" + f.ScopeID }

// Evaluate applies every rule to a snapshot. It returns the findings that
// fire or that hold an open alert; anything else is below its thresholds.
func Evaluate(s AlertSnapshot) []Finding {
	var out []Finding
	add := func(f Finding, ok bool) {
		if ok {
			out = append(out, f)
		}
	}
	if s.ProjectID != "" {
		add(forecastOverrun(ScopeProject, s.ProjectID, "Project", s.Total, ProjectTolerancePct, "cost-report"))
	}
	for _, h := range s.Heads {
		link := "cost-report/" + h.ID
		add(consumption(h, link))
		add(forecastOverrun(ScopeCostHead, h.ID, h.Name, h.Forecast, h.TolerancePct, link))
		add(burnVsProgress(h, link))
	}
	for _, it := range s.Items {
		add(rateDrift(it))
	}
	for _, l := range s.Labour {
		add(labourOverrun(l))
	}
	return out
}

// level picks the highest threshold the value reaches. over reports whether
// value counts as past a threshold (> or ≥). ok is false when the value is
// below the lowest threshold by more than the hysteresis band.
func level(value decimal.Decimal, over func(v, t decimal.Decimal) bool, thresholds ...threshold) (string, bool) {
	for i := len(thresholds) - 1; i >= 0; i-- {
		if over(value, thresholds[i].at) {
			return thresholds[i].level, true
		}
	}
	return "", over(value, thresholds[0].at.Sub(Hysteresis))
}

type threshold struct {
	level string
	at    decimal.Decimal
}

func atLeast(v, t decimal.Decimal) bool { return v.GreaterThanOrEqual(t) }
func above(v, t decimal.Decimal) bool   { return v.GreaterThan(t) }

func shareOf(num, den Paise) decimal.Decimal {
	return decimal.NewFromInt(int64(num)).Mul(hundred).Div(decimal.NewFromInt(int64(den)))
}

// Rule 1: actual plus open commitments against the revised budget.
func consumption(h AlertHead, link string) (Finding, bool) {
	f := h.Forecast
	if f.RB <= 0 {
		return Finding{}, false
	}
	v := shareOf(f.Actual+f.Outstanding, f.RB)
	lvl, ok := level(v, atLeast,
		threshold{LevelWarn, h.WarnPct}, threshold{LevelHigh, h.HighPct}, threshold{LevelCritical, hundred})
	return Finding{
		Rule: RuleConsumption, ScopeType: ScopeCostHead, ScopeID: h.ID, Level: lvl, Value: v, Threshold: h.WarnPct, Link: link,
		Title: fmt.Sprintf("%s: %s%% of budget used", h.Name, v.StringFixed(1)),
		Why: fmt.Sprintf("Spent %s plus %s still to be billed on open orders, against a revised budget of %s. Warning at %s%%, high at %s%%, critical at 100%%.",
			FormatINR(f.Actual), FormatINR(f.Outstanding), FormatINR(f.RB), h.WarnPct.String(), h.HighPct.String()),
	}, ok
}

// Rule 2: estimate at completion over the revised budget by more than the
// tolerance. The most important rule: it is about money not yet spent.
func forecastOverrun(scope, id, name string, f Forecast, tol decimal.Decimal, link string) (Finding, bool) {
	if f.RB <= 0 {
		return Finding{}, false
	}
	v := shareOf(f.EAC-f.RB, f.RB)
	lvl, ok := level(v, above, threshold{LevelHigh, tol})
	if lvl != "" && v.GreaterThanOrEqual(pct10) {
		lvl = LevelCritical
	}
	return Finding{
		Rule: RuleForecastOverrun, ScopeType: scope, ScopeID: id, Level: lvl, Value: v, Threshold: tol, Link: link,
		Title: fmt.Sprintf("%s: forecast %s is %s%% over budget", name, FormatINR(f.EAC), v.StringFixed(2)),
		Why: fmt.Sprintf("Estimate at completion %s (spent %s + still to spend %s, %s forecast) against a revised budget of %s, so %s over. Tolerance %s%%; critical from 10%%.",
			FormatINR(f.EAC), FormatINR(f.Actual), FormatINR(f.ETC), methodName(f.Method), FormatINR(f.RB), FormatINR(f.EAC-f.RB), tol.String()),
	}, ok
}

func methodName(m string) string {
	switch m {
	case MethodQuantity:
		return "quantity-based"
	case MethodManual:
		return "PM's own"
	}
	return "remaining-budget"
}

// Rule 3: money spent running ahead of work done. Only spending counts, not
// open orders: placing a purchase order early is not a problem.
func burnVsProgress(h AlertHead, link string) (Finding, bool) {
	f := h.Forecast
	if f.RB <= 0 || f.ItemBudget <= 0 {
		return Finding{}, false
	}
	spent, done := shareOf(f.Actual, f.RB), shareOf(f.Earned, f.ItemBudget)
	v := spent.Sub(done)
	lvl, ok := level(v, above, threshold{LevelWarn, pct15}, threshold{LevelHigh, pct30})
	return Finding{
		Rule: RuleBurnVsProgress, ScopeType: ScopeCostHead, ScopeID: h.ID, Level: lvl, Value: v, Threshold: pct15, Link: link,
		Title: fmt.Sprintf("%s: %s%% of budget spent for %s%% of work done", h.Name, spent.StringFixed(1), done.StringFixed(1)),
		Why: fmt.Sprintf("Spent %s of a revised budget of %s, while measured work is worth %s of %s on the BOQ. Warning above 15 points apart, high above 30.",
			FormatINR(f.Actual), FormatINR(f.RB), FormatINR(f.Earned), FormatINR(f.ItemBudget)),
	}, ok
}

// Rule 4: cost per unit drifting above the budget rate, once 10% of the
// quantity is done.
func rateDrift(it AlertItem) (Finding, bool) {
	p := it.Progress
	if p.Budget <= 0 || p.Qty.Sign() <= 0 || p.Actual <= 0 || p.Done.LessThan(p.Qty.Mul(tenPct)) {
		return Finding{}, false
	}
	budgetRate := decimal.NewFromInt(int64(p.Budget)).Div(p.Qty)
	actualRate := decimal.NewFromInt(int64(p.Actual)).Div(p.Done)
	v := actualRate.Div(budgetRate).Sub(decimal.NewFromInt(1)).Mul(hundred)
	lvl, ok := level(v, above, threshold{LevelWarn, pct10}, threshold{LevelHigh, pct25})
	rate := func(r decimal.Decimal) string { return FormatINR(Paise(r.Round(0).IntPart())) }
	return Finding{
		Rule: RuleRateDrift, ScopeType: ScopeBOQItem, ScopeID: it.ID, Level: lvl, Value: v, Threshold: pct10, Link: "cost-report/" + it.HeadID,
		Title: fmt.Sprintf("%s: cost %s per %s is %s%% above the budget rate %s", it.Name, rate(actualRate), it.Unit, v.StringFixed(1), rate(budgetRate)),
		Why: fmt.Sprintf("%s booked for %s %s done (of %s %s); the budget is %s for the whole quantity. Warning above 10%%, high above 25%%.",
			FormatINR(p.Actual), p.Done.String(), it.Unit, p.Qty.String(), it.Unit, FormatINR(p.Budget)),
	}, ok
}

// Rule 5: man-days worked against the plan for the work done.
func labourOverrun(l AlertLabour) (Finding, bool) {
	if l.Earned.Sign() <= 0 {
		return Finding{}, false
	}
	v := l.Actual.Sub(l.Earned).Mul(hundred).Div(l.Earned)
	lvl, ok := level(v, above, threshold{LevelWarn, pct10}, threshold{LevelHigh, pct25})
	return Finding{
		Rule: RuleLabourOverrun, ScopeType: ScopeAreaActivity, ScopeID: l.ID, Level: lvl, Value: v, Threshold: pct10, Link: "labour",
		Title: fmt.Sprintf("%s: %s man-days against %s planned for the work done (%s)", l.Name, l.Actual.String(), l.Earned.String(), PercentOver(l.Actual, l.Earned)),
		Why:   "The plan for the work done is the planned man-days × the share of the quantity measured. Warning above 10% over, high above 25%.",
	}, ok
}

func levelRank(l string) int {
	switch l {
	case LevelWarn:
		return 1
	case LevelHigh:
		return 2
	case LevelCritical:
		return 3
	}
	return 0
}

// NextLevel is an open alert's level after a new finding: it only goes up.
func NextLevel(open, found string) string {
	if levelRank(found) > levelRank(open) {
		return found
	}
	return open
}

// Escalates reports whether level to is above level from.
func Escalates(from, to string) bool { return levelRank(to) > levelRank(from) }

// EmailNow reports whether an alert is emailed at once; anything else waits
// for the morning digest (report §2.3, anti-fatigue).
func EmailNow(rule, level string) bool {
	return level == LevelCritical || rule == RuleForecastOverrun
}
