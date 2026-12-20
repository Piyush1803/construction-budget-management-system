package domain

import (
	"errors"

	"github.com/shopspring/decimal"
)

// Commitment statuses, as stored in commitments.status.
const (
	CommitOpen      = "open"
	CommitClosed    = "closed"
	CommitCancelled = "cancelled"
)

// BillAmounts is the money on one cost entry. Net payable is what the
// vendor is paid: taxable + GST − TDS − retention − other deductions.
type BillAmounts struct {
	Taxable, GST, TDS, Retention, Other, Net Paise
}

// pctOf returns p × pct / 100, rounded to the paisa (half away from zero).
func pctOf(p Paise, pct decimal.Decimal) Paise {
	return Paise(decimal.NewFromInt(int64(p)).Mul(pct).Div(hundred).Round(0).IntPart())
}

// ComputeBill works out a bill from its taxable value and the rates on it.
// Rates are given per entry because GST and TDS rates differ by item and
// change over time. TDS and retention are taken on the taxable value. A
// negative taxable value is a credit note, which carries GST but no TDS or
// retention.
func ComputeBill(taxable Paise, gstRate, tdsRate, retentionPct decimal.Decimal, other Paise) (BillAmounts, error) {
	if taxable == 0 {
		return BillAmounts{}, errors.New("the taxable value cannot be zero")
	}
	if other < 0 {
		return BillAmounts{}, errors.New("other deductions cannot be negative")
	}
	if taxable < 0 && (tdsRate.Sign() != 0 || retentionPct.Sign() != 0 || other != 0) {
		return BillAmounts{}, errors.New("a credit note cannot carry TDS, retention or other deductions")
	}
	b := BillAmounts{
		Taxable:   taxable,
		GST:       pctOf(taxable, gstRate),
		TDS:       pctOf(taxable, tdsRate),
		Retention: pctOf(taxable, retentionPct),
		Other:     other,
	}
	b.Net = b.Taxable + b.GST - b.TDS - b.Retention - b.Other
	if taxable > 0 && b.Net < 0 {
		return BillAmounts{}, errors.New("the deductions are larger than the bill")
	}
	return b, nil
}

// Cost is the amount a bill adds to actual cost (report §2.2: booked, not
// paid). TDS, retention and other deductions change what is paid, not what
// the work cost. GST counts only when the project's budget includes GST.
func (b BillAmounts) Cost(gstInclusive bool) Paise {
	if gstInclusive {
		return b.Taxable + b.GST
	}
	return b.Taxable
}

// Outstanding is a commitment's committed-not-yet-billed value. Closed and
// cancelled commitments expect no more bills.
func Outstanding(amount, billed Paise, status string) Paise {
	if status != CommitOpen || billed >= amount {
		return 0
	}
	return amount - billed
}

// Forecast methods: how a head's ETC was worked out.
const (
	MethodBudget   = "budget"   // max(RB − A, committed-not-billed)
	MethodQuantity = "quantity" // measured items forecast from their unit cost so far
	MethodManual   = "manual"   // the PM's own figure
)

// ItemProgress is one BOQ item's budget, progress and cost so far.
type ItemProgress struct {
	Budget      Paise           // original budget line + approved variations on the item
	Qty, Done   decimal.Decimal // BOQ quantity and measured quantity to date
	Actual      Paise           // cost booked against the item
	Outstanding Paise           // committed-not-billed against the item
}

var tenPct = decimal.NewFromFloat(0.1)

// QuantityETC forecasts the cost to finish one item from what it has cost
// per unit so far (report §2.2): (BOQ qty − qty done) × A / qty done, but
// never less than what is still committed on it. It applies only once at
// least 10% of the quantity is done and some cost is booked; ok is false
// otherwise, and the item is forecast with the rest of its head.
func QuantityETC(it ItemProgress) (etc Paise, ok bool) {
	if it.Qty.Sign() <= 0 || it.Done.Sign() <= 0 || it.Actual <= 0 || it.Done.LessThan(it.Qty.Mul(tenPct)) {
		return 0, false
	}
	left := it.Qty.Sub(it.Done)
	if left.Sign() > 0 {
		etc = Paise(left.Mul(decimal.NewFromInt(int64(it.Actual))).Div(it.Done).Round(0).IntPart())
	}
	return max(etc, it.Outstanding), true
}

// earned is the item budget × physical progress (capped at 100%).
func (it ItemProgress) earned() Paise {
	if it.Qty.Sign() <= 0 {
		return 0
	}
	frac := decimal.Min(it.Done.Div(it.Qty), decimal.NewFromInt(1))
	return Paise(decimal.NewFromInt(int64(it.Budget)).Mul(frac).Round(0).IntPart())
}

// HeadCost is one cost head's own figures (not including its sub-heads).
type HeadCost struct {
	RB          Paise // revised budget
	Committed   Paise // open and closed commitments (cancelled ones excluded)
	Actual      Paise
	Outstanding Paise // committed-not-billed
	Items       []ItemProgress
	ManualETC   *Paise // set when the PM overrides the forecast
}

// Forecast is a head's cost position (report §2.2).
type Forecast struct {
	RB, Committed, Actual, Outstanding Paise
	ETC, EAC, VAC                      Paise
	Method                             string // "" for a roll-up
	// Physical progress = Earned / ItemBudget: BOQ-item budget weighted by
	// the share of each item's quantity measured as done.
	ItemBudget, Earned Paise
}

// ForecastHead computes ETC, EAC and VAC for one head:
//   - a manual ETC replaces the calculation;
//   - otherwise each measured item (see QuantityETC) is forecast from its
//     unit cost, and the rest of the head gets max(RB − A, committed-not-
//     billed) on what is left of its budget, cost and commitments;
//   - EAC = A + ETC and VAC = RB − EAC (negative = overrun).
func ForecastHead(h HeadCost) Forecast {
	f := Forecast{RB: h.RB, Committed: h.Committed, Actual: h.Actual, Outstanding: h.Outstanding, Method: MethodBudget}
	restRB, restA, restOut := h.RB, h.Actual, h.Outstanding
	var itemsETC Paise
	for _, it := range h.Items {
		f.ItemBudget += it.Budget
		f.Earned += it.earned()
		if etc, ok := QuantityETC(it); ok {
			itemsETC += etc
			restRB -= it.Budget
			restA -= it.Actual
			restOut -= it.Outstanding
			f.Method = MethodQuantity
		}
	}
	switch {
	case h.ManualETC != nil:
		f.ETC, f.Method = *h.ManualETC, MethodManual
	default:
		f.ETC = itemsETC + max(restRB-restA, restOut, 0)
	}
	f.EAC = f.Actual + f.ETC
	f.VAC = f.RB - f.EAC
	return f
}

func (f Forecast) add(o Forecast) Forecast {
	return Forecast{
		RB: f.RB + o.RB, Committed: f.Committed + o.Committed, Actual: f.Actual + o.Actual,
		Outstanding: f.Outstanding + o.Outstanding, ETC: f.ETC + o.ETC, EAC: f.EAC + o.EAC, VAC: f.VAC + o.VAC,
		ItemBudget: f.ItemBudget + o.ItemBudget, Earned: f.Earned + o.Earned,
	}
}

// Add sums two forecasts, e.g. projects on a portfolio page.
func (f Forecast) Add(o Forecast) Forecast { return f.add(o) }

// RollUpForecast adds each head into its parent, like RollUp. A parent with
// sub-heads shows their sum and no method; a head on its own keeps its own.
func RollUpForecast(by map[string]Forecast, parent map[string]string) map[string]Forecast {
	out := make(map[string]Forecast, len(by))
	hasChild := map[string]bool{}
	for h := range by {
		if p := parent[h]; p != "" {
			hasChild[p] = true
		}
	}
	for h, f := range by {
		out[h] = out[h].add(f)
		if p := parent[h]; p != "" {
			out[p] = out[p].add(f)
		}
	}
	for h, f := range by {
		if !hasChild[h] {
			o := out[h]
			o.Method = f.Method
			out[h] = o
		}
	}
	return out
}

// TotalForecast sums every head (pass un-rolled figures).
func TotalForecast(by map[string]Forecast) Forecast {
	var t Forecast
	for _, f := range by {
		t = t.add(f)
	}
	return t
}

// GaugePercent is num/den in percent, rounded to one decimal and held to
// 0–100, for drawing a progress gauge. Display geometry only: amounts stay
// in Paise, and the label beside a gauge comes from Percent.
func GaugePercent(num, den Paise) float64 {
	if den <= 0 || num <= 0 {
		return 0
	}
	p, _ := decimal.NewFromInt(int64(num)).Mul(hundred).Div(decimal.NewFromInt(int64(den))).Round(1).Float64()
	return min(p, 100)
}

// Percent formats num/den as a percentage with one decimal, "—" when den is 0.
func Percent(num, den Paise) string {
	if den == 0 {
		return "—"
	}
	return decimal.NewFromInt(int64(num)).Mul(hundred).Div(decimal.NewFromInt(int64(den))).StringFixed(1) + "%"
}
