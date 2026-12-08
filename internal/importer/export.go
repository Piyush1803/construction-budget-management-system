package importer

import (
	"io"

	"github.com/shopspring/decimal"
	"github.com/xuri/excelize/v2"

	"github.com/piyush1803/construction-budget-management-system/internal/domain"
)

// ExportHeader is the column layout of the template and of BOQ exports. It
// is what Suggest recognises, so an export can be edited and imported again.
var ExportHeader = []string{"Item No", "Description", "Unit", "Quantity", "Rate (Rs)", "Amount (Rs)", "Cost Head", "DSR Ref"}

// ExportItem is one BOQ line to write.
type ExportItem struct {
	Code, Description, Unit, CostHead, DSR string
	Qty                                    decimal.Decimal
	Rate, Amount                           domain.Paise
}

// HeadRef lists a cost head on the "Cost heads" sheet.
type HeadRef struct{ Code, Name string }

// WriteBOQ writes a workbook: a "BOQ" sheet (title, blank, header, items,
// total) and a "Cost heads" sheet listing the codes the Cost Head column
// accepts. With no items it is the import template. Amounts are written as
// values, not formulas, so the file imports correctly even before Excel has
// recalculated it.
func WriteBOQ(w io.Writer, title string, heads []HeadRef, items []ExportItem) error {
	f := excelize.NewFile()
	defer f.Close()
	const sh = "BOQ"
	if err := f.SetSheetName("Sheet1", sh); err != nil {
		return err
	}
	bold, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		return err
	}
	header, err := f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true},
		Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"E2E8F0"}},
	})
	if err != nil {
		return err
	}
	money, err := f.NewStyle(&excelize.Style{NumFmt: 4}) // #,##0.00
	if err != nil {
		return err
	}
	qtyFmt := "0.000"
	qty, err := f.NewStyle(&excelize.Style{CustomNumFmt: &qtyFmt})
	if err != nil {
		return err
	}

	set := func(cell string, v any) error { return f.SetCellValue(sh, cell, v) }
	if err := set("A1", title); err != nil {
		return err
	}
	if err := f.SetCellStyle(sh, "A1", "A1", bold); err != nil {
		return err
	}
	const headerRow = 3
	hdr := make([]any, len(ExportHeader))
	for i, h := range ExportHeader {
		hdr[i] = h
	}
	if err := f.SetSheetRow(sh, "A3", &hdr); err != nil {
		return err
	}
	if err := f.SetCellStyle(sh, "A3", "H3", header); err != nil {
		return err
	}
	var total domain.Paise
	for i, it := range items {
		r := headerRow + 1 + i
		q, _ := it.Qty.Float64()
		row := []any{it.Code, it.Description, it.Unit, q, rupees(it.Rate), rupees(it.Amount), it.CostHead, it.DSR}
		cell, _ := excelize.CoordinatesToCellName(1, r)
		if err := f.SetSheetRow(sh, cell, &row); err != nil {
			return err
		}
		total += it.Amount
	}
	last := headerRow + len(items)
	if len(items) > 0 {
		tr := last + 1
		if err := set(cellName(2, tr), "TOTAL"); err != nil {
			return err
		}
		if err := set(cellName(6, tr), rupees(total)); err != nil {
			return err
		}
		if err := f.SetCellStyle(sh, cellName(2, tr), cellName(6, tr), bold); err != nil {
			return err
		}
		if err := f.SetCellStyle(sh, cellName(5, headerRow+1), cellName(6, tr), money); err != nil {
			return err
		}
		if err := f.SetCellStyle(sh, cellName(4, headerRow+1), cellName(4, last), qty); err != nil {
			return err
		}
	}
	for col, width := range map[string]float64{"A": 10, "B": 60, "C": 8, "D": 12, "E": 14, "F": 16, "G": 12, "H": 12} {
		if err := f.SetColWidth(sh, col, col, width); err != nil {
			return err
		}
	}
	if err := f.SetPanes(sh, &excelize.Panes{Freeze: true, YSplit: headerRow, TopLeftCell: "A4", ActivePane: "bottomLeft"}); err != nil {
		return err
	}

	const hs = "Cost heads"
	if _, err := f.NewSheet(hs); err != nil {
		return err
	}
	if err := f.SetSheetRow(hs, "A1", &[]any{"Code", "Name"}); err != nil {
		return err
	}
	if err := f.SetCellStyle(hs, "A1", "B1", header); err != nil {
		return err
	}
	for i, h := range heads {
		if err := f.SetSheetRow(hs, cellName(1, i+2), &[]any{h.Code, h.Name}); err != nil {
			return err
		}
	}
	if err := f.SetColWidth(hs, "B", "B", 40); err != nil {
		return err
	}
	return f.Write(w)
}

func rupees(p domain.Paise) float64 { return float64(p) / 100 }

func cellName(col, row int) string {
	c, _ := excelize.CoordinatesToCellName(col, row)
	return c
}
