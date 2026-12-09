package domain

import (
	"testing"
	"time"
)

func TestPlannedSCurve(t *testing.T) {
	start, end := day("2026-06-01"), day("2027-06-01")
	total := Paise(8_00_00_000_00)
	tests := []struct {
		at   string
		want Paise
	}{
		{"2026-05-01", 0},
		{"2026-06-01", 0},
		{"2026-12-01", 4_01_72_14_153}, // 183 of 365 days: 8 Cr × (1 − cos(π × 183/365))/2
		{"2027-06-01", total},
		{"2028-01-01", total},
	}
	for _, tt := range tests {
		if got := PlannedSCurve(total, start, end, day(tt.at)); got != tt.want {
			t.Errorf("PlannedSCurve at %s = %d, want %d", tt.at, got, tt.want)
		}
	}
	if got := PlannedSCurve(total, start, start, day("2026-07-01")); got != total {
		t.Errorf("a zero-length plan is complete at once, got %d", got)
	}
}

func TestMonths(t *testing.T) {
	got := Months(day("2026-11-15"), day("2027-02-03"))
	want := []string{"2026-11-01", "2026-12-01", "2027-01-01", "2027-02-01"}
	if len(got) != len(want) {
		t.Fatalf("Months = %v", got)
	}
	for i := range want {
		if got[i].Format(time.DateOnly) != want[i] {
			t.Errorf("month %d = %s, want %s", i, got[i].Format(time.DateOnly), want[i])
		}
	}
	if Months(day("2027-01-01"), day("2026-01-01")) != nil {
		t.Error("an empty range has no months")
	}
}

func TestWaterfall(t *testing.T) {
	bars := Waterfall([]WaterfallStep{
		{Label: "OB", Amount: 1000, Total: true},
		{Label: "Variations", Amount: 50},
		{Label: "RB", Total: true},
		{Label: "Steel", Amount: 120},
		{Label: "Plaster", Amount: -40},
		{Label: "EAC", Total: true},
	})
	want := []WaterfallBar{
		{Label: "OB", Base: 0, Value: 1000, Kind: "total", End: 1000},
		{Label: "Variations", Base: 1000, Value: 50, Kind: "up", End: 1050},
		{Label: "RB", Base: 0, Value: 1050, Kind: "total", End: 1050},
		{Label: "Steel", Base: 1050, Value: 120, Kind: "up", End: 1170},
		{Label: "Plaster", Base: 1130, Value: 40, Kind: "down", End: 1130},
		{Label: "EAC", Base: 0, Value: 1130, Kind: "total", End: 1130},
	}
	for i := range want {
		if bars[i] != want[i] {
			t.Errorf("bar %d = %+v, want %+v", i, bars[i], want[i])
		}
	}
}
