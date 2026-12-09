package report

import (
	"io"
	"time"

	"github.com/xuri/excelize/v2"
)

// Column kinds decide a column's number format.
const (
	Text  = iota
	Money // rupees, 2 decimals
	Qty   // 3 decimals
	Pct   // a percentage value such as 18.2
	Date
)

// Column is one column of a sheet.
type Column struct {
	Name  string
	Kind  int
	Width float64 // 0 for the kind's default
}

// Sheet is one table of a workbook. Rows hold string, float64, int64,
// time.Time or nil cells; money is in rupees.
type Sheet struct {
	Name, Title string
	Columns     []Column
	Rows        [][]any
}

// WriteXLSX writes the sheets as one workbook: a title row, a blank row, a
// header row frozen in place, then the rows as values (no formulas).
func WriteXLSX(w io.Writer, sheets []Sheet) error {
	f := excelize.NewFile()
	defer f.Close()
	bold, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Size: 12}})
	if err != nil {
		return err
	}
	header, err := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"E2E8F0"}},
		Alignment: &excelize.Alignment{WrapText: true, Vertical: "top"},
	})
	if err != nil {
		return err
	}
	formats := map[int]string{Money: "#,##0.00", Qty: "0.000", Pct: "0.0", Date: "dd-mmm-yyyy"}
	styles := map[int]int{}
	for kind, f2 := range formats {
		fmtStr := f2
		id, err := f.NewStyle(&excelize.Style{CustomNumFmt: &fmtStr})
		if err != nil {
			return err
		}
		styles[kind] = id
	}
	widths := map[int]float64{Text: 24, Money: 16, Qty: 12, Pct: 10, Date: 12}
	for i, sh := range sheets {
		if i == 0 {
			if err := f.SetSheetName("Sheet1", sh.Name); err != nil {
				return err
			}
		} else if _, err := f.NewSheet(sh.Name); err != nil {
			return err
		}
		if err := f.SetCellValue(sh.Name, "A1", sh.Title); err != nil {
			return err
		}
		if err := f.SetCellStyle(sh.Name, "A1", "A1", bold); err != nil {
			return err
		}
		hdr := make([]any, len(sh.Columns))
		for c, col := range sh.Columns {
			hdr[c] = col.Name
			name, _ := excelize.ColumnNumberToName(c + 1)
			wd := col.Width
			if wd == 0 {
				wd = widths[col.Kind]
			}
			if err := f.SetColWidth(sh.Name, name, name, wd); err != nil {
				return err
			}
		}
		if err := f.SetSheetRow(sh.Name, "A3", &hdr); err != nil {
			return err
		}
		last, _ := excelize.CoordinatesToCellName(max(len(sh.Columns), 1), 3)
		if err := f.SetCellStyle(sh.Name, "A3", last, header); err != nil {
			return err
		}
		for r, row := range sh.Rows {
			cells := make([]any, len(row))
			for c, v := range row {
				if t, ok := v.(time.Time); ok && t.IsZero() {
					v = nil
				}
				cells[c] = v
			}
			cell, _ := excelize.CoordinatesToCellName(1, 4+r)
			if err := f.SetSheetRow(sh.Name, cell, &cells); err != nil {
				return err
			}
		}
		if len(sh.Rows) > 0 {
			for c, col := range sh.Columns {
				if id, ok := styles[col.Kind]; ok {
					from, _ := excelize.CoordinatesToCellName(c+1, 4)
					to, _ := excelize.CoordinatesToCellName(c+1, 3+len(sh.Rows))
					if err := f.SetCellStyle(sh.Name, from, to, id); err != nil {
						return err
					}
				}
			}
		}
		if err := f.SetPanes(sh.Name, &excelize.Panes{Freeze: true, YSplit: 3, TopLeftCell: "A4", ActivePane: "bottomLeft"}); err != nil {
			return err
		}
	}
	return f.Write(w)
}
