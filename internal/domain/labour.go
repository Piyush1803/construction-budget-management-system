package domain

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// WageRate is a trade's daily wage from a date on (report §2.4: per
// project, per trade, effective-dated).
type WageRate struct {
	From  time.Time
	Daily Paise
}

// WageOn returns the rate in force on day: the latest rate whose From is on
// or before day. ok is false when no rate had started yet.
func WageOn(rates []WageRate, day time.Time) (Paise, bool) {
	var best *WageRate
	for i := range rates {
		r := &rates[i]
		if !r.From.After(day) && (best == nil || r.From.After(best.From)) {
			best = r
		}
	}
	if best == nil {
		return 0, false
	}
	return best.Daily, true
}

// Headcount is the number of workers of one trade on one day.
type Headcount struct {
	Day   time.Time
	Count int64
}

// LabourCost prices attendance at the wage in force on each day. unpriced
// is the man-days that had no wage rate yet.
func LabourCost(days []Headcount, rates []WageRate) (cost Paise, unpriced int64) {
	for _, h := range days {
		w, ok := WageOn(rates, h.Day)
		if !ok {
			unpriced += h.Count
			continue
		}
		cost += Paise(h.Count) * w
	}
	return cost, unpriced
}

// Norm is a labour constant: man-days of one trade per unit of an activity.
type Norm struct {
	Trade   string
	Unit    string
	PerUnit decimal.Decimal
}

// AreaQty is the part of a BOQ item's quantity in one area.
type AreaQty struct {
	Area string
	Qty  decimal.Decimal
}

// PlanItem is a BOQ item as the labour plan sees it.
type PlanItem struct {
	ID, Activity, Unit string
	Area               string // the item's own area, "" for none
	Qty                decimal.Decimal
	Splits             []AreaQty // quantity by area, for an item without its own area
}

// PlanLine is one planned area × BOQ item × trade.
type PlanLine struct {
	Item, Area, Trade string
	Qty, Mandays      decimal.Decimal
	Cost              Paise
}

// PlanIssue explains why (part of) an item is not planned or not priced.
type PlanIssue struct {
	Item, Message string
}

func normUnit(u string) string { return strings.ToLower(strings.TrimSpace(u)) }

// BuildLabourPlan computes planned labour (report §2.4): for each BOQ item
// with an activity, and each part of its quantity by area, planned man-days
// = qty × labour constant per trade (rounded to 3 decimals), and planned
// cost = man-days × the trade's daily wage. Quantity not split to an area
// stays on the item's own area ("" when it has none).
func BuildLabourPlan(items []PlanItem, norms map[string][]Norm, wages map[string]Paise) ([]PlanLine, []PlanIssue) {
	var lines []PlanLine
	var issues []PlanIssue
	noWage := map[string]bool{}
	for _, it := range items {
		if it.Activity == "" {
			continue
		}
		ns := norms[it.Activity]
		if len(ns) == 0 {
			issues = append(issues, PlanIssue{it.ID, fmt.Sprintf("activity %s has no labour norms", it.Activity)})
			continue
		}
		if u := normUnit(ns[0].Unit); u != normUnit(it.Unit) {
			issues = append(issues, PlanIssue{it.ID, fmt.Sprintf("the item is measured in %s but activity %s is in %s", it.Unit, it.Activity, ns[0].Unit)})
			continue
		}
		parts := append([]AreaQty(nil), it.Splits...)
		var split decimal.Decimal
		for _, s := range it.Splits {
			split = split.Add(s.Qty)
		}
		if split.GreaterThan(it.Qty) {
			issues = append(issues, PlanIssue{it.ID, fmt.Sprintf("the quantities by area add up to %s, more than the BOQ quantity %s", split, it.Qty)})
			continue
		}
		if rest := it.Qty.Sub(split); rest.Sign() > 0 {
			parts = append(parts, AreaQty{Area: it.Area, Qty: rest})
		}
		for _, p := range parts {
			for _, n := range ns {
				if n.PerUnit.Sign() <= 0 {
					continue
				}
				md := p.Qty.Mul(n.PerUnit).Round(3)
				w, ok := wages[n.Trade]
				if !ok && !noWage[it.ID+"|"+n.Trade] {
					noWage[it.ID+"|"+n.Trade] = true
					issues = append(issues, PlanIssue{it.ID, "no wage rate for " + n.Trade + " yet, so its cost is not planned"})
				}
				lines = append(lines, PlanLine{
					Item: it.ID, Area: p.Area, Trade: n.Trade, Qty: p.Qty, Mandays: md, Cost: AmountFromQtyRate(md, w),
				})
			}
		}
	}
	return lines, issues
}

// EarnedMandays is the man-days the plan allows for the work done so far:
// planned × min(1, done / planned qty), to 3 decimals.
func EarnedMandays(planned, plannedQty, done decimal.Decimal) decimal.Decimal {
	if plannedQty.Sign() <= 0 || done.Sign() <= 0 {
		return decimal.Zero
	}
	frac := decimal.Min(done.Div(plannedQty), decimal.NewFromInt(1))
	return planned.Mul(frac).Round(3)
}

// PercentOver formats how far actual is above (+) or below (−) plan.
func PercentOver(actual, plan decimal.Decimal) string {
	if plan.Sign() <= 0 {
		return "—"
	}
	p := actual.Sub(plan).Mul(hundred).Div(plan)
	s := p.StringFixed(1) + "%"
	if p.Round(1).Sign() > 0 {
		s = "+" + s
	}
	return s
}

// DefaultTrade and DefaultNorm are the editable starting library.
type DefaultTrade struct {
	Name, NameHi, Skill string
}

type DefaultNorm struct {
	Activity, Description, Unit, Trade string
	PerUnit                            decimal.Decimal
	Source                             string
}

// DefaultLabourLibrary returns the trades and labour constants of report
// §2.4. The constants are illustrative, in the style of IS 7272 (Part 1)
// and CPWD DAR, and must be checked against DAR 2023 before a client
// relies on them; the source text says so.
func DefaultLabourLibrary() ([]DefaultTrade, []DefaultNorm) {
	trades := []DefaultTrade{
		{"Mason", "राजमिस्त्री", "skilled"},
		{"Carpenter", "बढ़ई", "skilled"},
		{"Bar bender", "सरिया मिस्त्री", "skilled"},
		{"Electrician", "बिजली मिस्त्री", "skilled"},
		{"Plumber", "प्लंबर", "skilled"},
		{"Painter", "पेंटर", "semi"},
		{"Welder", "वेल्डर", "skilled"},
		{"Beldar", "बेलदार", "unskilled"},
		{"Bhisti", "भिश्ती", "unskilled"},
	}
	src := "Editable default (report §2.4, IS 7272 / DAR style); verify against CPWD DAR 2023"
	n := func(act, desc, unit, trade, per string) DefaultNorm {
		return DefaultNorm{act, desc, unit, trade, decimal.RequireFromString(per), src}
	}
	norms := []DefaultNorm{
		n("EXC", "Excavation in ordinary soil up to 1.5 m", "cum", "Beldar", "0.40"),
		n("PCC", "PCC 1:4:8", "cum", "Mason", "0.10"),
		n("PCC", "PCC 1:4:8", "cum", "Beldar", "1.60"),
		n("PCC", "PCC 1:4:8", "cum", "Bhisti", "0.70"),
		n("RCC", "RCC in slab/beam, excluding steel and shuttering", "cum", "Mason", "0.17"),
		n("RCC", "RCC in slab/beam, excluding steel and shuttering", "cum", "Beldar", "2.00"),
		n("RCC", "RCC in slab/beam, excluding steel and shuttering", "cum", "Bhisti", "0.90"),
		n("REBAR", "Reinforcement cutting, bending and binding", "MT", "Bar bender", "6.0"),
		n("REBAR", "Reinforcement cutting, bending and binding", "MT", "Beldar", "6.0"),
		n("SHUTTER", "Shuttering for slabs", "sqm", "Carpenter", "0.25"),
		n("SHUTTER", "Shuttering for slabs", "sqm", "Beldar", "0.25"),
		n("BRICK", "Brickwork in CM 1:6", "cum", "Mason", "0.70"),
		n("BRICK", "Brickwork in CM 1:6", "cum", "Beldar", "1.10"),
		n("PLASTER", "12 mm cement plaster", "sqm", "Mason", "0.08"),
		n("PLASTER", "12 mm cement plaster", "sqm", "Beldar", "0.08"),
		n("TILE", "Vitrified tile flooring", "sqm", "Mason", "0.12"),
		n("TILE", "Vitrified tile flooring", "sqm", "Beldar", "0.10"),
		n("PAINT", "Acrylic emulsion, 2 coats", "sqm", "Painter", "0.025"),
		n("PAINT", "Acrylic emulsion, 2 coats", "sqm", "Beldar", "0.02"),
	}
	return trades, norms
}

// SortPlanLines orders lines by the given item order, then area, then trade
// order, for stable display and storage.
func SortPlanLines(lines []PlanLine, itemOrder, tradeOrder map[string]int) {
	sort.SliceStable(lines, func(i, j int) bool {
		a, b := lines[i], lines[j]
		if itemOrder[a.Item] != itemOrder[b.Item] {
			return itemOrder[a.Item] < itemOrder[b.Item]
		}
		if a.Area != b.Area {
			return a.Area < b.Area
		}
		return tradeOrder[a.Trade] < tradeOrder[b.Trade]
	})
}
