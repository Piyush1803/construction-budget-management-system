// Package importer reads BOQ spreadsheets: it opens an uploaded .xlsx with
// size limits, suggests which row is the header and which column is which,
// and checks every data row, collecting row-level errors instead of
// stopping at the first one (report §2.7).
package importer

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/shopspring/decimal"
	"github.com/xuri/excelize/v2"

	"github.com/piyush1803/construction-budget-management-system/internal/domain"
)

// Limits on what an upload may contain.
const (
	MaxFileBytes = 5 << 20
	MaxRows      = 5000
	MaxCols      = 60
	maxSheets    = 20
)

// Sheet is one worksheet's raw cell values (not display-formatted).
type Sheet struct {
	Name string
	Rows [][]string
}

// Read opens an .xlsx and returns every sheet's raw values. Zip sizes are
// capped so a crafted file cannot exhaust memory or disk.
func Read(r io.Reader) ([]Sheet, error) {
	f, err := excelize.OpenReader(io.LimitReader(r, MaxFileBytes+1), excelize.Options{
		UnzipSizeLimit:    100 << 20,
		UnzipXMLSizeLimit: 50 << 20,
	})
	if err != nil {
		return nil, errors.New("this file could not be read as an Excel workbook (.xlsx)")
	}
	defer f.Close()
	names := f.GetSheetList()
	if len(names) > maxSheets {
		names = names[:maxSheets]
	}
	var out []Sheet
	for _, name := range names {
		rows, err := f.Rows(name)
		if err != nil {
			continue // chart sheets and the like have no rows
		}
		s := Sheet{Name: name}
		for rows.Next() {
			if len(s.Rows) == MaxRows {
				rows.Close()
				return nil, fmt.Errorf("sheet %q has more than %d rows; split the file", name, MaxRows)
			}
			cols, err := rows.Columns(excelize.Options{RawCellValue: true})
			if err != nil {
				rows.Close()
				return nil, fmt.Errorf("sheet %q could not be read: %v", name, err)
			}
			if len(cols) > MaxCols {
				cols = cols[:MaxCols]
			}
			s.Rows = append(s.Rows, cols)
		}
		rows.Close()
		out = append(out, s)
	}
	if len(out) == 0 {
		return nil, errors.New("the workbook has no worksheets")
	}
	return out, nil
}

// Field is a BOQ column the user maps.
type Field string

const (
	FCode        Field = "code"
	FDescription Field = "description"
	FUnit        Field = "unit"
	FQty         Field = "qty"
	FRate        Field = "rate"
	FAmount      Field = "amount"
	FCostHead    Field = "cost_head"
	FDSR         Field = "dsr_ref"
)

// Fields in form order, with labels; Required ones must be mapped.
var Fields = []struct {
	Field    Field
	Label    string
	Required bool
}{
	{FCode, "Item no.", true},
	{FDescription, "Description", true},
	{FUnit, "Unit", true},
	{FQty, "Quantity", true},
	{FRate, "Rate", true},
	{FAmount, "Amount (checked against qty × rate)", false},
	{FCostHead, "Cost head (code or name)", false},
	{FDSR, "DSR ref", false},
}

// Mapping says where the data is: HeaderRow is 1-based as Excel shows it,
// Cols gives each mapped field's 0-based column. DefaultHead is the cost
// head for rows without one.
type Mapping struct {
	Sheet       string        `json:"sheet"`
	HeaderRow   int           `json:"header_row"`
	Cols        map[Field]int `json:"cols"`
	DefaultHead string        `json:"default_head"`
}

// ColName turns a 0-based column index into its letter: 0 -> A, 27 -> AB.
func ColName(i int) string {
	n, err := excelize.ColumnNumberToName(i + 1)
	if err != nil {
		return "?"
	}
	return n
}

var nonWord = regexp.MustCompile(`[^a-z0-9]+`)

func norm(s string) string {
	return strings.TrimSpace(nonWord.ReplaceAllString(strings.ToLower(s), " "))
}

// guess says which field a header cell names, in priority order so that
// "Item description" is a description and "Rate (Rs)" is not an amount.
func guess(header string) (Field, bool) {
	h := norm(header)
	has := func(words ...string) bool {
		for _, w := range words {
			if h == w || strings.HasPrefix(h, w+" ") || strings.HasSuffix(h, " "+w) || strings.Contains(h, " "+w+" ") {
				return true
			}
		}
		return false
	}
	switch {
	case h == "":
		return "", false
	case has("description", "particulars", "particular", "item description", "work description"):
		return FDescription, true
	case has("qty", "quantity", "qnty"):
		return FQty, true
	case has("rate", "unit rate"):
		return FRate, true
	case has("amount", "amt", "total amount", "value"):
		return FAmount, true
	case has("unit", "uom", "units"):
		return FUnit, true
	case has("dsr", "dsr no", "dsr ref", "schedule ref", "sor"):
		return FDSR, true
	case has("cost head", "head", "category", "trade"):
		return FCostHead, true
	case has("item no", "item code", "code", "s no", "sl no", "sr no", "sno", "item"):
		return FCode, true
	}
	return "", false
}

// Suggest finds the most header-like row in the first 30 and maps its
// columns. It returns header row 0 when nothing looks like a header.
func Suggest(rows [][]string) (headerRow int, cols map[Field]int) {
	best := 1 // a header row needs at least two recognised columns
	cols = map[Field]int{}
	for i := 0; i < len(rows) && i < 30; i++ {
		found := map[Field]int{}
		for c, cell := range rows[i] {
			if f, ok := guess(cell); ok {
				if _, dup := found[f]; !dup {
					found[f] = c
				}
			}
		}
		if len(found) > best {
			best, headerRow, cols = len(found), i+1, found
		}
	}
	return headerRow, cols
}

// Row is a valid BOQ line ready to insert.
type Row struct {
	Line                         int // Excel row number
	Code, Description, Unit, DSR string
	HeadID                       string
	Qty                          decimal.Decimal
	Rate, Amount                 domain.Paise
	FileAmount                   domain.Paise // the file's own amount, when mapped
}

// RowError is a line that will not be imported, with every problem found.
type RowError struct {
	Line              int
	Code, Description string
	Problems          []string
}

// Result is the outcome of checking a sheet.
type Result struct {
	Rows    []Row
	Errors  []RowError
	Skipped int // blank, heading and total lines (no quantity and no rate)
	// Total is qty × rate of the good rows; FileTotal sums the file's own
	// amounts for the same rows (rows with an empty amount cell add nothing,
	// so a gap shows up as a mismatch rather than being hidden).
	Total, FileTotal domain.Paise
}

// Resolver finds a cost head by the text in the cost-head column.
type Resolver func(text string) (headID string, ok bool)

// Parse checks the rows under the header. existing holds item codes the
// project already has (upper case); duplicates of those or within the
// file are errors.
func Parse(rows [][]string, m Mapping, resolve Resolver, existing map[string]bool) Result {
	var res Result
	seen := map[string]int{}
	_, hasAmount := m.Cols[FAmount]
	for i := m.HeaderRow; i < len(rows); i++ {
		cells := rows[i]
		get := func(f Field) string {
			c, ok := m.Cols[f]
			if !ok || c < 0 || c >= len(cells) {
				return ""
			}
			return strings.TrimSpace(cells[c])
		}
		qtyS, rateS := get(FQty), get(FRate)
		if qtyS == "" && rateS == "" {
			res.Skipped++ // blank, a section heading or a total line
			continue
		}
		line := i + 1
		row := Row{
			Line: line, Code: strings.ToUpper(get(FCode)), Description: get(FDescription),
			Unit: get(FUnit), DSR: get(FDSR),
		}
		var problems []string
		bad := func(format string, a ...any) { problems = append(problems, fmt.Sprintf(format, a...)) }

		switch {
		case row.Code == "":
			bad("item no. is empty")
		case len(row.Code) > 20 || strings.ContainsAny(row.Code, " /\\"):
			bad("item no. %q must be up to 20 characters without spaces", row.Code)
		case existing[row.Code]:
			bad("item no. %s is already in this project's BOQ", row.Code)
		case seen[row.Code] > 0:
			bad("item no. %s is repeated (first on row %d)", row.Code, seen[row.Code])
		}
		if row.Code != "" && seen[row.Code] == 0 {
			seen[row.Code] = line
		}
		if row.Description == "" {
			bad("description is empty")
		} else if len(row.Description) > 500 {
			bad("description is longer than 500 characters")
		}
		if row.Unit == "" {
			bad("unit is empty")
		} else if len(row.Unit) > 10 {
			bad("unit %q is longer than 10 characters", row.Unit)
		}
		if len(row.DSR) > 30 {
			bad("DSR ref is longer than 30 characters")
		}

		qty, qerr := domain.ParseSheetNumber(qtyS, 3)
		switch {
		case qtyS == "":
			bad("quantity is empty")
		case qerr != nil:
			bad("quantity %q: %v", qtyS, qerr)
		case qty.IsNegative():
			bad("quantity %s is negative", qtyS)
		case qty.GreaterThanOrEqual(decimal.New(1, 11)):
			bad("quantity %s is too large", qtyS)
		}
		rate, rerr := domain.ParseSheetNumber(rateS, 2)
		switch {
		case rateS == "":
			bad("rate is empty")
		case rerr != nil:
			bad("rate %q: %v", rateS, rerr)
		case rate.IsNegative():
			bad("rate %s is negative", rateS)
		}

		headText := get(FCostHead)
		switch {
		case headText != "":
			id, ok := resolve(headText)
			if !ok {
				bad("cost head %q is not in this project", headText)
			}
			row.HeadID = id
		case m.DefaultHead != "":
			row.HeadID = m.DefaultHead
		default:
			bad("no cost head: map a cost-head column or choose a default head")
		}

		if len(problems) == 0 {
			row.Qty = qty
			row.Rate = domain.Paise(rate.Shift(2).IntPart())
			row.Amount = domain.AmountFromQtyRate(qty, row.Rate)
			if row.Amount < 0 {
				bad("quantity × rate is too large")
			}
			if amtS := get(FAmount); hasAmount && amtS != "" && len(problems) == 0 {
				amt, err := domain.ParseSheetNumber(amtS, 2)
				if err != nil {
					bad("amount %q: %v", amtS, err)
				} else if fa := domain.Paise(amt.Shift(2).IntPart()); fa != row.Amount {
					bad("amount in file %s does not match quantity × rate %s", domain.FormatINR(fa), domain.FormatINR(row.Amount))
				} else {
					row.FileAmount = fa
				}
			}
		}

		if len(problems) > 0 {
			desc := row.Description
			if r := []rune(desc); len(r) > 80 {
				desc = string(r[:77]) + "..."
			}
			res.Errors = append(res.Errors, RowError{Line: line, Code: row.Code, Description: desc, Problems: problems})
			continue
		}
		res.Rows = append(res.Rows, row)
		res.Total += row.Amount
		res.FileTotal += row.FileAmount
	}
	return res
}
