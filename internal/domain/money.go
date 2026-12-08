// Package domain holds the pure business logic: money, forecasts, labour and
// alert rules. Nothing here touches the database or HTTP.
package domain

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"
)

// Paise is an amount of Indian money in paise (1 rupee = 100 paise).
// All money in CBMS is Paise in Go and bigint paise in Postgres.
type Paise int64

const (
	paisePerRupee = 100
	paisePerLakh  = 100_000 * paisePerRupee
	paisePerCrore = 100 * paisePerLakh
)

// Rupees returns the whole-rupee part, truncated toward zero.
func (p Paise) Rupees() int64 { return int64(p) / paisePerRupee }

// String formats with FormatINR, so %v prints readable money.
func (p Paise) String() string { return FormatINR(p) }

// FormatINR formats paise as rupees with Indian digit grouping:
// 1234567890 → "₹1,23,45,678.90". This is the only place money is formatted.
func FormatINR(p Paise) string {
	neg, abs := splitSign(p)
	s := groupIndian(abs/paisePerRupee) + fmt.Sprintf(".%02d", abs%paisePerRupee)
	return sign(neg) + "₹" + s
}

// FormatINRCompact formats for dashboards: below 1 lakh as whole rupees
// ("₹45,678"), then lakhs ("₹14.20 L") and crores ("₹8.00 Cr") to 2 decimals.
func FormatINRCompact(p Paise) string {
	neg, abs := splitSign(p)
	var s string
	switch {
	case abs >= paisePerCrore || roundDiv(abs, paisePerLakh/100) >= 100*100:
		s = twoDecimals(roundDiv(abs, paisePerCrore/100)) + " Cr"
	case abs >= paisePerLakh:
		s = twoDecimals(roundDiv(abs, paisePerLakh/100)) + " L"
	default:
		s = groupIndian(roundDiv(abs, paisePerRupee))
	}
	return sign(neg) + "₹" + s
}

// ParseRupees parses user input such as "1,23,456.50", "₹72,000" or "Rs 500"
// into paise. More than two decimal places is an error, never silent rounding.
func ParseRupees(s string) (Paise, error) {
	in := s
	s = strings.TrimSpace(s)
	for _, prefix := range []string{"₹", "Rs.", "Rs", "INR"} {
		s = strings.TrimSpace(strings.TrimPrefix(s, prefix))
	}
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	for _, prefix := range []string{"₹", "Rs.", "Rs"} {
		s = strings.TrimSpace(strings.TrimPrefix(s, prefix))
	}
	s = strings.ReplaceAll(s, ",", "")
	if s == "" {
		return 0, fmt.Errorf("parse amount %q: empty", in)
	}
	whole, frac, hasDot := strings.Cut(s, ".")
	if hasDot && (len(frac) == 0 || len(frac) > 2) {
		return 0, fmt.Errorf("parse amount %q: use at most 2 decimal places", in)
	}
	if !allDigits(whole) || !allDigits(frac) || whole == "" {
		return 0, fmt.Errorf("parse amount %q: not a number", in)
	}
	r, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || r > math.MaxInt64/paisePerRupee-1 {
		return 0, fmt.Errorf("parse amount %q: too large", in)
	}
	for len(frac) < 2 {
		frac += "0"
	}
	f, _ := strconv.ParseInt(frac, 10, 64)
	p := Paise(r*paisePerRupee + f)
	if neg {
		p = -p
	}
	return p, nil
}

// AmountFromQtyRate returns qty × rate rounded to the nearest paisa, half away
// from zero. Use it for every BOQ amount, bill line and labour cost.
func AmountFromQtyRate(qty decimal.Decimal, rate Paise) Paise {
	v := qty.Mul(decimal.NewFromInt(int64(rate))).Round(0)
	return Paise(v.IntPart())
}

func splitSign(p Paise) (bool, int64) {
	if p < 0 {
		return true, -int64(p)
	}
	return false, int64(p)
}

func sign(neg bool) string {
	if neg {
		return "-"
	}
	return ""
}

// groupIndian groups digits as 1,23,45,678: last three, then pairs.
func groupIndian(n int64) string {
	s := strconv.FormatInt(n, 10)
	if len(s) <= 3 {
		return s
	}
	head, tail := s[:len(s)-3], s[len(s)-3:]
	var parts []string
	for len(head) > 2 {
		parts = append([]string{head[len(head)-2:]}, parts...)
		head = head[:len(head)-2]
	}
	parts = append([]string{head}, parts...)
	return strings.Join(parts, ",") + "," + tail
}

// roundDiv divides non-negative a by b, rounding half up.
func roundDiv(a, b int64) int64 { return (a + b/2) / b }

// twoDecimals renders hundredths (1420 → "14.20") with Indian grouping.
func twoDecimals(hundredths int64) string {
	return groupIndian(hundredths/100) + fmt.Sprintf(".%02d", hundredths%100)
}

func allDigits(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
