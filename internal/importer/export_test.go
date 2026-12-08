package importer

import (
	"bytes"
	"testing"

	"github.com/shopspring/decimal"

	"github.com/piyush1803/construction-budget-management-system/internal/domain"
)

// An export read back by the importer gives the same items to the paisa.
func TestExportRoundTrip(t *testing.T) {
	items := []ExportItem{
		{Code: "1.1", Description: "Excavation", Unit: "cum", CostHead: "EW", Qty: decimal.RequireFromString("12.345"), Rate: 650_050},
		{Code: "1.2", Description: "सीमेंट कंक्रीट", Unit: "cum", CostHead: "PCC", Qty: decimal.RequireFromString("0.1"), Rate: 1},
		{Code: "1.3", Description: "Lump sum", Unit: "LS", CostHead: "PCC", Qty: decimal.NewFromInt(1), Rate: 99_999_999_99, DSR: "2.4.1"},
	}
	for i := range items {
		items[i].Amount = domain.AmountFromQtyRate(items[i].Qty, items[i].Rate)
	}
	var buf bytes.Buffer
	if err := WriteBOQ(&buf, "Test BOQ", []HeadRef{{"EW", "Earthwork"}, {"PCC", "PCC"}}, items); err != nil {
		t.Fatal(err)
	}
	sheets, err := Read(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if len(sheets) != 2 || sheets[1].Name != "Cost heads" {
		t.Fatalf("sheets = %d", len(sheets))
	}
	header, cols := Suggest(sheets[0].Rows)
	if header != 3 || len(cols) != len(ExportHeader) {
		t.Fatalf("header %d cols %v", header, cols)
	}
	res := Parse(sheets[0].Rows, Mapping{HeaderRow: header, Cols: cols}, resolver("EW", "PCC"), nil)
	if len(res.Errors) != 0 || len(res.Rows) != 3 || res.Skipped != 1 {
		t.Fatalf("rows %d errors %+v skipped %d", len(res.Rows), res.Errors, res.Skipped)
	}
	for i, r := range res.Rows {
		if r.Amount != items[i].Amount || !r.Qty.Equal(items[i].Qty) || r.Rate != items[i].Rate || r.Description != items[i].Description {
			t.Errorf("row %d = %+v, want %+v", i, r, items[i])
		}
	}
	if res.Total != res.FileTotal {
		t.Fatalf("totals differ: %d vs %d", res.Total, res.FileTotal)
	}

	buf.Reset()
	if err := WriteBOQ(&buf, "Template", nil, nil); err != nil {
		t.Fatal(err)
	}
	sheets, err = Read(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if h, _ := Suggest(sheets[0].Rows); h != 3 {
		t.Fatalf("template header row = %d", h)
	}
}
