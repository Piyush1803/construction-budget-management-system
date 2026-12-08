package web_test

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// optionID finds the value of the <option> whose label starts with label.
func optionID(t *testing.T, body, label string) string {
	t.Helper()
	m := regexp.MustCompile(`<option value="([0-9a-f-]{36})"[^>]*>` + regexp.QuoteMeta(label)).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no option %q", label)
	}
	return m[1]
}

// cell reads one data-testid cell after the row marked by rowAttr.
func cell(t *testing.T, body, rowAttr, field string) string {
	t.Helper()
	m := regexp.MustCompile(`(?s)` + regexp.QuoteMeta(rowAttr) + `.*?data-testid="` + field + `">\s*([^<]*?)\s*<`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no %s in row %s", field, rowAttr)
	}
	return m[1]
}

func vendorForm(name, typ string) url.Values {
	return url.Values{"name": {name}, "type": {typ}}
}

func commitment(kind, ref, vendor, head, item, amount string) url.Values {
	return url.Values{"client_uuid": {uuid.NewString()}, "kind": {kind}, "ref_no": {ref}, "date": {"2026-06-01"},
		"vendor_id": {vendor}, "head_id": {head}, "item_id": {item}, "amount": {amount}}
}

// entry is a cost-entry form; kv overrides fields.
func entry(kind string, kv ...string) url.Values {
	v := url.Values{"client_uuid": {uuid.NewString()}, "kind": {kind}, "entry_date": {"2026-09-15"},
		"gst_rate": {"18"}, "tds_rate": {"0"}, "retention_pct": {"0"}}
	for i := 0; i+1 < len(kv); i += 2 {
		v.Set(kv[i], kv[i+1])
	}
	return v
}

func measure(item, qty string) url.Values {
	return url.Values{"client_uuid": {uuid.NewString()}, "item_id": {item}, "qty": {qty}, "measured_on": {"2026-09-20"}}
}

func item(head, code, unit, qty, rate string) url.Values {
	return url.Values{"cost_head_id": {head}, "code": {code}, "description": {"Item " + code}, "unit": {unit}, "qty": {qty}, "rate": {rate}}
}

// TestCostReportMatchesHandCalculation is Week 4's "done when": the cost
// report shows OB/RB/C/A/ETC/EAC/VAC exactly as hand-calculated in
// docs/week4-cost-report-check.md.
func TestCostReportMatchesHandCalculation(t *testing.T) {
	owner := login(t, "owner")
	code := "W4" + strings.ToUpper(uuid.NewString()[:6])
	r := post(t, owner, "/projects/new", url.Values{
		"code": {code}, "name": {"Week4 " + code}, "location": {"Gurugram"}, "budget_basis": {"gst_exclusive"},
	})
	mustCode(t, r, http.StatusSeeOther, "create project")
	p := r.location

	// Heads: Superstructure has two sub-heads.
	heads := addHeads(t, owner, p, "EW", "SS", "MS", "PL", "CT")
	for _, sub := range []string{"SSC", "SST"} {
		r = postHX(t, owner, p+"/cost-heads", headForm(heads["SS"], sub, "Sub "+sub))
		mustCode(t, r, 200, "add "+sub)
		heads[sub] = idIn(t, r.body, "data-code", sub, "cost-heads")
	}
	items := map[string]string{}
	for _, it := range []url.Values{
		item(heads["EW"], "EW-01", "cum", "2400", "300"),
		item(heads["SSC"], "SS-01", "cum", "1150", "9000"),
		item(heads["SST"], "SS-02", "MT", "120", "72000"),
		item(heads["MS"], "MS-01", "cum", "650", "7000"),
		item(heads["PL"], "PL-01", "sqm", "14000", "280"),
		item(heads["CT"], "CT-01", "LS", "1", "1000000"),
	} {
		r = postHX(t, owner, p+"/boq", it)
		mustCode(t, r, 200, "BOQ "+it.Get("code"))
		items[it.Get("code")] = idIn(t, r.body, "data-code", it.Get("code"), "boq")
	}

	// Original budget, then a transfer, a variation and a pending variation.
	mustCode(t, postHX(t, owner, p+"/budget/freeze", nil), 200, "approve original budget")
	for _, c := range []url.Values{
		change("transfer", heads["CT"], heads["MS"], "4,00,000", "T1"),
		change("variation", "", heads["EW"], "1,00,000", "V1"),
		change("variation", "", heads["SST"], "5,00,000", "V2"),
	} {
		r = postHX(t, owner, p+"/budget/changes", c)
		mustCode(t, r, 200, "request "+c.Get("ref_no"))
	}
	for _, ref := range []string{"T1", "V1"} {
		mustCode(t, postHX(t, owner, p+"/budget/changes/"+idIn(t, r.body, "data-ref", ref, "changes")+"/approve", nil), 200, "approve "+ref)
	}

	// Vendors (shared by the organisation, so the names carry the run's code).
	vendors := map[string]string{}
	for name, typ := range map[string]string{"Steel": "supplier", "Builders": "contractor", "Thekedar": "thekedar", "Earth": "contractor"} {
		mustCode(t, postHX(t, owner, p+"/vendors", vendorForm(name+" "+code, typ)), 200, "vendor "+name)
	}
	r = get(t, owner, p+"/commitments")
	for _, name := range []string{"Steel", "Builders", "Thekedar", "Earth"} {
		vendors[name] = optionID(t, r.body, name+" "+code)
	}

	for _, c := range []url.Values{
		commitment("po", "PO-ST-1", vendors["Steel"], "", items["SS-02"], "93,60,000"),
		commitment("work_order", "WO-RCC-1", vendors["Builders"], "", items["SS-01"], "1,03,50,000"),
		commitment("labour_contract", "LC-MS-1", vendors["Thekedar"], "", items["MS-01"], "20,00,000"),
		commitment("po", "PO-PL-1", vendors["Steel"], heads["PL"], "", "5,00,000"),
		commitment("work_order", "WO-EW-1", vendors["Earth"], "", items["EW-01"], "7,50,000"),
	} {
		r = postHX(t, owner, p+"/commitments", c)
		mustCode(t, r, 200, "commitment "+c.Get("ref_no"))
	}
	orders := map[string]string{}
	for _, ref := range []string{"PO-ST-1", "WO-RCC-1", "LC-MS-1", "PO-PL-1", "WO-EW-1"} {
		orders[ref] = idIn(t, r.body, "data-ref", ref, "commitments")
	}

	// Bills. The project budget excludes GST, so actual = taxable value.
	for _, e := range []url.Values{
		entry("ra_bill", "ra_no", "1", "commitment_id", orders["WO-EW-1"], "taxable", "7,40,000", "tds_rate", "2", "retention_pct", "5"),
		entry("bill", "ref_no", "ST/101", "commitment_id", orders["PO-ST-1"], "taxable", "23,40,000", "tds_rate", "0.1"),
		entry("bill", "ref_no", "ST/102", "commitment_id", orders["PO-ST-1"], "taxable", "28,08,000", "tds_rate", "0.1"),
		entry("ra_bill", "ra_no", "1", "commitment_id", orders["WO-RCC-1"], "taxable", "54,00,000", "tds_rate", "2", "retention_pct", "5"),
		entry("expense", "head_id", heads["SSC"], "taxable", "1,20,000", "description", "Shuttering hire"),
		entry("ra_bill", "ra_no", "1", "commitment_id", orders["LC-MS-1"], "taxable", "8,00,000", "gst_rate", "0", "tds_rate", "1"),
		entry("bill", "ref_no", "BR-9", "item_id", items["MS-01"], "taxable", "10,00,000", "gst_rate", "5"),
		entry("bill", "ref_no", "PL-1", "item_id", items["PL-01"], "taxable", "3,00,000"),
	} {
		r = postHX(t, owner, p+"/costs", e)
		mustCode(t, r, 200, "cost entry "+e.Get("taxable"))
		if !strings.Contains(r.body, `data-testid="saved"`) {
			t.Fatalf("entry %s not confirmed:\n%s", e.Get("taxable"), r.body)
		}
	}
	// 7,40,000 + 18% GST − 2% TDS − 5% retention = 8,21,400 payable.
	if !strings.Contains(r.body, "₹8,21,400.00") {
		t.Error("RA bill net payable is not ₹8,21,400.00")
	}

	for _, m := range []url.Values{
		measure(items["EW-01"], "2400"), measure(items["SS-02"], "30"), measure(items["SS-02"], "36"),
		measure(items["SS-01"], "600"), measure(items["MS-01"], "300"), measure(items["PL-01"], "1000"),
	} {
		mustCode(t, postHX(t, owner, p+"/progress", m), 200, "measure")
	}
	mustCode(t, postHX(t, owner, p+"/commitments/"+orders["WO-EW-1"]+"/close", nil), 200, "close WO-EW-1")
	mustCode(t, postHX(t, owner, p+"/commitments/"+orders["PO-PL-1"]+"/cancel", nil), 200, "cancel PO-PL-1")

	r = get(t, owner, p+"/cost-report")
	mustCode(t, r, 200, "cost report")
	row := func(code string) string { return `data-testid="cost-row" data-code="` + code + `"` }
	if got := cell(t, r.body, row("PL"), "etc"); got != "₹36,20,000.00" {
		t.Errorf("PL ETC before the override = %s, want ₹36,20,000.00 (remaining budget)", got)
	}

	// The PM's own forecast for plastering replaces the calculated one.
	mustCode(t, postHX(t, owner, p+"/cost-report/"+heads["SS"]+"/forecast", url.Values{"etc": {"1"}, "note": {"x"}}),
		http.StatusUnprocessableEntity, "override on a head with sub-heads")
	mustCode(t, postHX(t, owner, p+"/cost-report/"+heads["PL"]+"/forecast",
		url.Values{"etc": {"33,00,000"}, "note": {"Rates locked with the contractor"}}), 200, "override PL")

	r = get(t, owner, p+"/cost-report")
	fields := []string{"ob", "rb", "committed", "actual", "outstanding", "etc", "eac", "vac", "consumed", "progress"}
	want := map[string][]string{
		"EW":  {"₹7,20,000.00", "₹8,20,000.00", "₹7,50,000.00", "₹7,40,000.00", "₹0.00", "₹1,00,000.00", "₹8,40,000.00", "-₹20,000.00", "90.2%", "100.0%"},
		"SS":  {"₹1,89,90,000.00", "₹1,89,90,000.00", "₹1,97,10,000.00", "₹1,06,68,000.00", "₹91,62,000.00", "₹91,62,000.00", "₹1,98,30,000.00", "-₹8,40,000.00", "104.4%", "53.5%"},
		"SSC": {"₹1,03,50,000.00", "₹1,03,50,000.00", "₹1,03,50,000.00", "₹55,20,000.00", "₹49,50,000.00", "₹49,50,000.00", "₹1,04,70,000.00", "-₹1,20,000.00", "101.2%", "52.2%"},
		"SST": {"₹86,40,000.00", "₹86,40,000.00", "₹93,60,000.00", "₹51,48,000.00", "₹42,12,000.00", "₹42,12,000.00", "₹93,60,000.00", "-₹7,20,000.00", "108.3%", "55.0%"},
		"MS":  {"₹45,50,000.00", "₹49,50,000.00", "₹20,00,000.00", "₹18,00,000.00", "₹12,00,000.00", "₹25,00,000.00", "₹43,00,000.00", "₹6,50,000.00", "60.6%", "46.2%"},
		"PL":  {"₹39,20,000.00", "₹39,20,000.00", "₹0.00", "₹3,00,000.00", "₹0.00", "₹33,00,000.00", "₹36,00,000.00", "₹3,20,000.00", "7.7%", "7.1%"},
		"CT":  {"₹10,00,000.00", "₹6,00,000.00", "₹0.00", "₹0.00", "₹0.00", "₹6,00,000.00", "₹6,00,000.00", "₹0.00", "0.0%", "0.0%"},
		"":    {"₹2,91,80,000.00", "₹2,92,80,000.00", "₹2,24,60,000.00", "₹1,35,08,000.00", "₹1,03,62,000.00", "₹1,56,62,000.00", "₹2,91,70,000.00", "₹1,10,000.00", "81.5%", "45.4%"},
	}
	for code, vals := range want {
		marker := row(code)
		if code == "" {
			marker = `data-testid="cost-total"`
		}
		for i, f := range fields {
			if got := cell(t, r.body, marker, f); got != vals[i] {
				t.Errorf("%s %s = %s, want %s", code, f, got, vals[i])
			}
		}
	}
	methods := map[string]string{"EW": "quantity", "SSC": "quantity", "SST": "quantity", "MS": "quantity", "PL": "manual", "CT": "budget"}
	for code, m := range methods {
		if got := cell(t, r.body, row(code), "method"); got != m {
			t.Errorf("%s method = %s, want %s", code, got, m)
		}
	}
	if !strings.Contains(r.body, "Rates locked with the contractor") {
		t.Error("the override note must show on the report")
	}

	// Drill-down: steel shows the rate drift that causes the overrun.
	r = get(t, owner, p+"/cost-report/"+heads["SS"])
	mustCode(t, r, 200, "superstructure detail")
	steel := `data-testid="item-row" data-code="SS-02"`
	for f, v := range map[string]string{"unit-cost": "₹78,000.00", "drift": "+8.3% vs budget rate", "item-etc": "₹42,12,000.00",
		"item-eac": "₹93,60,000.00", "item-vac": "-₹7,20,000.00"} {
		if got := cell(t, r.body, steel, f); got != v {
			t.Errorf("SS-02 %s = %s, want %s", f, got, v)
		}
	}

	// Clearing the override brings back the calculated forecast.
	mustCode(t, postHX(t, owner, p+"/cost-report/"+heads["PL"]+"/forecast/clear", nil), 200, "clear override")
	r = get(t, owner, p+"/cost-report")
	if got := cell(t, r.body, row("PL"), "etc"); got != "₹36,20,000.00" {
		t.Errorf("PL ETC after clearing = %s", got)
	}
	r = get(t, owner, p+"/audit")
	for _, s := range []string{`data-entity="forecast"`, `data-entity="cost entry"`, `data-entity="commitment"`, `data-entity="vendor"`} {
		if !strings.Contains(r.body, s) {
			t.Errorf("audit log has no %s", s)
		}
	}
}

// postEntryWithFile posts a cost entry as a multipart form with a bill copy.
func postEntryWithFile(t *testing.T, c *http.Client, path string, form url.Values, name string, data []byte) resp {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, vs := range form {
		for _, v := range vs {
			_ = mw.WriteField(k, v)
		}
	}
	fw, _ := mw.CreateFormFile("attachment", name)
	_, _ = fw.Write(data)
	_ = mw.Close()
	req, _ := http.NewRequest(http.MethodPost, fx.srv.URL+path, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("HX-Request", "true")
	return do(t, c, req)
}

// A minimal JPEG header is enough for content sniffing.
var jpeg = append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00}, bytes.Repeat([]byte{0}, 600)...)

// TestSupervisorRecordsCosts: a supervisor enters a bill with a photo and a
// measurement from site; repeats do not duplicate; the money view and
// corrections stay with managers.
func TestSupervisorRecordsCosts(t *testing.T) {
	owner, sup := login(t, "owner"), login(t, "supervisor")
	p := "/projects/" + fx.project.ID.String()
	code := "S" + strings.ToUpper(uuid.NewString()[:5])
	heads := addHeads(t, owner, p, code)
	r := postHX(t, owner, p+"/boq", item(heads[code], code+"-1", "cum", "100", "1000"))
	mustCode(t, r, 200, "BOQ item")
	itemID := idIn(t, r.body, "data-code", code+"-1", "boq")

	// A bill with a photo, sent twice (double tap): one entry.
	form := entry("bill", "ref_no", code+"/1", "item_id", itemID, "taxable", "12,500")
	r = postEntryWithFile(t, sup, p+"/costs", form, "bill.jpg", jpeg)
	mustCode(t, r, 200, "supervisor bill")
	mustCode(t, postEntryWithFile(t, sup, p+"/costs", form, "bill.jpg", jpeg), 200, "repeat")
	r = get(t, sup, p+"/costs")
	if n := strings.Count(r.body, `data-ref="`+code+`/1"`); n != 1 {
		t.Fatalf("bill listed %d times, want 1", n)
	}
	link := regexp.MustCompile(`href="(/projects/[^"]+/attachments/[0-9a-f-]{36})"`).FindStringSubmatch(r.body)
	if link == nil {
		t.Fatal("no attachment link")
	}
	req, _ := http.NewRequest(http.MethodGet, fx.srv.URL+link[1], nil)
	res, err := sup.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/jpeg" || res.Header.Get("Content-Security-Policy") != "sandbox" {
		t.Fatalf("attachment = %d %q %q", res.StatusCode, res.Header.Get("Content-Type"), res.Header.Get("Content-Security-Policy"))
	}
	other := strings.Replace(link[1], fx.project.ID.String(), fx.otherProj.ID.String(), 1)
	mustCode(t, get(t, owner, other), 404, "attachment through another project")
	mustCode(t, get(t, login(t, "outsider"), link[1]), 403, "attachment for a non-member")

	r = postEntryWithFile(t, sup, p+"/costs", entry("bill", "item_id", itemID, "taxable", "100"), "x.html", []byte("<html><script>alert(1)</script>"))
	mustCode(t, r, http.StatusUnprocessableEntity, "HTML upload")
	if !strings.Contains(r.body, `data-testid="error-attachment"`) {
		t.Error("no attachment error shown")
	}

	// A measurement, sent twice: counted once.
	m := measure(itemID, "12.5")
	mustCode(t, postHX(t, sup, p+"/progress", m), 200, "measure")
	mustCode(t, postHX(t, sup, p+"/progress", m), 200, "repeat measure")
	r = get(t, sup, p+"/progress")
	if got := cell(t, r.body, `data-testid="done-row" data-code="`+code+`-1"`, "done"); got != "12.5" {
		t.Errorf("done = %s, want 12.5", got)
	}

	// Managers only.
	mustCode(t, get(t, sup, p+"/cost-report"), 403, "supervisor cost report")
	mustCode(t, get(t, sup, p+"/commitments"), 403, "supervisor commitments")
	mustCode(t, postHX(t, sup, p+"/vendors", vendorForm("X "+code, "supplier")), 403, "supervisor vendor")
	entryID := idIn(t, get(t, owner, p+"/costs").body, `data-ref`, code+"/1", "costs")
	mustCode(t, postHX(t, sup, p+"/costs/"+entryID+"/delete", nil), 403, "supervisor delete")
	mustCode(t, postHX(t, owner, p+"/costs/"+entryID+"/delete", nil), 200, "owner delete")
	mustCode(t, get(t, owner, link[1]), 404, "attachment of a deleted entry")
}

func TestCostEntryRefusals(t *testing.T) {
	owner := login(t, "owner")
	p := createProject(t, owner)
	heads := addHeads(t, owner, p, "A", "B")
	r := postHX(t, owner, p+"/cost-heads", headForm(heads["A"], "A1", "Sub A1"))
	mustCode(t, r, 200, "sub-head")
	r = postHX(t, owner, p+"/boq", item(heads["B"], "B-1", "nos", "10", "100"))
	itemB := idIn(t, r.body, "data-code", "B-1", "boq")
	code := strings.ToUpper(uuid.NewString()[:6])
	mustCode(t, postHX(t, owner, p+"/vendors", vendorForm("Ref "+code, "contractor")), 200, "vendor")
	mustCode(t, postHX(t, owner, p+"/vendors", vendorForm("Ref "+code, "contractor")), 422, "duplicate vendor")
	r = postHX(t, owner, p+"/vendors", url.Values{"name": {"GST " + code}, "type": {"supplier"}, "gstin": {"06AABCJ1234K1Z5"}, "pan": {"ABCDE1234F"}})
	mustCode(t, r, 422, "PAN not matching the GSTIN")
	vendor := optionID(t, get(t, owner, p+"/commitments").body, "Ref "+code)
	r = postHX(t, owner, p+"/commitments", commitment("work_order", "WO-1", vendor, heads["A"], "", "1000"))
	mustCode(t, r, 422, "commitment on a head with sub-heads")
	r = postHX(t, owner, p+"/commitments", commitment("work_order", "WO-1", vendor, heads["B"], "", "1000"))
	mustCode(t, r, 200, "commitment")
	order := idIn(t, r.body, "data-ref", "WO-1", "commitments")
	mustCode(t, postHX(t, owner, p+"/commitments", commitment("po", "WO-1", vendor, heads["B"], "", "5")), 422, "duplicate order number")

	for name, tc := range map[string]struct {
		form  url.Values
		field string
	}{
		"RA bill without its number":    {entry("ra_bill", "head_id", heads["B"], "taxable", "100"), "ra_no"},
		"RA number on a plain bill":     {entry("bill", "head_id", heads["B"], "taxable", "100", "ra_no", "2"), "ra_no"},
		"head with sub-heads":           {entry("bill", "head_id", heads["A"], "taxable", "100"), "head_id"},
		"item on another head":          {entry("bill", "head_id", heads["A"], "item_id", itemB, "taxable", "100"), "head_id"},
		"order on another head":         {entry("bill", "commitment_id", order, "head_id", heads["A"], "taxable", "100"), "head_id"},
		"credit note with TDS":          {entry("bill", "head_id", heads["B"], "taxable", "-100", "tds_rate", "2"), "taxable"},
		"paid more than payable":        {entry("bill", "head_id", heads["B"], "taxable", "100", "gst_rate", "0", "paid", "101"), "paid"},
		"future date":                   {entry("bill", "head_id", heads["B"], "taxable", "100", "entry_date", "2099-01-01"), "entry_date"},
		"GST over 100%":                 {entry("bill", "head_id", heads["B"], "taxable", "100", "gst_rate", "101"), "gst_rate"},
		"three decimals in the taxable": {entry("bill", "head_id", heads["B"], "taxable", "1.005"), "taxable"},
	} {
		r = postHX(t, owner, p+"/costs", tc.form)
		if r.code != http.StatusUnprocessableEntity || !strings.Contains(r.body, `data-testid="error-`+tc.field+`"`) {
			t.Errorf("%s: status %d, want 422 with an error on %s", name, r.code, tc.field)
		}
	}
	// A credit note reduces actual cost.
	mustCode(t, postHX(t, owner, p+"/costs", entry("bill", "head_id", heads["B"], "taxable", "-50", "gst_rate", "0")), 200, "credit note")

	mustCode(t, postHX(t, owner, p+"/commitments/"+order+"/cancel", nil), 200, "cancel order")
	r = postHX(t, owner, p+"/costs", entry("bill", "commitment_id", order, "taxable", "100"))
	mustCode(t, r, 422, "bill against a cancelled order")
	mustCode(t, postHX(t, owner, p+"/progress", measure(itemB, "0")), 422, "zero measurement")
}
