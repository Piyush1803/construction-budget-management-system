package domain

import (
	"testing"

	"github.com/shopspring/decimal"
)

func TestFormatINR(t *testing.T) {
	tests := []struct {
		paise Paise
		want  string
	}{
		{0, "₹0.00"},
		{5, "₹0.05"},
		{99, "₹0.99"},
		{100, "₹1.00"},
		{99999, "₹999.99"},
		{100000, "₹1,000.00"},
		{1000000, "₹10,000.00"},
		{10000000, "₹1,00,000.00"},
		{1234567890, "₹1,23,45,678.90"},
		{8000000000, "₹8,00,00,000.00"},
		{123456789012345, "₹12,34,56,78,90,123.45"},
		{-1234567890, "-₹1,23,45,678.90"},
		{-5, "-₹0.05"},
	}
	for _, tt := range tests {
		if got := FormatINR(tt.paise); got != tt.want {
			t.Errorf("FormatINR(%d) = %q, want %q", tt.paise, got, tt.want)
		}
	}
}

func TestFormatINRCompact(t *testing.T) {
	tests := []struct {
		paise Paise
		want  string
	}{
		{0, "₹0"},
		{4567800, "₹45,678"},              // below 1 lakh: whole rupees
		{10000000, "₹1.00 L"},             // 1 lakh
		{142000000, "₹14.20 L"},           // the demo overrun story
		{999950000, "₹1.00 Cr"},           // ₹99,99,500 = 99.995 L rounds up to 1 crore
		{999940000, "₹99.99 L"},
		{8000000000, "₹8.00 Cr"},
		{-142000000, "-₹14.20 L"},
		{123456780000, "₹123.46 Cr"},
	}
	for _, tt := range tests {
		if got := FormatINRCompact(tt.paise); got != tt.want {
			t.Errorf("FormatINRCompact(%d) = %q, want %q", tt.paise, got, tt.want)
		}
	}
}

func TestParseRupees(t *testing.T) {
	tests := []struct {
		in      string
		want    Paise
		wantErr bool
	}{
		{"0", 0, false},
		{"1", 100, false},
		{"1.5", 150, false},
		{"1.05", 105, false},
		{"₹1,23,45,678.90", 1234567890, false},
		{"  72,000 ", 7200000, false},
		{"-14.2", -1420, false},
		{"Rs 500", 50000, false},
		{"Rs. 500.50", 50050, false},
		{"1.005", 0, true}, // more than 2 decimals is rejected, not silently rounded
		{"", 0, true},
		{"abc", 0, true},
		{"1.2.3", 0, true},
		{"99999999999999999999", 0, true}, // overflow
	}
	for _, tt := range tests {
		got, err := ParseRupees(tt.in)
		if (err != nil) != tt.wantErr {
			t.Errorf("ParseRupees(%q) err = %v, wantErr %v", tt.in, err, tt.wantErr)
			continue
		}
		if !tt.wantErr && got != tt.want {
			t.Errorf("ParseRupees(%q) = %d, want %d", tt.in, got, tt.want)
		}
	}
}

func TestAmountFromQtyRate(t *testing.T) {
	tests := []struct {
		qty  string
		rate Paise
		want Paise
	}{
		{"1150", 900000, 1035000000},   // SS-01: 1,150 cum × ₹9,000 = ₹1,03,50,000
		{"120", 7200000, 864000000},    // SS-02: 120 MT × ₹72,000
		{"0.001", 12345, 12},           // 12.345 paise rounds half away from zero → 12
		{"0.003", 50, 0},               // 0.15 paise → 0
		{"2.5", 1, 3},                  // 2.5 paise → 3 (half away from zero)
		{"-2.5", 1, -3},
		{"12.345", 28000, 345660},      // 12.345 sqm × ₹280
	}
	for _, tt := range tests {
		got := AmountFromQtyRate(decimal.RequireFromString(tt.qty), tt.rate)
		if got != tt.want {
			t.Errorf("AmountFromQtyRate(%s, %d) = %d, want %d", tt.qty, tt.rate, got, tt.want)
		}
	}
}
