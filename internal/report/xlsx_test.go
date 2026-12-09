package report

import (
	"bytes"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

func TestWriteXLSX(t *testing.T) {
	var buf bytes.Buffer
	err := WriteXLSX(&buf, []Sheet{
		{Name: "Cost report", Title: "AH · Cost report", Columns: []Column{{Name: "Head"}, {Name: "RB", Kind: Money}, {Name: "On", Kind: Date}},
			Rows: [][]any{{"SS Superstructure", 20000000.0, time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)}, {"CT", -1500.5, time.Time{}}}},
		{Name: "Alerts", Title: "Alerts", Columns: []Column{{Name: "Title"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.GetSheetList(); len(got) != 2 || got[0] != "Cost report" || got[1] != "Alerts" {
		t.Fatalf("sheets = %v", got)
	}
	for cell, want := range map[string]string{"A1": "AH · Cost report", "B3": "RB", "A4": "SS Superstructure", "B4": "20,000,000.00", "B5": "-1,500.50", "C5": ""} {
		if got, _ := f.GetCellValue("Cost report", cell); got != want {
			t.Errorf("%s = %q, want %q", cell, got, want)
		}
	}
	if raw, _ := f.GetCellValue("Cost report", "B4", excelize.Options{RawCellValue: true}); raw != "20000000" {
		t.Errorf("money must be stored as a number, got %q", raw)
	}
}
