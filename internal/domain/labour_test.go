package domain

import (
	"testing"
	"time"
)

func day(s string) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestWageOn(t *testing.T) {
	rates := []WageRate{
		{From: day("2026-10-01"), Daily: 105000},
		{From: day("2026-04-01"), Daily: 100000},
	}
	tests := []struct {
		on     string
		want   Paise
		wantOK bool
	}{
		{"2026-03-31", 0, false}, // before the first rate
		{"2026-04-01", 100000, true},
		{"2026-09-30", 100000, true},
		{"2026-10-01", 105000, true},
		{"2027-01-15", 105000, true},
	}
	for _, tt := range tests {
		got, ok := WageOn(rates, day(tt.on))
		if got != tt.want || ok != tt.wantOK {
			t.Errorf("WageOn(%s) = %d, %v; want %d, %v", tt.on, got, ok, tt.want, tt.wantOK)
		}
	}
	if _, ok := WageOn(nil, day("2026-05-01")); ok {
		t.Error("no rates must give no wage")
	}
}

func TestBuildLabourPlan(t *testing.T) {
	norms := map[string][]Norm{
		"BRICK": {
			{Trade: "mason", Unit: "cum", PerUnit: d("0.70")},
			{Trade: "beldar", Unit: "cum", PerUnit: d("1.10")},
		},
		"PLASTER": {{Trade: "mason", Unit: "sqm", PerUnit: d("0.08")}, {Trade: "beldar", Unit: "sqm", PerUnit: d("0")}},
		"PAINT":   {{Trade: "painter", Unit: "sqm", PerUnit: d("0.025")}},
	}
	wages := map[string]Paise{"mason": 105000, "beldar": 75000}
	items := []PlanItem{
		{ // split over two floors; the rest stays unassigned
			ID: "ms", Activity: "BRICK", Unit: "CUM ", Qty: d("650"),
			Splits: []AreaQty{{Area: "f3", Qty: d("130")}, {Area: "f4", Qty: d("120")}},
		},
		{ID: "pl", Activity: "PLASTER", Unit: "sqm", Qty: d("1000.5"), Area: "f1"}, // item with its own area
		{ID: "pt", Activity: "PAINT", Unit: "sqm", Qty: d("100")},                  // no wage for painters
		{ID: "ew", Activity: "", Unit: "cum", Qty: d("10")},                        // no activity: not planned
		{ID: "bad", Activity: "BRICK", Unit: "sqm", Qty: d("10")},                  // unit mismatch
		{ID: "over", Activity: "BRICK", Unit: "cum", Qty: d("10"), Splits: []AreaQty{{Area: "f3", Qty: d("11")}}},
		{ID: "gone", Activity: "TILE", Unit: "sqm", Qty: d("10")}, // activity without norms
	}
	lines, issues := BuildLabourPlan(items, norms, wages)
	want := []PlanLine{
		{Item: "ms", Area: "f3", Trade: "mason", Qty: d("130"), Mandays: d("91"), Cost: 9555000},
		{Item: "ms", Area: "f3", Trade: "beldar", Qty: d("130"), Mandays: d("143"), Cost: 10725000},
		{Item: "ms", Area: "f4", Trade: "mason", Qty: d("120"), Mandays: d("84"), Cost: 8820000},
		{Item: "ms", Area: "f4", Trade: "beldar", Qty: d("120"), Mandays: d("132"), Cost: 9900000},
		{Item: "ms", Area: "", Trade: "mason", Qty: d("400"), Mandays: d("280"), Cost: 29400000},
		{Item: "ms", Area: "", Trade: "beldar", Qty: d("400"), Mandays: d("440"), Cost: 33000000},
		// 1000.5 x 0.08 = 80.04 man-days x ₹1,050 = ₹84,042
		{Item: "pl", Area: "f1", Trade: "mason", Qty: d("1000.5"), Mandays: d("80.04"), Cost: 8404200},
		{Item: "pt", Area: "", Trade: "painter", Qty: d("100"), Mandays: d("2.5"), Cost: 0},
	}
	if len(lines) != len(want) {
		t.Fatalf("got %d lines, want %d: %+v", len(lines), len(want), lines)
	}
	for i := range want {
		g, w := lines[i], want[i]
		if g.Item != w.Item || g.Area != w.Area || g.Trade != w.Trade || !g.Qty.Equal(w.Qty) || !g.Mandays.Equal(w.Mandays) || g.Cost != w.Cost {
			t.Errorf("line %d = %+v, want %+v", i, g, w)
		}
	}
	gotIssues := map[string]bool{}
	for _, is := range issues {
		gotIssues[is.Item] = true
	}
	for _, id := range []string{"pt", "bad", "over", "gone"} {
		if !gotIssues[id] {
			t.Errorf("no issue reported for %s (issues: %+v)", id, issues)
		}
	}
	if gotIssues["ew"] || gotIssues["ms"] || gotIssues["pl"] {
		t.Errorf("unexpected issues: %+v", issues)
	}
}

func TestEarnedMandays(t *testing.T) {
	tests := []struct{ planned, qty, done, want string }{
		{"91", "130", "100", "70"},
		{"143", "130", "100", "110"},
		{"91", "130", "200", "91"}, // capped at the plan
		{"91", "130", "0", "0"},
		{"91", "0", "5", "0"},
		{"10", "3", "1", "3.333"},
	}
	for _, tt := range tests {
		if got := EarnedMandays(d(tt.planned), d(tt.qty), d(tt.done)); !got.Equal(d(tt.want)) {
			t.Errorf("EarnedMandays(%s, %s, %s) = %s, want %s", tt.planned, tt.qty, tt.done, got, tt.want)
		}
	}
}

func TestLabourCost(t *testing.T) {
	rates := []WageRate{{From: day("2026-04-01"), Daily: 100000}, {From: day("2026-10-01"), Daily: 105000}}
	days := []Headcount{
		{Day: day("2026-09-29"), Count: 40},
		{Day: day("2026-10-01"), Count: 43},
		{Day: day("2026-03-01"), Count: 2}, // before any rate
	}
	cost, unpriced := LabourCost(days, rates)
	if cost != 8515000 || unpriced != 2 {
		t.Errorf("LabourCost = %d, %d unpriced; want 8515000, 2", cost, unpriced)
	}
}

func TestPercentOver(t *testing.T) {
	tests := []struct{ actual, plan, want string }{
		{"213", "180", "+18.3%"},
		{"90", "100", "-10.0%"},
		{"100", "100", "0.0%"},
		{"5", "0", "—"},
	}
	for _, tt := range tests {
		if got := PercentOver(d(tt.actual), d(tt.plan)); got != tt.want {
			t.Errorf("PercentOver(%s, %s) = %q, want %q", tt.actual, tt.plan, got, tt.want)
		}
	}
}

func TestDefaultLabourLibrary(t *testing.T) {
	trades, norms := DefaultLabourLibrary()
	names := map[string]bool{}
	for _, tr := range trades {
		if tr.Name == "" || tr.NameHi == "" || (tr.Skill != "skilled" && tr.Skill != "semi" && tr.Skill != "unskilled") {
			t.Errorf("bad default trade %+v", tr)
		}
		names[tr.Name] = true
	}
	seen := map[[2]string]bool{}
	for _, n := range norms {
		if !names[n.Trade] {
			t.Errorf("norm %s uses unknown trade %q", n.Activity, n.Trade)
		}
		if n.Source == "" || n.PerUnit.Sign() <= 0 {
			t.Errorf("norm %s/%s needs a source and a positive constant", n.Activity, n.Trade)
		}
		k := [2]string{n.Activity, n.Trade}
		if seen[k] {
			t.Errorf("duplicate norm %v", k)
		}
		seen[k] = true
	}
	if !seen[[2]string{"BRICK", "Mason"}] {
		t.Error("brickwork needs a mason norm")
	}
}
