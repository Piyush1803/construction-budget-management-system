package domain

import "testing"

func TestRevisedBudget(t *testing.T) {
	ob := map[string]Paise{"civ": 1000_00, "fin": 500_00, "cont": 200_00}
	changes := []BudgetChange{
		{Type: Variation, To: "civ", Amount: 150_00, Status: Approved},
		{Type: Variation, To: "fin", Amount: -50_00, Status: Approved}, // omission
		{Type: Transfer, From: "cont", To: "civ", Amount: 80_00, Status: Approved},
		{Type: Transfer, From: "cont", To: "fin", Amount: 30_00, Status: Pending},
		{Type: Variation, To: "civ", Amount: 999_00, Status: Rejected},
		{Type: Variation, To: "new", Amount: 70_00, Status: Approved}, // head with no OB
	}
	got := RevisedBudget(ob, changes)
	want := map[string]HeadBudget{
		"civ":  {OB: 1000_00, Variations: 150_00, TransfersIn: 80_00, RB: 1230_00},
		"fin":  {OB: 500_00, Variations: -50_00, RB: 450_00, Pending: 30_00},
		"cont": {OB: 200_00, TransfersOut: 80_00, RB: 120_00, Pending: -30_00},
		"new":  {Variations: 70_00, RB: 70_00},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d heads, want %d: %v", len(got), len(want), got)
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s = %+v, want %+v", k, got[k], w)
		}
	}
}

func TestRollUp(t *testing.T) {
	by := map[string]HeadBudget{
		"civ": {OB: 10, RB: 10},
		"rcc": {OB: 100, Variations: 5, RB: 105},
		"pcc": {OB: 50, RB: 50},
	}
	got := RollUp(by, map[string]string{"rcc": "civ", "pcc": "civ", "civ": ""})
	if got["civ"] != (HeadBudget{OB: 160, Variations: 5, RB: 165}) {
		t.Fatalf("civ rolled up = %+v", got["civ"])
	}
	if got["rcc"] != by["rcc"] {
		t.Fatal("children keep their own figures")
	}
	if Total(by) != (HeadBudget{OB: 160, Variations: 5, RB: 165}) {
		t.Fatalf("Total = %+v", Total(by))
	}
}

func TestCheckChange(t *testing.T) {
	rb := map[string]HeadBudget{"civ": {RB: 1000}, "cont": {RB: 200}}
	tests := []struct {
		name string
		c    BudgetChange
		ok   bool
	}{
		{"variation up", BudgetChange{Type: Variation, To: "civ", Amount: 500}, true},
		{"omission within budget", BudgetChange{Type: Variation, To: "civ", Amount: -1000}, true},
		{"omission below zero", BudgetChange{Type: Variation, To: "civ", Amount: -1001}, false},
		{"zero variation", BudgetChange{Type: Variation, To: "civ"}, false},
		{"transfer within headroom", BudgetChange{Type: Transfer, From: "cont", To: "civ", Amount: 200}, true},
		{"transfer above headroom", BudgetChange{Type: Transfer, From: "cont", To: "civ", Amount: 201}, false},
		{"transfer to itself", BudgetChange{Type: Transfer, From: "civ", To: "civ", Amount: 1}, false},
		{"negative transfer", BudgetChange{Type: Transfer, From: "cont", To: "civ", Amount: -1}, false},
		{"unknown type", BudgetChange{Type: "gift", To: "civ", Amount: 1}, false},
	}
	for _, tt := range tests {
		if err := CheckChange(tt.c, rb); (err == nil) != tt.ok {
			t.Errorf("%s: err = %v, want ok=%v", tt.name, err, tt.ok)
		}
	}
}
