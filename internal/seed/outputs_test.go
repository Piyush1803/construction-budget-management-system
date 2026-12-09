package seed_test

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

// checkDashboard: the owner dashboard tells the three stories (Week 7's
// "done when"): the Superstructure overrun, Floor 3 masonry labour, and
// plastering under budget, with the open alerts.
func checkDashboard(t *testing.T, owner *http.Client, p string) {
	body := get(t, owner, p+"/dashboard")
	for name, want := range map[string]string{
		"overrun KPI":          "₹9.85 L over budget (1.2%)",
		"alerts KPI":           "1 high, 2 warnings",
		"superstructure":       "SS Superstructure RCC: forecast ₹2,14,10,000.00 is 7.05% over budget",
		"floor 3 masons":       "Floor 3 · MS-01 · Mason: 91 man-days against 77 planned for the work done (+18.2%)",
		"plastering under":     "₹3.92 L under (9.8%)",
		"superstructure over":  "₹14.10 L over (7.1%)",
		"heat-map, floor 3":    "Floor 3",
		"steel the worst item": "SS-02 Reinforcement Fe 550D",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("%s: dashboard lacks %q", name, want)
		}
	}
	for _, id := range []string{"by-head", "waterfall", "s-curve", "cash", "top-items", "labour-weeks", "labour-heat"} {
		if !strings.Contains(body, `data-testid="chart-`+id+`"`) {
			t.Errorf("chart %s missing", id)
		}
	}
	if strings.Contains(body, `data-testid="chart-empty"`) {
		t.Error("no chart may be empty on the seeded project")
	}
	// The heat-map's table: Floor 3 brickwork is the red cell.
	if !strings.Contains(body, "<td class=\"px-2 py-1\">Floor 3</td><td class=\"px-2 py-1 text-right tabular-nums whitespace-nowrap\">BRICK</td>") {
		t.Error("heat-map table has no Floor 3 × BRICK cell")
	}
	if !strings.Contains(body, "+18.2%</td>") {
		t.Error("Floor 3 brickwork must show +18.2% over plan")
	}
}

func checkWorkbook(t *testing.T, owner *http.Client, p string) {
	res, err := owner.Get(p + "/report.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK || !strings.Contains(res.Header.Get("Content-Disposition"), ".xlsx") {
		t.Fatalf("report.xlsx = %d %q", res.StatusCode, res.Header.Get("Content-Disposition"))
	}
	f, err := excelize.OpenReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Cost report", "Commitments", "Bills & costs", "Variations", "Labour", "Monthly", "Alerts"}
	if got := f.GetSheetList(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("sheets = %v, want %v", got, want)
	}
	rows, _ := f.GetRows("Cost report", excelize.Options{RawCellValue: true})
	var ss []string
	for _, r := range rows {
		if len(r) > 9 && r[0] == "SS" {
			ss = r
		}
	}
	if ss == nil || ss[9] != "-1410000" {
		t.Errorf("Cost report SS variance = %v, want -1410000 (a number, in rupees)", ss)
	}
	months, _ := f.GetRows("Monthly")
	if n := len(months) - 3; n < 6 {
		t.Errorf("Monthly sheet has %d months, want at least 6", n)
	}
}

// checkReport: the printable page always; the PDF when a Gotenberg is
// reachable (GOTENBERG_URL, as in CI), in under 5 seconds.
func checkReport(t *testing.T, owner *http.Client, p string) {
	html := get(t, owner, p+"/report")
	for _, want := range []string{"Monthly cost report", `data-testid="report-cost-row" data-code="SS"`, "-₹14,10,000.00", "Alerts log"} {
		if !strings.Contains(html, want) {
			t.Errorf("printable report lacks %q", want)
		}
	}
	if os.Getenv("GOTENBERG_URL") == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("GOTENBERG_URL must be set in CI")
		}
		t.Log("GOTENBERG_URL not set: PDF not checked")
		return
	}
	// Gotenberg starts Chromium on its first conversion; a running server is
	// warm, so the first request is not timed.
	for i, timed := range []bool{false, true} {
		start := time.Now()
		res, err := owner.Get(p + "/report.pdf")
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		took := time.Since(start)
		if res.StatusCode != http.StatusOK || !bytes.HasPrefix(b, []byte("%PDF-")) {
			t.Fatalf("report.pdf = %d, %d bytes: %.200s", res.StatusCode, len(b), b)
		}
		t.Logf("PDF %d: %d KB in %s", i+1, len(b)/1024, took.Round(time.Millisecond))
		if timed && took > 5*time.Second {
			t.Errorf("the PDF took %s, want under 5 s", took)
		}
	}
}
