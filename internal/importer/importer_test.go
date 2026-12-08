package importer

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/xuri/excelize/v2"

	"github.com/piyush1803/construction-budget-management-system/internal/domain"
)

var update = flag.Bool("update", false, "rewrite testdata/sample-boq-300.xlsx")

// SamplePath is the committed 300-item sample BOQ: 5 of its item rows are
// bad on purpose. Its cost heads are EW, PCC, RCC, MAS, PLS and FLR.
const samplePath = "testdata/sample-boq-300.xlsx"

func TestGuess(t *testing.T) {
	tests := map[string]Field{
		"S.No": FCode, "Item No.": FCode, "Description of Item": FDescription, "Particulars": FDescription,
		"Unit": FUnit, "UOM": FUnit, "Qty": FQty, "Quantity": FQty, "Rate (Rs)": FRate, "Rate": FRate,
		"Amount (Rs)": FAmount, "Amount": FAmount, "Cost Head": FCostHead, "DSR No": FDSR, "DSR Ref.": FDSR,
	}
	for in, want := range tests {
		if got, ok := guess(in); !ok || got != want {
			t.Errorf("guess(%q) = %q %v, want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "Remarks", "Aravali Heights"} {
		if f, ok := guess(in); ok {
			t.Errorf("guess(%q) = %q, want no match", in, f)
		}
	}
}

func TestSuggestFindsHeaderBelowTitles(t *testing.T) {
	rows := [][]string{
		{"Aravali Heights - Tower A"},
		{"Bill of Quantities"},
		{},
		{"S.No", "Description of Item", "Unit", "Qty", "Rate (Rs)", "Amount (Rs)", "Remarks"},
		{"1", "Excavation", "cum", "10", "250", "2500"},
	}
	row, cols := Suggest(rows)
	if row != 4 {
		t.Fatalf("header row = %d, want 4", row)
	}
	want := map[Field]int{FCode: 0, FDescription: 1, FUnit: 2, FQty: 3, FRate: 4, FAmount: 5}
	if fmt.Sprint(cols) != fmt.Sprint(want) {
		t.Fatalf("cols = %v, want %v", cols, want)
	}
	if row, _ := Suggest([][]string{{"just text"}, {"1", "2"}}); row != 0 {
		t.Fatalf("no header should give 0, got %d", row)
	}
}

func resolver(heads ...string) Resolver {
	return func(s string) (string, bool) {
		for _, h := range heads {
			if strings.EqualFold(h, s) {
				return "id-" + strings.ToUpper(h), true
			}
		}
		return "", false
	}
}

func TestParseRows(t *testing.T) {
	m := Mapping{HeaderRow: 1, Cols: map[Field]int{FCode: 0, FDescription: 1, FUnit: 2, FQty: 3, FRate: 4, FAmount: 5, FCostHead: 6}}
	rows := [][]string{
		{"No", "Desc", "Unit", "Qty", "Rate", "Amount", "Head"},
		{"", "EARTHWORK"}, // heading: skipped
		{"1.1", "Excavation", "cum", "12.5", "6500.5", "81256.25", "ew"},     // good
		{"1.2", "Backfill", "cum", "0.30000000000000004", "100", "30", "EW"}, // float noise: good
		{"1.3", "Bad qty", "cum", "abc", "100", "", "EW"},
		{"1.4", "Amount off", "cum", "2", "100", "201", "EW"},
		{"1.1", "Repeat", "cum", "1", "1", "1", "EW"},
		{"1.5", "Unknown head", "cum", "1", "1", "1", "ZZ"},
		{"OLD", "Already there", "cum", "1", "1", "1", "EW"},
		{"", "", "", "", "", "81286.25"}, // total line: skipped
		{"1.6", "", "", "5", "", "", "EW"},
		{"1.7", "No amount cell", "nos", "3", "10", "", "EW"}, // good, adds nothing to FileTotal
	}
	res := Parse(rows, m, resolver("EW"), map[string]bool{"OLD": true})
	if len(res.Rows) != 3 || res.Skipped != 2 {
		t.Fatalf("rows=%d skipped=%d, want 3 and 2; errors=%v", len(res.Rows), res.Skipped, res.Errors)
	}
	if res.Rows[0].Amount != 81_256_25 || res.Rows[0].HeadID != "id-EW" || res.Rows[0].Line != 3 {
		t.Fatalf("first row = %+v", res.Rows[0])
	}
	if res.Total != 81_256_25+30_00+30_00 || res.FileTotal != 81_256_25+30_00 {
		t.Fatalf("totals = %d / %d", res.Total, res.FileTotal)
	}
	want := map[int]string{
		5:  "quantity \"abc\"",
		6:  "does not match quantity × rate",
		7:  "repeated (first on row 3)",
		8:  "cost head \"ZZ\" is not in this project",
		9:  "already in this project's BOQ",
		11: "rate is empty",
	}
	if len(res.Errors) != len(want) {
		t.Fatalf("errors = %+v", res.Errors)
	}
	for _, e := range res.Errors {
		if !strings.Contains(strings.Join(e.Problems, "; "), want[e.Line]) {
			t.Errorf("row %d problems %v, want %q", e.Line, e.Problems, want[e.Line])
		}
	}
	// Row 11 has several problems and all are reported.
	for _, e := range res.Errors {
		if e.Line == 11 && len(e.Problems) != 3 {
			t.Errorf("row 11 should list description, unit and rate problems: %v", e.Problems)
		}
	}
}

func TestParseNeedsAHead(t *testing.T) {
	m := Mapping{HeaderRow: 0, Cols: map[Field]int{FCode: 0, FDescription: 1, FUnit: 2, FQty: 3, FRate: 4}}
	rows := [][]string{{"1", "Item", "nos", "1", "1"}}
	if res := Parse(rows, m, resolver(), nil); len(res.Errors) != 1 {
		t.Fatal("a row without a head and no default must fail")
	}
	m.DefaultHead = "id-DEF"
	if res := Parse(rows, m, resolver(), nil); len(res.Rows) != 1 || res.Rows[0].HeadID != "id-DEF" {
		t.Fatal("default head not used")
	}
}

func TestReadRejectsNonExcel(t *testing.T) {
	if _, err := Read(strings.NewReader("not a zip")); err == nil {
		t.Fatal("garbage must not open")
	}
}

// TestSampleWorkbook checks the committed sample end to end through Read,
// Suggest and Parse: 300 item rows, 5 bad, and totals equal to the paisa.
func TestSampleWorkbook(t *testing.T) {
	if *update {
		var buf bytes.Buffer
		if err := writeSample(&buf); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(samplePath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(samplePath, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f, err := os.Open(samplePath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sheets, err := Read(f)
	if err != nil {
		t.Fatal(err)
	}
	header, cols := Suggest(sheets[0].Rows)
	if header != 4 || len(cols) != 8 {
		t.Fatalf("header=%d cols=%v", header, cols)
	}
	res := Parse(sheets[0].Rows, Mapping{HeaderRow: header, Cols: cols}, resolver("EW", "PCC", "RCC", "MAS", "PLS", "FLR"), nil)
	if len(res.Rows) != 295 || len(res.Errors) != 5 {
		t.Fatalf("good=%d bad=%d, want 295 and 5: %+v", len(res.Rows), len(res.Errors), res.Errors)
	}
	if res.Total != res.FileTotal || res.Total != sampleGoodTotal() {
		t.Fatalf("total %s, file %s, expected %s", domain.FormatINR(res.Total), domain.FormatINR(res.FileTotal), domain.FormatINR(sampleGoodTotal()))
	}
}

// sampleItems generates the sample's 300 items deterministically.
type sampleItem struct {
	code, desc, unit, head string
	qty                    string // up to 3 decimals
	rate                   domain.Paise
	bad                    string // why this row is bad, "" if good
}

func sampleItems() []sampleItem {
	sections := []struct{ head, name, unit string }{
		{"EW", "Earthwork", "cum"}, {"PCC", "Plain cement concrete", "cum"}, {"RCC", "Reinforced cement concrete", "cum"},
		{"MAS", "Brick masonry", "cum"}, {"PLS", "Plastering", "sqm"}, {"FLR", "Flooring", "sqm"},
	}
	seed := uint32(20261208)
	next := func(n uint32) uint32 { seed = seed*1664525 + 1013904223; return seed % n }
	var items []sampleItem
	for s, sec := range sections {
		for i := 1; i <= 50; i++ {
			it := sampleItem{
				code: fmt.Sprintf("%c.%d", 'A'+s, i), desc: fmt.Sprintf("%s item %d, as per drawings and specification", sec.name, i),
				unit: sec.unit, head: sec.head,
				qty:  fmt.Sprintf("%d.%03d", 1+next(900), next(1000)),
				rate: domain.Paise(10_000 + next(1_200_000)),
			}
			items = append(items, it)
		}
	}
	items[17].bad, items[17].qty = "missing quantity", ""
	items[88].bad = "rate as text"
	items[140].bad, items[140].qty = "negative quantity", "-"+items[140].qty
	items[201].bad, items[201].head = "unknown head", "XYZ"
	items[266].bad, items[266].code = "duplicate code", items[265].code
	return items
}

func sampleGoodTotal() domain.Paise {
	var t domain.Paise
	for _, it := range sampleItems() {
		if it.bad == "" {
			t += domain.AmountFromQtyRate(mustQty(it.qty), it.rate)
		}
	}
	return t
}

func writeSample(w *bytes.Buffer) error {
	f := excelize.NewFile()
	defer f.Close()
	sh := "BOQ"
	if err := f.SetSheetName("Sheet1", sh); err != nil {
		return err
	}
	rows := [][]any{
		{"Aravali Heights - Tower A"},
		{"Bill of Quantities (sample with 5 bad rows)"},
		{},
		{"S.No", "Description of Item", "Unit", "Qty", "Rate (Rs)", "Amount (Rs)", "Cost Head", "DSR No"},
	}
	var grand float64
	head := ""
	for i, it := range sampleItems() {
		if it.head != head && it.bad != "unknown head" {
			head = it.head
			rows = append(rows, []any{"", strings.ToUpper(it.desc[:strings.Index(it.desc, " item")])})
		}
		var qty any = it.qty
		if q, err := domainQty(it.qty); err == nil {
			qty = q
		}
		var rate any = float64(it.rate) / 100
		if it.bad == "rate as text" {
			rate = "as per actual"
		}
		var amount float64
		if it.qty != "" {
			amount = float64(domain.AmountFromQtyRate(mustQty(strings.TrimPrefix(it.qty, "-")), it.rate)) / 100
		}
		grand += amount
		rows = append(rows, []any{it.code, it.desc, it.unit, qty, rate, amount, it.head, fmt.Sprintf("%d.%d", 2+i%20, i%7+1)})
	}
	rows = append(rows, []any{"", "GRAND TOTAL", "", "", "", grand})
	for i, r := range rows {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		if err := f.SetSheetRow(sh, cell, &r); err != nil {
			return err
		}
	}
	return f.Write(w)
}

func domainQty(s string) (float64, error) {
	var v float64
	_, err := fmt.Sscan(s, &v)
	return v, err
}

func mustQty(s string) decimal.Decimal {
	d, err := domain.ParseSheetNumber(s, 3)
	if err != nil {
		panic(err)
	}
	return d
}
