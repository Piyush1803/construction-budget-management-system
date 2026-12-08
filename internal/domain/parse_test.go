package domain

import (
	"testing"

	"github.com/shopspring/decimal"
)

func TestParseQty(t *testing.T) {
	ok := map[string]string{
		"12":          "12",
		"12.5":        "12.5",
		" 1,234.567 ": "1234.567",
		"0":           "0",
		"0.001":       "0.001",
	}
	for in, want := range ok {
		got, err := ParseQty(in)
		if err != nil || !got.Equal(decimal.RequireFromString(want)) {
			t.Errorf("ParseQty(%q) = %v, %v; want %s", in, got, err, want)
		}
	}
	for _, in := range []string{"", "-1", "1.2345", "abc", "1e5", "100000000000", "NaN"} {
		if _, err := ParseQty(in); err == nil {
			t.Errorf("ParseQty(%q) should fail", in)
		}
	}
}

func TestParsePct(t *testing.T) {
	for in, want := range map[string]string{"80": "80", "92.5": "92.5", "0": "0", "100": "100", "99.99": "99.99"} {
		got, err := ParsePct(in)
		if err != nil || !got.Equal(decimal.RequireFromString(want)) {
			t.Errorf("ParsePct(%q) = %v, %v; want %s", in, got, err, want)
		}
	}
	for _, in := range []string{"", "-1", "100.01", "12.345", "x"} {
		if _, err := ParsePct(in); err == nil {
			t.Errorf("ParsePct(%q) should fail", in)
		}
	}
}

func TestCheckThresholds(t *testing.T) {
	d := decimal.RequireFromString
	tests := []struct {
		warn, high, tol string
		ok              bool
	}{
		{"80", "95", "2", true},
		{"95", "95", "0", true},
		{"96", "95", "2", false},
		{"0", "95", "2", false},
		{"80", "100", "100", true},
	}
	for _, tt := range tests {
		err := CheckThresholds(d(tt.warn), d(tt.high), d(tt.tol))
		if (err == nil) != tt.ok {
			t.Errorf("CheckThresholds(%s,%s,%s) err=%v, want ok=%v", tt.warn, tt.high, tt.tol, err, tt.ok)
		}
	}
}
