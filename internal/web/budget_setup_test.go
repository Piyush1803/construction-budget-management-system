package web_test

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// postHX posts a form the way HTMX does.
func postHX(t *testing.T, c *http.Client, path string, form url.Values) resp {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, fx.srv.URL+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	return do(t, c, req)
}

func getHX(t *testing.T, c *http.Client, path string) resp {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, fx.srv.URL+path, nil)
	req.Header.Set("HX-Request", "true")
	return do(t, c, req)
}

// idIn finds the uuid in the first link under the row marked attr="value".
func idIn(t *testing.T, body, attr, value, segment string) string {
	t.Helper()
	re := regexp.MustCompile(`(?s)` + attr + `="` + regexp.QuoteMeta(value) + `".*?/` + segment + `/([0-9a-f-]{36})`)
	m := re.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no %s id for %s=%q in body", segment, attr, value)
	}
	return m[1]
}

func headForm(parent, code, name string) url.Values {
	return url.Values{"parent_id": {parent}, "code": {code}, "name": {name},
		"warn_pct": {"80"}, "high_pct": {"95"}, "tolerance_pct": {"2"}}
}

func boqForm(head, code, qty, rate string) url.Values {
	return url.Values{"cost_head_id": {head}, "code": {code}, "description": {"RCC M25 in columns"},
		"unit": {"cum"}, "qty": {qty}, "rate": {rate}}
}

func mustCode(t *testing.T, r resp, want int, what string) {
	t.Helper()
	if r.code != want {
		t.Fatalf("%s = %d, want %d\n%s", what, r.code, want, r.body)
	}
}

// createProject creates a project as c's user and returns its path.
func createProject(t *testing.T, c *http.Client) string {
	t.Helper()
	code := "W2" + strings.ToUpper(uuid.NewString()[:6])
	r := post(t, c, "/projects/new", url.Values{
		"code": {code}, "name": {"Week2 " + code}, "location": {"Sohna Road"},
		"start_date": {"2026-04-01"}, "end_date": {"2028-03-31"}, "budget_basis": {"gst_inclusive"},
	})
	mustCode(t, r, http.StatusSeeOther, "create project")
	if !strings.HasPrefix(r.location, "/projects/") {
		t.Fatalf("create project redirected to %q", r.location)
	}
	return r.location
}

// TestOwnerSetsUpBudget is Week 2's "done when": an owner creates a project
// with nested cost heads and BOQ items, and the audit log records it.
func TestOwnerSetsUpBudget(t *testing.T) {
	c := login(t, "owner")
	p := createProject(t, c)

	r := get(t, c, p)
	mustCode(t, r, http.StatusOK, "project overview")
	if !strings.Contains(r.body, "Your role") || !strings.Contains(r.body, "Owner") {
		t.Fatal("creator must be the project's owner")
	}

	// Two top-level heads and a sub-head.
	mustCode(t, postHX(t, c, p+"/cost-heads", headForm("", "civ", "Civil works")), 200, "add CIV")
	r = postHX(t, c, p+"/cost-heads", headForm("", "FIN", "Finishing"))
	mustCode(t, r, 200, "add FIN")
	if strings.Contains(r.body, "<html") || !strings.HasPrefix(strings.TrimSpace(r.body), `<section id="cost-heads"`) {
		t.Fatal("an HTMX request must get the section alone")
	}
	civ := idIn(t, r.body, "data-code", "CIV", "cost-heads")
	fin := idIn(t, r.body, "data-code", "FIN", "cost-heads")
	r = postHX(t, c, p+"/cost-heads", headForm(civ, "RCC", "Reinforced concrete"))
	mustCode(t, r, 200, "add sub-head RCC")
	rcc := idIn(t, r.body, "data-code", "RCC", "cost-heads")
	if !(strings.Index(r.body, `data-code="CIV"`) < strings.Index(r.body, `data-code="RCC"`) &&
		strings.Index(r.body, `data-code="RCC"`) < strings.Index(r.body, `data-code="FIN"`)) {
		t.Fatal("sub-head must be listed under its parent")
	}

	// Reorder: FIN moves above CIV (and CIV's sub-head goes with it).
	r = postHX(t, c, p+"/cost-heads/"+fin+"/move", url.Values{"dir": {"up"}})
	mustCode(t, r, 200, "move FIN up")
	if strings.Index(r.body, `data-code="FIN"`) > strings.Index(r.body, `data-code="CIV"`) {
		t.Fatal("FIN should now be above CIV")
	}

	// Inline edit: the edit form opens in place, then saves thresholds.
	r = getHX(t, c, p+"/cost-heads?edit="+civ)
	mustCode(t, r, 200, "open inline edit")
	if !strings.Contains(r.body, `data-testid="cost-head-edit"`) {
		t.Fatal("edit form not shown")
	}
	form := headForm("", "CIV", "Civil and structure")
	form.Set("warn_pct", "70")
	form.Set("high_pct", "90")
	form.Set("is_contingency", "")
	r = postHX(t, c, p+"/cost-heads/"+civ, form)
	mustCode(t, r, 200, "save CIV")
	if !strings.Contains(r.body, "Civil and structure") || !strings.Contains(r.body, "Warn 70% · High 90%") {
		t.Fatal("edited name and thresholds not shown")
	}

	// BOQ: 12.5 cum x Rs 6,500.50 = Rs 81,256.25.
	r = postHX(t, c, p+"/boq", boqForm(rcc, "2.1", "12.5", "6,500.50"))
	mustCode(t, r, 200, "add BOQ item")
	if !strings.Contains(r.body, "₹81,256.25") {
		t.Fatalf("BOQ amount not computed as qty x rate")
	}
	item := idIn(t, r.body, "data-code", "2.1", "boq")
	r = postHX(t, c, p+"/boq/"+item, boqForm(rcc, "2.1", "10", "6500"))
	mustCode(t, r, 200, "edit BOQ item")
	if !strings.Contains(r.body, "₹65,000.00") {
		t.Fatal("edited BOQ amount wrong")
	}
	// The sub-head's BOQ rolls up into its parent.
	r = get(t, c, p+"/cost-heads")
	if strings.Count(r.body, "BOQ ₹65,000.00") != 2 {
		t.Fatal("RCC and its parent CIV should both show the BOQ total")
	}

	// A head with BOQ items cannot be deleted.
	r = postHX(t, c, p+"/cost-heads/"+rcc+"/delete", nil)
	mustCode(t, r, http.StatusConflict, "delete head in use")
	if !strings.Contains(r.body, `data-testid="section-error"`) {
		t.Fatal("delete refusal not explained")
	}
	mustCode(t, postHX(t, c, p+"/boq/"+item+"/delete", nil), 200, "delete BOQ item")
	mustCode(t, postHX(t, c, p+"/cost-heads/"+rcc+"/delete", nil), 200, "delete RCC")

	// Overview counts.
	r = get(t, c, p)
	if !strings.Contains(r.body, "Cost heads") {
		t.Fatal("overview lacks stats")
	}

	// The audit log has every change, with who made it.
	r = get(t, c, p+"/audit")
	mustCode(t, r, 200, "audit page")
	for _, want := range []string{
		`data-entity="project" data-action="created"`,
		`data-entity="cost head" data-action="created"`,
		`data-entity="cost head" data-action="changed"`,
		`data-entity="cost head" data-action="deleted"`,
		`data-entity="boq item" data-action="created"`,
		`data-entity="boq item" data-action="changed"`,
		`data-entity="boq item" data-action="deleted"`,
		"warn pct: 80 → 70",
		"moved up",
		"Test owner",
	} {
		if !strings.Contains(r.body, want) {
			t.Errorf("audit log lacks %q", want)
		}
	}
	if n := strings.Count(r.body, `data-testid="audit-row"`); n != 10 {
		t.Errorf("audit rows = %d, want 10", n)
	}
}

func TestPlainFormPostRedirects(t *testing.T) {
	c := login(t, "owner")
	p := createProject(t, c)
	r := post(t, c, p+"/cost-heads", headForm("", "CIV", "Civil"))
	if r.code != http.StatusSeeOther || r.location != p+"/cost-heads" {
		t.Fatalf("plain POST = %d %q, want 303 to the page", r.code, r.location)
	}
	r = post(t, c, p+"/cost-heads", headForm("", "", ""))
	if r.code != http.StatusUnprocessableEntity || !strings.Contains(r.body, "<html") {
		t.Fatalf("plain invalid POST = %d, want 422 full page", r.code)
	}
}

func TestBudgetSetupPermissions(t *testing.T) {
	p := "/projects/" + fx.project.ID.String()
	for _, path := range []string{"/cost-heads", "/boq", "/areas"} {
		r := get(t, login(t, "supervisor"), p+path)
		mustCode(t, r, 200, "supervisor reads "+path)
		if strings.Contains(r.body, `hx-post`) {
			t.Errorf("supervisor sees edit controls on %s", path)
		}
		mustCode(t, get(t, login(t, "outsider"), p+path), 403, "outsider reads "+path)
	}
	for _, who := range []string{"supervisor", "outsider"} {
		c := login(t, who)
		for _, path := range []string{"/cost-heads", "/boq", "/areas", "/cost-heads/" + uuid.NewString() + "/delete"} {
			mustCode(t, postHX(t, c, p+path, headForm("", "X", "X")), 403, who+" posts "+path)
		}
		for _, path := range []string{"/settings", "/audit"} {
			mustCode(t, get(t, c, p+path), 403, who+" opens "+path)
		}
	}
	r := postHX(t, login(t, "pm"), p+"/cost-heads", headForm("", "PM"+strings.ToUpper(uuid.NewString()[:4]), "Added by PM"))
	mustCode(t, r, 200, "pm adds a cost head")
}

// TestIdsFromAnotherProjectAreRefused: an owner of two projects cannot use
// one project's URL to change or link the other project's rows.
func TestIdsFromAnotherProjectAreRefused(t *testing.T) {
	c := login(t, "owner")
	p := "/projects/" + fx.project.ID.String()
	other := "/projects/" + fx.otherProj.ID.String()
	code := "X" + strings.ToUpper(uuid.NewString()[:6])
	r := postHX(t, c, other+"/cost-heads", headForm("", code, "Other project head"))
	mustCode(t, r, 200, "add head in other project")
	otherHead := idIn(t, r.body, "data-code", code, "cost-heads")

	r = postHX(t, c, p+"/cost-heads/"+otherHead, headForm("", code, "Hijacked"))
	mustCode(t, r, http.StatusUnprocessableEntity, "update other project's head via this project")
	mustCode(t, postHX(t, c, p+"/cost-heads/"+otherHead+"/delete", nil), http.StatusConflict, "delete via wrong project")
	r = postHX(t, c, p+"/cost-heads", headForm(otherHead, "SUB"+code, "Sub of foreign head"))
	mustCode(t, r, http.StatusUnprocessableEntity, "sub-head under other project's head")
	r = postHX(t, c, p+"/boq", boqForm(otherHead, "B"+code, "1", "100"))
	mustCode(t, r, http.StatusUnprocessableEntity, "BOQ item on other project's head")
	if !strings.Contains(r.body, `data-testid="error-cost_head_id"`) {
		t.Fatal("BOQ refusal should point at the cost head")
	}
	if r := get(t, c, other+"/cost-heads"); strings.Contains(r.body, "Hijacked") {
		t.Fatal("other project's head was changed")
	}
}

func TestCostHeadValidation(t *testing.T) {
	c := login(t, "owner")
	p := createProject(t, c)
	r := postHX(t, c, p+"/cost-heads", headForm("", "CIV", "Civil"))
	civ := idIn(t, r.body, "data-code", "CIV", "cost-heads")
	r = postHX(t, c, p+"/cost-heads", headForm(civ, "RCC", "RCC"))
	rcc := idIn(t, r.body, "data-code", "RCC", "cost-heads")

	bad := headForm("", "ABC", "Bad thresholds")
	bad.Set("warn_pct", "96")
	tests := []struct {
		name  string
		form  url.Values
		field string
	}{
		{"warn above high", bad, "error-warn_pct"},
		{"duplicate code", headForm("", "civ", "Again"), "error-code"},
		{"third level", headForm(rcc, "DEEP", "Too deep"), "form-error"},
		{"empty name", headForm("", "EMP", ""), "error-name"},
		{"bad parent", headForm("nope", "BP", "Bad parent"), "error-parent_id"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := postHX(t, c, p+"/cost-heads", tt.form)
			mustCode(t, r, http.StatusUnprocessableEntity, tt.name)
			if !strings.Contains(r.body, `data-testid="`+tt.field+`"`) {
				t.Fatalf("missing %s", tt.field)
			}
		})
	}

	for name, f := range map[string]url.Values{
		"negative qty":  boqForm(rcc, "1", "-1", "10"),
		"4 decimals":    boqForm(rcc, "1", "1.2345", "10"),
		"negative rate": boqForm(rcc, "1", "1", "-10"),
		"no head":       boqForm("", "1", "1", "10"),
	} {
		if r := postHX(t, c, p+"/boq", f); r.code != http.StatusUnprocessableEntity {
			t.Errorf("BOQ %s = %d, want 422", name, r.code)
		}
	}
}

func TestAreasTree(t *testing.T) {
	c := login(t, "owner")
	p := createProject(t, c)
	add := func(parent, name string, want int) string {
		t.Helper()
		r := postHX(t, c, p+"/areas", url.Values{"parent_id": {parent}, "name": {name}})
		mustCode(t, r, want, "add area "+name)
		if want != 200 {
			return ""
		}
		return idIn(t, r.body, "data-name", name, "areas")
	}
	tower := add("", "Tower A", 200)
	add("", "Tower B", 200)
	floor := add(tower, "Floor 1", 200)
	zone := add(floor, "Zone East", 200)
	add(zone, "Too deep", http.StatusUnprocessableEntity)

	r := postHX(t, c, p+"/areas/"+tower+"/delete", nil)
	mustCode(t, r, http.StatusConflict, "delete area with children")

	r = postHX(t, c, p+"/areas/"+tower, url.Values{"name": {"Tower A (Wing 1)"}})
	mustCode(t, r, 200, "rename")
	if !strings.Contains(r.body, "Tower A (Wing 1)") {
		t.Fatal("rename not shown")
	}
	tb := idIn(t, r.body, "data-name", "Tower B", "areas")
	r = postHX(t, c, p+"/areas/"+tb+"/move", url.Values{"dir": {"up"}})
	mustCode(t, r, 200, "move Tower B up")
	if strings.Index(r.body, "Tower B") > strings.Index(r.body, "Tower A (Wing 1)") {
		t.Fatal("Tower B should be first")
	}
	// The area can be put on a BOQ item.
	r = postHX(t, c, p+"/cost-heads", headForm("", "CIV", "Civil"))
	civ := idIn(t, r.body, "data-code", "CIV", "cost-heads")
	f := boqForm(civ, "1.1", "3", "100")
	f.Set("area_id", zone)
	r = postHX(t, c, p+"/boq", f)
	mustCode(t, r, 200, "BOQ item with area")
	if !strings.Contains(r.body, "Zone East") {
		t.Fatal("BOQ item should show its area")
	}
	mustCode(t, postHX(t, c, p+"/areas/"+zone+"/delete", nil), http.StatusConflict, "delete area used by BOQ")
}

func TestProjectSettings(t *testing.T) {
	c := login(t, "owner")
	p := createProject(t, c)
	r := get(t, c, p+"/settings")
	mustCode(t, r, 200, "settings form")
	r = post(t, c, p+"/settings", url.Values{
		"code": {"Z" + strings.ToUpper(uuid.NewString()[:6])}, "name": {"Renamed project"}, "location": {"Gurugram"},
		"start_date": {"2026-04-01"}, "end_date": {"2026-03-01"}, "budget_basis": {"gst_exclusive"}, "status": {"on_hold"},
	})
	mustCode(t, r, http.StatusUnprocessableEntity, "finish before start")
	r = post(t, c, p+"/settings", url.Values{
		"code": {"Z" + strings.ToUpper(uuid.NewString()[:6])}, "name": {"Renamed project"}, "location": {"Gurugram"},
		"budget_basis": {"gst_exclusive"}, "status": {"on_hold"},
	})
	mustCode(t, r, http.StatusSeeOther, "save settings")
	r = get(t, c, p)
	if !strings.Contains(r.body, "Renamed project") || !strings.Contains(r.body, "Excluding GST") || !strings.Contains(r.body, "On hold") {
		t.Fatal("settings not saved")
	}
	dup := url.Values{"code": {"D" + strings.ToUpper(uuid.NewString()[:6])}, "name": {"Dup"}, "budget_basis": {"gst_inclusive"}}
	mustCode(t, post(t, c, "/projects/new", dup), http.StatusSeeOther, "first project with code")
	dup.Set("code", strings.ToLower(dup.Get("code")))
	r = post(t, c, "/projects/new", dup)
	mustCode(t, r, http.StatusUnprocessableEntity, "duplicate project code")
	if !strings.Contains(r.body, "Another project already uses this code.") {
		t.Fatal("duplicate code not explained")
	}
}
