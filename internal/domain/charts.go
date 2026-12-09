package domain

import (
	"math"
	"time"

	"github.com/shopspring/decimal"
)

// PlannedSCurve is the planned cumulative cost at a date when total is
// spent between start and end along a standard S-curve, (1 − cos πx)/2 of
// the time elapsed. It stands in for a schedule-based cash-flow plan until
// one is entered. The curve itself is a float; the money is rounded to the
// paisa once.
func PlannedSCurve(total Paise, start, end, at time.Time) Paise {
	if !at.After(start) {
		if !end.After(start) && !at.Before(start) {
			return total
		}
		return 0
	}
	if !at.Before(end) {
		return total
	}
	x := at.Sub(start).Hours() / end.Sub(start).Hours()
	frac := decimal.NewFromFloat((1 - math.Cos(math.Pi*x)) / 2)
	return Paise(decimal.NewFromInt(int64(total)).Mul(frac).Round(0).IntPart())
}

// Months lists the first day of every calendar month from from's month to
// to's month, inclusive (UTC dates).
func Months(from, to time.Time) []time.Time {
	m := time.Date(from.Year(), from.Month(), 1, 0, 0, 0, 0, time.UTC)
	last := time.Date(to.Year(), to.Month(), 1, 0, 0, 0, 0, time.UTC)
	var out []time.Time
	for ; !m.After(last); m = m.AddDate(0, 1, 0) {
		out = append(out, m)
	}
	return out
}

// WaterfallStep is one bar of a waterfall: a change, or a running total.
type WaterfallStep struct {
	Label  string
	Amount Paise // the change; ignored for a total
	Total  bool
}

// WaterfallBar is how a step is drawn: an invisible base, then a visible
// bar of Value. Kind is "total", "up" or "down"; End is the running total.
type WaterfallBar struct {
	Label       string
	Base, Value Paise
	Kind        string
	End         Paise
}

// Waterfall turns steps into bars: changes float from the running total,
// totals stand on zero.
func Waterfall(steps []WaterfallStep) []WaterfallBar {
	var run Paise
	out := make([]WaterfallBar, 0, len(steps))
	for _, s := range steps {
		switch {
		case s.Total:
			if run == 0 {
				run = s.Amount
			}
			out = append(out, WaterfallBar{Label: s.Label, Value: run, Kind: "total", End: run})
		case s.Amount >= 0:
			out = append(out, WaterfallBar{Label: s.Label, Base: run, Value: s.Amount, Kind: "up", End: run + s.Amount})
			run += s.Amount
		default:
			run += s.Amount
			out = append(out, WaterfallBar{Label: s.Label, Base: run, Value: -s.Amount, Kind: "down", End: run})
		}
	}
	return out
}
