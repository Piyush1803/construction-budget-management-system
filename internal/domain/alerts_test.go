package domain

import "testing"

// alertHead builds a leaf head with the default thresholds (80 / 95 / 2%).
func alertHead(rb, actual, out, eac, itemBudget, earned Paise) AlertHead {
	return AlertHead{
		ID: "h1", Name: "SST Structural steel", WarnPct: d("80"), HighPct: d("95"), TolerancePct: d("2"),
		Forecast: Forecast{RB: rb, Actual: actual, Outstanding: out, EAC: eac, ETC: eac - actual, ItemBudget: itemBudget, Earned: earned, Method: MethodQuantity},
	}
}

func only(t *testing.T, fs []Finding, rule string) []Finding {
	t.Helper()
	var out []Finding
	for _, f := range fs {
		if f.Rule == rule {
			out = append(out, f)
		}
	}
	return out
}

func TestConsumptionRule(t *testing.T) {
	for _, tc := range []struct {
		name         string
		actual, out  Paise
		level        string
		found        bool
		wantValueStr string
	}{
		{"well under", 50_00, 0, "", false, ""},
		{"inside the hysteresis band", 78_50, 0, "", true, "78.50"},
		{"warn at 80% counting open orders", 60_00, 20_00, LevelWarn, true, "80.00"},
		{"high at 95%", 95_00, 0, LevelHigh, true, "95.00"},
		{"critical at 100%", 90_00, 10_00, LevelCritical, true, "100.00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := alertHead(100_00, tc.actual, tc.out, 100_00, 0, 0)
			fs := only(t, Evaluate(AlertSnapshot{Heads: []AlertHead{h}}), RuleConsumption)
			if !tc.found {
				if len(fs) != 0 {
					t.Fatalf("got %+v, want nothing", fs)
				}
				return
			}
			if len(fs) != 1 {
				t.Fatalf("got %d findings, want 1", len(fs))
			}
			f := fs[0]
			if f.Level != tc.level || f.Value.StringFixed(2) != tc.wantValueStr {
				t.Errorf("level %q value %s, want %q %s", f.Level, f.Value.StringFixed(2), tc.level, tc.wantValueStr)
			}
			if f.Key() != "consumption|cost_head|h1" || f.Link != "cost-report/h1" {
				t.Errorf("key %q link %q", f.Key(), f.Link)
			}
		})
	}
}

func TestForecastOverrunRule(t *testing.T) {
	rb := Paise(86_40_000_00)
	for _, tc := range []struct {
		name  string
		eac   Paise
		level string
		found bool
	}{
		{"on budget", rb, "", false},
		{"under budget", rb - 1, "", false},
		{"inside tolerance, holds an open alert", 87_00_000_00, "", true}, // +0.69%
		{"exactly at tolerance does not fire", 88_12_800_00, "", true},    // +2.00%
		{"over tolerance", 93_60_000_00, LevelHigh, true},                 // +8.33%
		{"10% over is critical", 95_04_000_00, LevelCritical, true},       // +10.00%
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := alertHead(rb, 40_00_000_00, 0, tc.eac, 0, 0)
			fs := only(t, Evaluate(AlertSnapshot{Heads: []AlertHead{h}}), RuleForecastOverrun)
			if !tc.found {
				if len(fs) != 0 {
					t.Fatalf("got %+v, want nothing", fs)
				}
				return
			}
			if len(fs) != 1 || fs[0].Level != tc.level {
				t.Fatalf("got %+v, want one finding at level %q", fs, tc.level)
			}
		})
	}
	f := only(t, Evaluate(AlertSnapshot{Heads: []AlertHead{alertHead(rb, 46_80_000_00, 0, 93_60_000_00, 0, 0)}}), RuleForecastOverrun)[0]
	if f.Value.StringFixed(2) != "8.33" {
		t.Errorf("overrun = %s, want 8.33", f.Value.StringFixed(2))
	}
	want := "SST Structural steel: forecast ₹93,60,000.00 is 8.33% over budget"
	if f.Title != want {
		t.Errorf("title = %q, want %q", f.Title, want)
	}
}

func TestProjectForecastOverrun(t *testing.T) {
	s := AlertSnapshot{ProjectID: "p1", Total: Forecast{RB: 100_00, EAC: 103_00}}
	fs := only(t, Evaluate(s), RuleForecastOverrun)
	if len(fs) != 1 || fs[0].ScopeType != ScopeProject || fs[0].ScopeID != "p1" || fs[0].Level != LevelHigh {
		t.Fatalf("got %+v, want one project-level high finding", fs)
	}
}

func TestBurnVsProgressRule(t *testing.T) {
	for _, tc := range []struct {
		name           string
		actual, earned Paise
		level          string
		found          bool
	}{
		{"spend in step with work", 50_00, 45_00, "", false},
		{"15 points is not over", 65_00, 50_00, "", true},
		{"16 points behind", 66_00, 50_00, LevelWarn, true},
		{"31 points behind", 61_00, 30_00, LevelHigh, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Budget 100 on the head, all of it on measurable items.
			h := alertHead(100_00, tc.actual, 0, 100_00, 100_00, tc.earned)
			fs := only(t, Evaluate(AlertSnapshot{Heads: []AlertHead{h}}), RuleBurnVsProgress)
			if !tc.found {
				if len(fs) != 0 {
					t.Fatalf("got %+v, want nothing", fs)
				}
				return
			}
			if len(fs) != 1 || fs[0].Level != tc.level {
				t.Fatalf("got %+v, want level %q", fs, tc.level)
			}
		})
	}
	// Open orders do not count as burn: only money actually spent does.
	h := alertHead(100_00, 10_00, 80_00, 100_00, 100_00, 0)
	if fs := only(t, Evaluate(AlertSnapshot{Heads: []AlertHead{h}}), RuleBurnVsProgress); len(fs) != 0 {
		t.Errorf("open orders fired burn vs progress: %+v", fs)
	}
	// A head with no measurable items has no progress to compare with.
	h = alertHead(100_00, 90_00, 0, 100_00, 0, 0)
	if fs := only(t, Evaluate(AlertSnapshot{Heads: []AlertHead{h}}), RuleBurnVsProgress); len(fs) != 0 {
		t.Errorf("head without items fired: %+v", fs)
	}
}

func TestRateDriftRule(t *testing.T) {
	item := func(done string, actual Paise) AlertItem {
		return AlertItem{ID: "i1", HeadID: "h1", Name: "SS-02 Steel", Unit: "MT",
			Progress: ItemProgress{Budget: 86_40_000_00, Qty: d("120"), Done: d(done), Actual: actual}}
	}
	for _, tc := range []struct {
		name  string
		it    AlertItem
		level string
		found bool
	}{
		{"under 10% done is too early", item("11", 11*90_000_00), "", false},
		{"8.3% dearer, held only", item("60", 60*78_000_00), "", true},
		{"12.5% dearer", item("60", 60*81_000_00), LevelWarn, true},
		{"25% dearer is not over 25", item("60", 60*90_000_00), LevelWarn, true},
		{"30% dearer", item("60", 60*93_600_00), LevelHigh, true},
		{"cheaper", item("60", 60*60_000_00), "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fs := only(t, Evaluate(AlertSnapshot{Items: []AlertItem{tc.it}}), RuleRateDrift)
			if !tc.found {
				if len(fs) != 0 {
					t.Fatalf("got %+v, want nothing", fs)
				}
				return
			}
			if len(fs) != 1 || fs[0].Level != tc.level {
				t.Fatalf("got %+v, want level %q", fs, tc.level)
			}
			if fs[0].Link != "cost-report/h1" {
				t.Errorf("link = %q", fs[0].Link)
			}
		})
	}
	f := only(t, Evaluate(AlertSnapshot{Items: []AlertItem{item("60", 60*81_000_00)}}), RuleRateDrift)[0]
	if want := "SS-02 Steel: cost ₹81,000.00 per MT is 12.5% above the budget rate ₹72,000.00"; f.Title != want {
		t.Errorf("title = %q, want %q", f.Title, want)
	}
}

func TestLabourOverrunRule(t *testing.T) {
	// Floor 3 masonry from the Week 5 check: mason 83 actual against 70 earned.
	l := AlertLabour{ID: "l1", Name: "Floor 3 · MS-01 · Mason", Earned: d("70"), Actual: d("83")}
	fs := only(t, Evaluate(AlertSnapshot{Labour: []AlertLabour{l}}), RuleLabourOverrun)
	if len(fs) != 1 || fs[0].Level != LevelWarn || fs[0].Value.StringFixed(1) != "18.6" || fs[0].Link != "labour" {
		t.Fatalf("got %+v, want one warn at 18.6%%", fs)
	}
	if want := "Floor 3 · MS-01 · Mason: 83 man-days against 70 planned for the work done (+18.6%)"; fs[0].Title != want {
		t.Errorf("title = %q, want %q", fs[0].Title, want)
	}
	l.Actual = d("77") // exactly +10%
	if fs := only(t, Evaluate(AlertSnapshot{Labour: []AlertLabour{l}}), RuleLabourOverrun); len(fs) != 1 || fs[0].Level != "" {
		t.Errorf("+10%% should only hold: %+v", fs)
	}
	l.Earned = d("0")
	if fs := only(t, Evaluate(AlertSnapshot{Labour: []AlertLabour{l}}), RuleLabourOverrun); len(fs) != 0 {
		t.Errorf("no earned man-days should not fire: %+v", fs)
	}
}

func TestNextLevel(t *testing.T) {
	for _, tc := range []struct{ open, found, want string }{
		{LevelWarn, LevelHigh, LevelHigh}, // escalates
		{LevelHigh, LevelWarn, LevelHigh}, // never drops
		{LevelHigh, "", LevelHigh},        // held in the band
		{LevelCritical, LevelCritical, LevelCritical},
	} {
		if got := NextLevel(tc.open, tc.found); got != tc.want {
			t.Errorf("NextLevel(%q, %q) = %q, want %q", tc.open, tc.found, got, tc.want)
		}
	}
	if !Escalates(LevelWarn, LevelHigh) || Escalates(LevelHigh, LevelHigh) || Escalates(LevelHigh, LevelWarn) {
		t.Error("Escalates is wrong")
	}
}

func TestEmailNow(t *testing.T) {
	for _, tc := range []struct {
		rule, level string
		want        bool
	}{
		{RuleForecastOverrun, LevelHigh, true},
		{RuleConsumption, LevelCritical, true},
		{RuleConsumption, LevelHigh, false},
		{RuleLabourOverrun, LevelWarn, false},
	} {
		if got := EmailNow(tc.rule, tc.level); got != tc.want {
			t.Errorf("EmailNow(%s, %s) = %v", tc.rule, tc.level, got)
		}
	}
}
