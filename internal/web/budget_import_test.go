package web_test

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/piyush1803/construction-budget-management-system/internal/domain"
	"github.com/piyush1803/construction-budget-management-system/internal/importer"
)

const samplePath = "../importer/testdata/sample-boq-300.xlsx"

func upload(t *testing.T, c *http.Client, path, name string, data []byte) resp {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write(data)
	_ = mw.Close()
	req, _ := http.NewRequest(http.MethodPost, fx.srv.URL+path, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return do(t, c, req)
}

// sampleMapping is the column layout of the sample workbook.
func sampleMapping() url.Values {
	return url.Values{
		"sheet": {"BOQ"}, "header_row": {"4"}, "col_code": {"0"}, "col_description": {"1"}, "col_unit": {"2"},
		"col_qty": {"3"}, "col_rate": {"4"}, "col_amount": {"5"}, "col_cost_head": {"6"}, "col_dsr_ref": {"7"},
	}
}

// sampleExpected parses the sample the way the app should, for the totals.
func sampleExpected(t *testing.T) importer.Result {
	t.Helper()
	f, err := os.Open(samplePath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sheets, err := importer.Read(f)
	if err != nil {
		t.Fatal(err)
	}
	h, cols := importer.Suggest(sheets[0].Rows)
	known := map[string]bool{"EW": true, "PCC": true, "RCC": true, "MAS": true, "PLS": true, "FLR": true}
	return importer.Parse(sheets[0].Rows, importer.Mapping{HeaderRow: h, Cols: cols},
		func(s string) (string, bool) { return s, known[s] }, nil)
}

func addHeads(t *testing.T, c *http.Client, p string, codes ...string) map[string]string {
	t.Helper()
	ids := map[string]string{}
	for _, code := range codes {
		r := postHX(t, c, p+"/cost-heads", headForm("", code, "Head "+code))
		mustCode(t, r, 200, "add head "+code)
		ids[code] = idIn(t, r.body, "data-code", code, "cost-heads")
	}
	return ids
}

// TestImportSampleBOQ is Week 3's "done when": the 300-row sample with 5 bad
// rows shows the errors, imports the good rows, and the totals match the
// file to the paisa.
func TestImportSampleBOQ(t *testing.T) {
	c := login(t, "owner")
	p := createProject(t, c)
	addHeads(t, c, p, "EW", "PCC", "RCC", "MAS", "PLS", "FLR")
	data, err := os.ReadFile(samplePath)
	if err != nil {
		t.Fatal(err)
	}

	mustCode(t, get(t, c, p+"/boq/import"), 200, "import page")
	r := upload(t, c, p+"/boq/import", "sample-boq-300.xlsx", data)
	mustCode(t, r, http.StatusSeeOther, "upload")
	imp := r.location
	if !strings.HasPrefix(imp, p+"/boq/import/") {
		t.Fatalf("upload redirected to %q", imp)
	}

	// The suggested mapping is already complete; the preview lists the 5 bad rows.
	want := sampleExpected(t)
	r = get(t, c, imp)
	mustCode(t, r, 200, "preview")
	if n := strings.Count(r.body, `data-testid="import-error"`); n != 5 {
		t.Fatalf("preview lists %d bad rows, want 5", n)
	}
	for _, line := range []string{"quantity is empty", "rate \"as per actual\"", "is negative", "cost head \"XYZ\"", "is repeated"} {
		if !strings.Contains(r.body, strings.ReplaceAll(line, `"`, "&#34;")) {
			t.Errorf("preview does not explain %q", line)
		}
	}
	if !strings.Contains(r.body, "Import 295 rows") || !strings.Contains(r.body, `data-testid="totals-match"`) {
		t.Fatal("preview should offer 295 rows and show matching totals")
	}
	if !strings.Contains(r.body, domain.FormatINR(want.Total)) {
		t.Fatalf("preview lacks the total %s", domain.FormatINR(want.Total))
	}

	// HTMX re-renders only the preview when the mapping changes.
	m := sampleMapping()
	m.Del("col_qty")
	req, _ := http.NewRequest(http.MethodGet, fx.srv.URL+imp+"?"+m.Encode(), nil)
	req.Header.Set("HX-Request", "true")
	r = do(t, c, req)
	if !strings.HasPrefix(strings.TrimSpace(r.body), `<section id="import"`) || !strings.Contains(r.body, `data-testid="missing-fields"`) {
		t.Fatal("unmapped quantity should be reported in the HTMX section")
	}

	r = post(t, c, imp+"/commit", sampleMapping())
	mustCode(t, r, http.StatusSeeOther, "commit")
	if r.location != p+"/boq" {
		t.Fatalf("commit redirected to %q", r.location)
	}
	// A second click changes nothing.
	mustCode(t, post(t, c, imp+"/commit", sampleMapping()), http.StatusSeeOther, "second commit")

	r = get(t, c, p+"/boq")
	if strings.Count(r.body, `data-testid="boq-item"`) != 295 {
		t.Fatalf("BOQ has %d items, want 295", strings.Count(r.body, `data-testid="boq-item"`))
	}
	if !strings.Contains(r.body, `data-testid="boq-total">`+domain.FormatINR(want.FileTotal)+`<`) {
		t.Fatalf("BOQ total is not the file's total %s", domain.FormatINR(want.FileTotal))
	}
	r = get(t, c, p+"/audit")
	if !strings.Contains(r.body, `data-entity="boq import" data-action="imported"`) {
		t.Fatal("import not in the audit log")
	}

	// Exports read back the same items and total.
	r = get(t, c, p+"/boq.xlsx")
	mustCode(t, r, 200, "export")
	sheets, err := importer.Read(strings.NewReader(r.body))
	if err != nil {
		t.Fatal(err)
	}
	h, cols := importer.Suggest(sheets[0].Rows)
	res := importer.Parse(sheets[0].Rows, importer.Mapping{HeaderRow: h, Cols: cols},
		func(s string) (string, bool) { return s, true }, nil)
	if len(res.Rows) != 295 || res.Total != want.Total || res.FileTotal != want.Total {
		t.Fatalf("export round trip: %d rows, total %d / %d, want %d", len(res.Rows), res.Total, res.FileTotal, want.Total)
	}

	// Importing the same file again: every row is now a duplicate.
	r = upload(t, c, p+"/boq/import", "again.xlsx", data)
	r = get(t, c, r.location)
	if !strings.Contains(r.body, "already in this project") || strings.Contains(r.body, `data-testid="commit-form"`) {
		t.Fatal("re-importing must flag every row as a duplicate and offer no commit")
	}
}

func TestImportRefusals(t *testing.T) {
	c := login(t, "owner")
	p := createProject(t, c)
	r := upload(t, c, p+"/boq/import", "notes.xlsx", []byte("not a spreadsheet"))
	mustCode(t, r, http.StatusUnprocessableEntity, "garbage upload")
	if !strings.Contains(r.body, "could not be read") {
		t.Fatal("bad file not explained")
	}
	data, _ := os.ReadFile(samplePath)
	sp := "/projects/" + fx.project.ID.String()
	mustCode(t, upload(t, login(t, "supervisor"), sp+"/boq/import", "x.xlsx", data), 403, "supervisor upload")
	mustCode(t, get(t, login(t, "supervisor"), sp+"/boq.xlsx"), 200, "supervisor export")
	r = get(t, c, p+"/boq/template.xlsx")
	mustCode(t, r, 200, "template")
	if _, err := importer.Read(strings.NewReader(r.body)); err != nil {
		t.Fatal("template does not open:", err)
	}
	// Another project's import id is not found through this project.
	r = upload(t, c, p+"/boq/import", "s.xlsx", data)
	other := "/projects/" + fx.otherProj.ID.String() + strings.TrimPrefix(r.location, p)
	mustCode(t, get(t, c, other), http.StatusNotFound, "import via another project")
}

var rbCell = func(code string) *regexp.Regexp {
	return regexp.MustCompile(`(?s)data-code="` + code + `".*?data-testid="rb">([^<]+)<`)
}

func rb(t *testing.T, body, code string) string {
	t.Helper()
	m := rbCell(code).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no revised budget for %s", code)
	}
	return m[1]
}

func totalRB(t *testing.T, body string) string {
	t.Helper()
	m := regexp.MustCompile(`(?s)data-testid="budget-total".*?data-testid="rb">([^<]+)<`).FindStringSubmatch(body)
	if m == nil {
		t.Fatal("no total")
	}
	return m[1]
}

func change(typ, from, to, amount, ref string) url.Values {
	return url.Values{"client_uuid": {uuid.NewString()}, "type": {typ}, "from_head": {from}, "to_head": {to},
		"amount": {amount}, "reason": {"Test " + ref}, "ref_no": {ref}}
}

func TestBudgetVersionAndChanges(t *testing.T) {
	owner := login(t, "owner")
	p := createProject(t, owner)
	heads := addHeads(t, owner, p, "CIV", "CONT")
	mustCode(t, postHX(t, owner, p+"/boq", boqForm(heads["CIV"], "1", "1", "1000")), 200, "BOQ CIV")
	mustCode(t, postHX(t, owner, p+"/boq", boqForm(heads["CONT"], "2", "1", "500")), 200, "BOQ CONT")

	// The project creator is the owner; add the fixture PM to test roles.
	pm := login(t, "pm")
	sp := "/projects/" + fx.project.ID.String()
	mustCode(t, postHX(t, pm, sp+"/budget/freeze", nil), 403, "PM cannot approve the original budget")
	mustCode(t, get(t, login(t, "supervisor"), sp+"/budget"), 403, "supervisor cannot see the budget")

	r := postHX(t, owner, p+"/budget/changes", change("variation", "", heads["CIV"], "100", "EARLY"))
	mustCode(t, r, http.StatusUnprocessableEntity, "change before the original budget")

	r = postHX(t, owner, p+"/budget/freeze", nil)
	mustCode(t, r, 200, "approve original budget")
	if !strings.Contains(r.body, `data-testid="budget-frozen"`) || totalRB(t, r.body) != "₹1,500.00" {
		t.Fatal("original budget not approved at ₹1,500.00")
	}
	mustCode(t, postHX(t, owner, p+"/budget/freeze", nil), http.StatusConflict, "approve twice")

	// The BOQ is now locked.
	r = postHX(t, owner, p+"/boq", boqForm(heads["CIV"], "3", "1", "1"))
	mustCode(t, r, http.StatusUnprocessableEntity, "add BOQ item after approval")
	if !strings.Contains(r.body, "the BOQ is locked") {
		t.Fatal("lock not explained")
	}
	if r := get(t, owner, p+"/boq"); !strings.Contains(r.body, `data-testid="boq-locked"`) || strings.Contains(r.body, `data-testid="boq-add"`) {
		t.Fatal("locked BOQ must show the notice and no add form")
	}
	data, _ := os.ReadFile(samplePath)
	mustCode(t, upload(t, owner, p+"/boq/import", "x.xlsx", data), http.StatusConflict, "import after approval")

	// A transfer from contingency, sent twice by a double tap: one request.
	tr := change("transfer", heads["CONT"], heads["CIV"], "300", "T1")
	mustCode(t, postHX(t, owner, p+"/budget/changes", tr), 200, "request transfer")
	r = postHX(t, owner, p+"/budget/changes", tr)
	if n := strings.Count(r.body, `data-testid="change"`); n != 1 {
		t.Fatalf("double submit made %d requests", n)
	}
	t1 := idIn(t, r.body, "data-ref", "T1", "changes")
	r = postHX(t, owner, p+"/budget/changes/"+t1+"/approve", nil)
	mustCode(t, r, 200, "approve transfer")
	if rb(t, r.body, "CIV") != "₹1,300.00" || rb(t, r.body, "CONT") != "₹200.00" || totalRB(t, r.body) != "₹1,500.00" {
		t.Fatalf("after transfer: CIV %s CONT %s total %s", rb(t, r.body, "CIV"), rb(t, r.body, "CONT"), totalRB(t, r.body))
	}
	mustCode(t, postHX(t, owner, p+"/budget/changes/"+t1+"/approve", nil), http.StatusConflict, "approve twice")

	// A transfer larger than what is left is refused at approval.
	r = postHX(t, owner, p+"/budget/changes", change("transfer", heads["CONT"], heads["CIV"], "300", "T2"))
	t2 := idIn(t, r.body, "data-ref", "T2", "changes")
	r = postHX(t, owner, p+"/budget/changes/"+t2+"/approve", nil)
	mustCode(t, r, http.StatusConflict, "over-transfer")
	if !strings.Contains(r.body, "only ₹200.00") {
		t.Fatal("over-transfer not explained")
	}
	mustCode(t, postHX(t, owner, p+"/budget/changes/"+t2+"/reject", nil), 200, "reject T2")

	// A variation raises the revised budget; the original stays.
	r = postHX(t, owner, p+"/budget/changes", change("variation", "", heads["CIV"], "250", "V1"))
	r = postHX(t, owner, p+"/budget/changes/"+idIn(t, r.body, "data-ref", "V1", "changes")+"/approve", nil)
	mustCode(t, r, 200, "approve variation")
	if totalRB(t, r.body) != "₹1,750.00" || rb(t, r.body, "CIV") != "₹1,550.00" {
		t.Fatalf("after variation total %s", totalRB(t, r.body))
	}
	if !strings.Contains(r.body, "₹1,000.00") {
		t.Fatal("original budget of CIV must still show ₹1,000.00")
	}
	// An omission larger than the head is refused.
	r = postHX(t, owner, p+"/budget/changes", change("variation", "", heads["CIV"], "-2000", "O1"))
	mustCode(t, postHX(t, owner, p+"/budget/changes/"+idIn(t, r.body, "data-ref", "O1", "changes")+"/approve", nil), http.StatusConflict, "omission below zero")

	for name, f := range map[string]url.Values{
		"no reason":          func() url.Values { v := change("variation", "", heads["CIV"], "1", "X"); v.Set("reason", ""); return v }(),
		"transfer to itself": change("transfer", heads["CIV"], heads["CIV"], "1", "X"),
		"negative transfer":  change("transfer", heads["CONT"], heads["CIV"], "-1", "X"),
		"zero":               change("variation", "", heads["CIV"], "0", "X"),
		"foreign head":       change("variation", "", uuid.NewString(), "1", "X"),
	} {
		r := postHX(t, owner, p+"/budget/changes", f)
		if r.code != http.StatusUnprocessableEntity && r.code != http.StatusConflict {
			t.Errorf("%s = %d, want a refusal", name, r.code)
		}
	}

	r = get(t, owner, p+"/audit")
	for _, want := range []string{
		`data-entity="budget version" data-action="approved"`,
		`data-entity="budget change" data-action="approved"`,
		`data-entity="budget change" data-action="rejected"`,
	} {
		if !strings.Contains(r.body, want) {
			t.Errorf("audit lacks %s", want)
		}
	}
}
