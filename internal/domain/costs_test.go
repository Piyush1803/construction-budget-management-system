package domain

import (
	"testing"

	"github.com/shopspring/decimal"
)

func d(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func TestComputeBill(t *testing.T) {
	tests := []struct {
		name                string
		taxable             Paise
		gst, tds, retention string
		other               Paise
		want                BillAmounts
		wantErr             bool
	}{
		{
			name: "RA bill with GST, TDS 2% and 5% retention", taxable: 100000000, gst: "18", tds: "2", retention: "5",
			want: BillAmounts{Taxable: 100000000, GST: 18000000, TDS: 2000000, Retention: 5000000, Net: 111000000},
		},
		{
			name: "expense without tax", taxable: 123456, gst: "0", tds: "0", retention: "0",
			want: BillAmounts{Taxable: 123456, Net: 123456},
		},
		{
			name: "rounds each tax to the paisa, half away from zero", taxable: 333, gst: "18", tds: "1", retention: "0",
			// 333 x 18% = 59.94 -> 60; 333 x 1% = 3.33 -> 3
			want: BillAmounts{Taxable: 333, GST: 60, TDS: 3, Net: 390},
		},
		{
			name: "other deductions reduce net payable", taxable: 1000000, gst: "18", tds: "0", retention: "0", other: 50000,
			want: BillAmounts{Taxable: 1000000, GST: 180000, Other: 50000, Net: 1130000},
		},
		{
			name: "credit note: negative taxable and GST", taxable: -500000, gst: "18", tds: "0", retention: "0",
			want: BillAmounts{Taxable: -500000, GST: -90000, Net: -590000},
		},
		{name: "credit note cannot carry TDS", taxable: -500000, gst: "18", tds: "2", retention: "0", wantErr: true},
		{name: "credit note cannot carry retention", taxable: -500000, gst: "0", tds: "0", retention: "5", wantErr: true},
		{name: "zero bill", taxable: 0, gst: "0", tds: "0", retention: "0", wantErr: true},
		{name: "negative other deductions", taxable: 1000, gst: "0", tds: "0", retention: "0", other: -1, wantErr: true},
		{name: "deductions larger than the bill", taxable: 1000, gst: "0", tds: "0", retention: "0", other: 1001, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ComputeBill(tt.taxable, d(tt.gst), d(tt.tds), d(tt.retention), tt.other)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestBillCost(t *testing.T) {
	b := BillAmounts{Taxable: 100000, GST: 18000}
	if got := b.Cost(true); got != 118000 {
		t.Errorf("GST-inclusive cost = %d, want 118000", got)
	}
	if got := b.Cost(false); got != 100000 {
		t.Errorf("GST-exclusive cost = %d, want 100000", got)
	}
}

func TestOutstanding(t *testing.T) {
	tests := []struct {
		amount, billed Paise
		status         string
		want           Paise
	}{
		{1000, 300, CommitOpen, 700},
		{1000, 1200, CommitOpen, 0}, // billed beyond the order: nothing left, never negative
		{1000, 300, CommitClosed, 0},
		{1000, 300, CommitCancelled, 0},
	}
	for _, tt := range tests {
		if got := Outstanding(tt.amount, tt.billed, tt.status); got != tt.want {
			t.Errorf("Outstanding(%d, %d, %s) = %d, want %d", tt.amount, tt.billed, tt.status, got, tt.want)
		}
	}
}

func TestQuantityETC(t *testing.T) {
	tests := []struct {
		name   string
		it     ItemProgress
		want   Paise
		wantOK bool
	}{
		{
			// Steel: 66 of 120 MT done for ₹51,48,000 -> ₹78,000/MT; 54 MT left.
			name: "rate drift", it: ItemProgress{Qty: d("120"), Done: d("66"), Actual: 514800000, Outstanding: 421200000},
			want: 421200000, wantOK: true,
		},
		{
			name: "outstanding commitment larger than the quantity forecast",
			it:   ItemProgress{Qty: d("100"), Done: d("50"), Actual: 500000, Outstanding: 900000},
			want: 900000, wantOK: true,
		},
		{name: "below 10% done", it: ItemProgress{Qty: d("1000"), Done: d("99.999"), Actual: 100000}},
		{name: "exactly 10% done", it: ItemProgress{Qty: d("1000"), Done: d("100"), Actual: 100000}, want: 900000, wantOK: true},
		{name: "no cost booked yet", it: ItemProgress{Qty: d("10"), Done: d("5")}},
		{name: "no BOQ quantity", it: ItemProgress{Qty: d("0"), Done: d("5"), Actual: 100}},
		{name: "done beyond the BOQ quantity", it: ItemProgress{Qty: d("10"), Done: d("12"), Actual: 1200, Outstanding: 50}, want: 50, wantOK: true},
		{
			name: "rounds to the paisa", it: ItemProgress{Qty: d("3"), Done: d("1"), Actual: 100}, // 2 x 100 = 200
			want: 200, wantOK: true,
		},
		{
			name: "fractional unit cost", it: ItemProgress{Qty: d("10"), Done: d("3"), Actual: 1000}, // 7 x 333.33.. = 2333.33 -> 2333
			want: 2333, wantOK: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := QuantityETC(tt.it)
			if ok != tt.wantOK || got != tt.want {
				t.Errorf("QuantityETC = %d, %v; want %d, %v", got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

func TestForecastHead(t *testing.T) {
	manual := Paise(3300000)
	tests := []struct {
		name string
		h    HeadCost
		want Forecast
	}{
		{
			name: "default: remaining budget",
			h:    HeadCost{RB: 1000000, Committed: 600000, Actual: 300000, Outstanding: 100000},
			want: Forecast{RB: 1000000, Committed: 600000, Actual: 300000, Outstanding: 100000,
				ETC: 700000, EAC: 1000000, VAC: 0, Method: MethodBudget},
		},
		{
			name: "default: outstanding commitments exceed the remaining budget",
			h:    HeadCost{RB: 1000000, Committed: 1500000, Actual: 300000, Outstanding: 1200000},
			want: Forecast{RB: 1000000, Committed: 1500000, Actual: 300000, Outstanding: 1200000,
				ETC: 1200000, EAC: 1500000, VAC: -500000, Method: MethodBudget},
		},
		{
			name: "default: already overspent, nothing committed",
			h:    HeadCost{RB: 1000000, Actual: 1100000},
			want: Forecast{RB: 1000000, Actual: 1100000, ETC: 0, EAC: 1100000, VAC: -100000, Method: MethodBudget},
		},
		{
			name: "manual override",
			h:    HeadCost{RB: 3920000, Actual: 300000, ManualETC: &manual},
			want: Forecast{RB: 3920000, Actual: 300000, ETC: 3300000, EAC: 3600000, VAC: 320000, Method: MethodManual},
		},
		{
			// Masonry: one item at 300/650 cum for ₹18 lakh (₹6,000/cum),
			// plus ₹4 lakh of transferred budget with nothing spent.
			name: "quantity forecast plus the rest of the head",
			h: HeadCost{RB: 4950000_00, Committed: 2000000_00, Actual: 1800000_00, Outstanding: 1200000_00,
				Items: []ItemProgress{{Budget: 4550000_00, Qty: d("650"), Done: d("300"), Actual: 1800000_00, Outstanding: 1200000_00}}},
			want: Forecast{RB: 4950000_00, Committed: 2000000_00, Actual: 1800000_00, Outstanding: 1200000_00,
				ETC: 2500000_00, EAC: 4300000_00, VAC: 650000_00, Method: MethodQuantity,
				ItemBudget: 4550000_00, Earned: 2100000_00},
		},
		{
			name: "rest of the head overspent does not lower the item forecast",
			h: HeadCost{RB: 1000, Actual: 900,
				Items: []ItemProgress{{Budget: 1000, Qty: d("10"), Done: d("5"), Actual: 500}}},
			// item: 5 left x 100 = 500; rest: RB 0 - A 400 -> 0
			want: Forecast{RB: 1000, Actual: 900, ETC: 500, EAC: 1400, VAC: -400, Method: MethodQuantity,
				ItemBudget: 1000, Earned: 500},
		},
		{
			name: "items below the threshold count as the rest of the head",
			h: HeadCost{RB: 3920000_00, Actual: 300000_00,
				Items: []ItemProgress{{Budget: 3920000_00, Qty: d("14000"), Done: d("1000"), Actual: 300000_00}}},
			want: Forecast{RB: 3920000_00, Actual: 300000_00, ETC: 3620000_00, EAC: 3920000_00, VAC: 0, Method: MethodBudget,
				ItemBudget: 3920000_00, Earned: 280000_00},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ForecastHead(tt.h)
			if got != tt.want {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestRollUpForecast(t *testing.T) {
	by := map[string]Forecast{
		"ss":  {},
		"ssc": {RB: 100, Actual: 50, ETC: 60, EAC: 110, VAC: -10, Method: MethodQuantity, ItemBudget: 100, Earned: 40},
		"sst": {RB: 200, Actual: 20, ETC: 180, EAC: 200, Method: MethodManual, ItemBudget: 200, Earned: 30},
		"ew":  {RB: 10, ETC: 10, EAC: 10, Method: MethodBudget},
	}
	parent := map[string]string{"ss": "", "ssc": "ss", "sst": "ss", "ew": ""}
	got := RollUpForecast(by, parent)
	want := Forecast{RB: 300, Actual: 70, ETC: 240, EAC: 310, VAC: -10, ItemBudget: 300, Earned: 70}
	if got["ss"] != want {
		t.Errorf("ss = %+v, want %+v", got["ss"], want)
	}
	if got["ssc"] != by["ssc"] || got["ew"] != by["ew"] {
		t.Error("children must keep their own figures")
	}
	total := TotalForecast(by)
	if total.EAC != 320 || total.Method != "" {
		t.Errorf("total = %+v", total)
	}
}

func TestGaugePercent(t *testing.T) {
	tests := []struct {
		num, den Paise
		want     float64
	}{
		{1, 3, 33.3},
		{2, 3, 66.7},
		{537, 1000, 53.7},
		{0, 100, 0},
		{1, 0, 0},   // no budget: an empty gauge
		{5, 4, 100}, // over 100% fills the gauge, no more
		{-1, 8, 0},  // a credit never draws backwards
	}
	for _, tt := range tests {
		if got := GaugePercent(tt.num, tt.den); got != tt.want {
			t.Errorf("GaugePercent(%d, %d) = %v, want %v", tt.num, tt.den, got, tt.want)
		}
	}
}

func TestPercent(t *testing.T) {
	tests := []struct {
		num, den Paise
		want     string
	}{
		{1, 3, "33.3%"},
		{2, 3, "66.7%"},
		{5, 4, "125.0%"},
		{0, 100, "0.0%"},
		{1, 0, "—"},
		{-1, 8, "-12.5%"},
	}
	for _, tt := range tests {
		if got := Percent(tt.num, tt.den); got != tt.want {
			t.Errorf("Percent(%d, %d) = %q, want %q", tt.num, tt.den, got, tt.want)
		}
	}
}
