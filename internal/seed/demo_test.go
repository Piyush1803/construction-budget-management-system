package seed_test

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/piyush1803/construction-budget-management-system/internal/notify"
)

// demoScript runs the 10-minute demo script of SEED_STORIES.md as the
// people in the room would click it. Week 8's "done when" is that it runs
// without errors twice in a row on the same data, so it is called twice.
func demoScript(t *testing.T, base, p string, emails map[string]string, mail *notify.Capture, run int) {
	owner := login(t, base, emails["owner"])
	supervisor := login(t, base, emails["supervisor"])

	// 1. The owner dashboard shows the overrun story.
	dash := get(t, owner, p+"/dashboard")
	if !strings.Contains(dash, "over budget") {
		t.Fatal("1: the dashboard shows no overrun")
	}
	// 2. Superstructure: why — steel at ₹78,000/MT against ₹72,000.
	report := get(t, owner, p+"/cost-report")
	detail := get(t, owner, p+"/cost-report/"+headID(t, report, "SS"))
	// After a run, the demo's own steel bill has moved the rate past
	// ₹78,000; the story (actual above the ₹72,000 budget) still holds.
	if !strings.Contains(detail, "₹72,000.00") || run == 1 && !strings.Contains(detail, "₹78,000.00") {
		t.Fatal("2: the Superstructure detail does not show the steel rate drift")
	}
	// 3. The labour heat map points to Floor 3 masonry.
	if !strings.Contains(dash, "+18.2%") || !strings.Contains(get(t, owner, p+"/labour"), "Floor 3") {
		t.Fatal("3: the labour pages do not point to Floor 3")
	}

	// 4 and 5. The client's own BOQ, in a new project, with the client's
	// cost-head names.
	code := "CL" + strings.ToUpper(uuid.NewString()[:6])
	np := postForm(t, owner, base, "/projects/new", url.Values{
		"code": {code}, "name": {"Client rehearsal " + code}, "location": {"Gurugram"},
		"start_date": {"2026-04-01"}, "end_date": {"2028-03-31"}, "budget_basis": {"gst_exclusive"},
	}, http.StatusSeeOther)
	for code, name := range map[string]string{"EW": "Khudai (earthwork)", "PCC": "PCC bed", "RCC": "RCC dhancha",
		"MAS": "Chinai (masonry)", "PLS": "Plaster", "FLR": "Farsh (flooring)"} {
		postForm(t, owner, base, np+"/cost-heads", url.Values{"code": {code}, "name": {name},
			"warn_pct": {"80"}, "high_pct": {"95"}, "tolerance_pct": {"2"}}, 0)
	}
	data, err := os.ReadFile("../importer/testdata/sample-boq-300.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	imp := uploadFile(t, owner, base+np+"/boq/import", "client-boq.xlsx", data)
	preview := get(t, owner, base+imp)
	if !strings.Contains(preview, "Import 295 rows") {
		t.Fatal("4: the import preview does not offer the 295 good rows")
	}
	postForm(t, owner, base, imp+"/commit", url.Values{
		"sheet": {"BOQ"}, "header_row": {"4"}, "col_code": {"0"}, "col_description": {"1"}, "col_unit": {"2"},
		"col_qty": {"3"}, "col_rate": {"4"}, "col_amount": {"5"}, "col_cost_head": {"6"}, "col_dsr_ref": {"7"},
	}, http.StatusSeeOther)
	if n := strings.Count(get(t, owner, base+np+"/boq"), `data-testid="boq-item"`); n != 295 {
		t.Fatalf("4: the imported BOQ has %d items, want 295", n)
	}
	postForm(t, owner, base, np+"/cost-heads", url.Values{"code": {"LIFT"}, "name": {"Lift aur DG (client's head)"},
		"warn_pct": {"80"}, "high_pct": {"95"}, "tolerance_pct": {"2"}}, 0)
	if !strings.Contains(get(t, owner, base+np+"/cost-heads"), "Lift aur DG (client&#39;s head)") {
		t.Fatal("5: the client's cost head is not listed")
	}

	// 6. The supervisor enters a steel bill from a phone: 6 MT at ₹84,000.
	costs := get(t, supervisor, p+"/costs")
	m := regexp.MustCompile(`<option value="([0-9a-f-]{36})"[^>]*>SS-02`).FindStringSubmatch(costs)
	if m == nil {
		t.Fatal("6: the bill form does not offer SS-02")
	}
	before := len(mail.Sent())
	postForm(t, supervisor, p, "/costs", url.Values{
		"client_uuid": {uuid.NewString()}, "kind": {"bill"}, "entry_date": {"2026-12-08"},
		"ref_no": {"STL/DEMO-" + string(rune('0'+run))}, "item_id": {m[1]}, "taxable": {"504000"},
		"gst_rate": {"18"}, "tds_rate": {"0"}, "retention_pct": {"0"},
	}, 0)

	// 7. The alert fires: the steel overrun is now past 10%, so critical,
	// with an email the first time. The second run finds it critical already.
	alerts := get(t, owner, p+"/alerts")
	var critical bool
	for _, a := range strings.Split(alerts, `data-testid="alert" `)[1:] {
		critical = critical || strings.Contains(a, `data-status="open" data-level="critical"`) &&
			strings.Contains(a, "SS Superstructure RCC: forecast")
	}
	if !critical {
		t.Fatal("7: no open critical Superstructure alert after the steel bill")
	}
	if sent := mail.Sent()[before:]; run == 1 {
		var got bool
		for _, e := range sent {
			got = got || strings.HasPrefix(e.Subject, "[CBMS] CRITICAL: SS Superstructure")
		}
		if !got {
			t.Errorf("7: no email for the critical alert; sent %d", len(sent))
		}
	}

	// 8. Download the report.
	if os.Getenv("GOTENBERG_URL") != "" {
		if b := get(t, owner, p+"/report.pdf"); !strings.HasPrefix(b, "%PDF-") {
			t.Fatal("8: report.pdf is not a PDF")
		}
	} else {
		get(t, owner, p+"/report")
	}
}

// postForm posts a form to base+path and checks the status (0: 200 or 303,
// with no error on the form). It returns the redirect location, if any.
func postForm(t *testing.T, c *http.Client, base, path string, form url.Values, want int) string {
	t.Helper()
	res, err := c.PostForm(base+path, form)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	ok := res.StatusCode == want || want == 0 && (res.StatusCode == http.StatusOK || res.StatusCode == http.StatusSeeOther)
	if !ok {
		t.Fatalf("POST %s = %d, want %d\n%.600s", path, res.StatusCode, want, b)
	}
	if want == 0 && bytes.Contains(b, []byte(`data-testid="error-`)) {
		t.Fatalf("POST %s: the form shows an error\n%s", path, errorLines(b))
	}
	return res.Header.Get("Location")
}

func errorLines(b []byte) string {
	var out []string
	for _, m := range regexp.MustCompile(`data-testid="(?:error-[a-z_]+|form-error)">([^<]*)<`).FindAllSubmatch(b, -1) {
		out = append(out, string(m[1]))
	}
	return strings.Join(out, "\n")
}

func uploadFile(t *testing.T, c *http.Client, u, name string, data []byte) string {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write(data)
	_ = mw.Close()
	req, _ := http.NewRequest(http.MethodPost, u, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("upload = %d", res.StatusCode)
	}
	return res.Header.Get("Location")
}
