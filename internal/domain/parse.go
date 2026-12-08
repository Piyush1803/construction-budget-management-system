package domain

import (
	"errors"
	"strings"

	"github.com/shopspring/decimal"
)

var (
	maxQty  = decimal.New(1, 11) // numeric(14,3) holds < 10^11
	hundred = decimal.NewFromInt(100)
)

// ParseQty parses a quantity: not negative, at most 3 decimals, commas allowed.
func ParseQty(s string) (decimal.Decimal, error) {
	d, err := parsePlainDecimal(s, 3)
	if err != nil {
		return decimal.Zero, errors.New("enter a quantity like 12.5 (up to 3 decimals)")
	}
	if d.GreaterThanOrEqual(maxQty) {
		return decimal.Zero, errors.New("quantity is too large")
	}
	return d, nil
}

// ParsePct parses a percentage from 0 to 100 with at most 2 decimals.
func ParsePct(s string) (decimal.Decimal, error) {
	d, err := parsePlainDecimal(s, 2)
	if err != nil || d.GreaterThan(hundred) {
		return decimal.Zero, errors.New("enter a percentage from 0 to 100")
	}
	return d, nil
}

// CheckThresholds enforces 0 < warn <= high <= 100 and 0 <= tolerance <= 100,
// the same rule as the cost_heads CHECK constraint.
func CheckThresholds(warn, high, tolerance decimal.Decimal) error {
	if !warn.IsPositive() || warn.GreaterThan(high) || high.GreaterThan(hundred) {
		return errors.New("warning % must be above 0 and not above high %, which must not exceed 100")
	}
	if tolerance.IsNegative() || tolerance.GreaterThan(hundred) {
		return errors.New("forecast tolerance must be from 0 to 100")
	}
	return nil
}

// parsePlainDecimal accepts digits, commas and one point; no sign, no exponent.
func parsePlainDecimal(s string, maxDecimals int) (decimal.Decimal, error) {
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", "")
	whole, frac, hasPoint := strings.Cut(s, ".")
	if whole == "" || !allDigits(whole) || (hasPoint && (frac == "" || !allDigits(frac))) || len(frac) > maxDecimals {
		return decimal.Zero, errors.New("not a number")
	}
	return decimal.NewFromString(s)
}
