package web_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func attendanceForm(area, trade, item, date, count string) url.Values {
	return url.Values{"client_uuid": {uuid.NewString()}, "area_id": {area}, "trade_id": {trade}, "item_id": {item},
		"work_date": {date}, "headcount": {count}}
}

// TestFloor3MasonryPlannedVsActual is Week 5's "done when": Floor-3 masonry
// shows planned vs actual man-days and ₹, and re-submitting the same
// attendance form does not duplicate it.
//
// Hand calculation (norms: mason 0.70, beldar 1.10 man-days per cum):
//   - Floor 3 has 130 of the item's 650 cum: mason 91, beldar 143 planned.
//   - Planned ₹ at today's rates: mason 91 × 1,050 = 95,550; beldar 143 × 750 = 1,07,250.
//   - 100 cum done (76.9%), so the plan for the work done is mason 70, beldar 110.
//   - Actual: mason 40 + 43 = 83 (+18.6%), beldar 65 + 65 = 130 (+18.2%).
//   - Actual ₹ at each day's rate: mason 40 × 1,000 + 43 × 1,050 = 85,150;
//     beldar 130 × 750 = 97,500.
func TestFloor3MasonryPlannedVsActual(t *testing.T) {
	owner := login(t, "owner")
	p := createProject(t, owner)
	act := "BRK" + strings.ToUpper(uuid.NewString()[:5])
	for _, f := range []string{"Floor 1", "Floor 2", "Floor 3", "Floor 4"} {
		mustCode(t, postHX(t, owner, p+"/areas", url.Values{"name": {f}}), 200, "area "+f)
	}
	heads := addHeads(t, owner, p, "MS")
	r := postHX(t, owner, p+"/boq", item(heads["MS"], "MS-01", "cum", "650", "7000"))
	mustCode(t, r, 200, "BOQ item")
	itemID := idIn(t, r.body, "data-code", "MS-01", "boq")

	mustCode(t, postHX(t, owner, p+"/labour/setup/defaults", nil), 200, "load default trades and norms")
	mustCode(t, postHX(t, owner, p+"/labour/setup/defaults", nil), 200, "loading twice is harmless")
	r = get(t, owner, p+"/labour/setup")
	mason, beldar := optionID(t, r.body, "Mason"), optionID(t, r.body, "Beldar")
	// A norm of this run's own, so other runs editing org norms cannot interfere.
	for trade, per := range map[string]string{mason: "0.70", beldar: "1.10"} {
		mustCode(t, postHX(t, owner, p+"/labour/setup/norms", url.Values{"activity": {act}, "description": {"Brickwork in CM 1:6"},
			"unit": {"cum"}, "trade_id": {trade}, "per_unit": {per}, "source": {"Test constant"}}), 200, "norm")
	}
	r = postHX(t, owner, p+"/labour/setup/norms", url.Values{"activity": {act}, "description": {"x"}, "unit": {"sqm"},
		"trade_id": {optionID(t, r.body, "Painter")}, "per_unit": {"1"}, "source": {"x"}})
	mustCode(t, r, http.StatusUnprocessableEntity, "a different unit within one activity")

	for _, w := range []url.Values{
		{"trade_id": {mason}, "daily": {"1,000"}, "effective_from": {"2026-04-01"}},
		{"trade_id": {mason}, "daily": {"1,050"}, "effective_from": {"2026-10-01"}},
		{"trade_id": {beldar}, "daily": {"750"}, "effective_from": {"2026-04-01"}},
	} {
		mustCode(t, postHX(t, owner, p+"/labour/setup/wages", w), 200, "wage")
	}
	mustCode(t, postHX(t, owner, p+"/labour/setup/wages", url.Values{"trade_id": {beldar}, "daily": {"800"}, "effective_from": {"2026-04-01"}}),
		http.StatusUnprocessableEntity, "two rates starting the same day")

	mustCode(t, postHX(t, owner, p+"/labour/setup/items/"+itemID+"/activity", url.Values{"activity": {act}}), 200, "set activity")
	r = getHX(t, owner, p+"/labour/setup?split="+itemID)
	mustCode(t, r, 200, "split form")
	areas := map[string]string{}
	for _, f := range []string{"Floor 1", "Floor 2", "Floor 3", "Floor 4"} {
		areas[f] = optionID(t, get(t, owner, p+"/attendance").body, f)
	}
	split := url.Values{"area_" + areas["Floor 3"]: {"130"}, "area_" + areas["Floor 4"]: {"120"}}
	mustCode(t, postHX(t, owner, p+"/labour/setup/items/"+itemID+"/areas", url.Values{"area_" + areas["Floor 1"]: {"700"}}),
		http.StatusUnprocessableEntity, "split larger than the BOQ quantity")
	mustCode(t, postHX(t, owner, p+"/labour/setup/items/"+itemID+"/areas", split), 200, "split by area")

	r = getHX(t, owner, p+"/labour/setup")
	if !strings.Contains(r.body, `data-testid="no-plan"`) {
		t.Fatal("no plan expected before generating")
	}
	r = postHX(t, owner, p+"/labour/setup/plan", nil)
	mustCode(t, r, 200, "generate plan")
	if !strings.Contains(r.body, "6 lines") || strings.Contains(r.body, `data-testid="plan-stale"`) {
		t.Fatalf("plan: want 6 lines, not stale\n%s", r.body)
	}

	// Site data: 100 cum done on Floor 3; attendance on two days around the wage change.
	m := measure(itemID, "100")
	m.Set("area_id", areas["Floor 3"])
	mustCode(t, postHX(t, owner, p+"/progress", m), 200, "measure Floor 3")
	f3 := areas["Floor 3"]
	repeat := attendanceForm(f3, mason, itemID, "2026-09-29", "40")
	for _, a := range []url.Values{
		repeat,
		attendanceForm(f3, mason, itemID, "2026-10-01", "43"),
		attendanceForm(f3, beldar, itemID, "2026-09-29", "65"),
		attendanceForm(f3, beldar, itemID, "2026-10-01", "65"),
		attendanceForm(f3, beldar, "", "2026-10-01", "5"),
		repeat, // the same form sent again
	} {
		r = postHX(t, owner, p+"/attendance", a)
		mustCode(t, r, 200, "attendance")
	}
	if n := strings.Count(get(t, owner, p+"/attendance").body, `data-testid="attendance-row"`); n != 5 {
		t.Fatalf("attendance rows = %d, want 5 (a repeated form must not duplicate)", n)
	}
	for name, a := range map[string]url.Values{
		"zero workers":     attendanceForm(f3, mason, itemID, "2026-10-02", "0"),
		"no area":          attendanceForm("", mason, itemID, "2026-10-02", "3"),
		"future date":      attendanceForm(f3, mason, itemID, "2099-01-01", "3"),
		"area of another":  attendanceForm(uuid.NewString(), mason, itemID, "2026-10-02", "3"),
		"too many workers": attendanceForm(f3, mason, itemID, "2026-10-02", "2001"),
	} {
		if r := postHX(t, owner, p+"/attendance", a); r.code != http.StatusUnprocessableEntity {
			t.Errorf("%s: status %d, want 422", name, r.code)
		}
	}

	r = get(t, owner, p+"/labour")
	mustCode(t, r, 200, "labour page")
	key := func(item, trade string) string {
		return `data-testid="labour-row" data-key="Floor 3|` + item + `|` + trade + `"`
	}
	ms := "MS-01 Item MS-01"
	for k, want := range map[string]map[string]string{
		key(ms, "Mason"): {"planned": "91", "earned": "70", "actual": "83", "over": "+18.6%",
			"planned-cost": "₹95,550.00", "earned-cost": "₹73,500.00", "actual-cost": "₹85,150.00"},
		key(ms, "Beldar"): {"planned": "143", "earned": "110", "actual": "130", "over": "+18.2%",
			"planned-cost": "₹1,07,250.00", "earned-cost": "₹82,500.00", "actual-cost": "₹97,500.00"},
		key("General (no BOQ item)", "Beldar"): {"actual": "5", "over": "—", "actual-cost": "₹3,750.00"},
		`data-testid="labour-area-total" data-key="Floor 3"`: {"planned": "234", "earned": "180", "actual": "218", "over": "+21.1%",
			"planned-cost": "₹2,02,800.00", "earned-cost": "₹1,56,000.00", "actual-cost": "₹1,86,400.00"},
	} {
		for field, v := range want {
			if got := cell(t, r.body, k, field); got != v {
				t.Errorf("%s %s = %s, want %s", k, field, got, v)
			}
		}
	}
	if !strings.Contains(r.body, `data-key="Floor 4|`+ms+`|Mason"`) || !strings.Contains(r.body, `data-key="Area not set|`+ms+`|Mason"`) {
		t.Error("Floor 4 and the unsplit quantity must show as planned")
	}

	// Both lines are over the plan by more than 10%: labour-overrun alerts
	// (rule 5), as warnings.
	alerts := get(t, owner, p+"/alerts").body
	for _, want := range []string{
		"Floor 3 · MS-01 · Mason: 83 man-days against 70 planned for the work done (+18.6%)",
		"Floor 3 · MS-01 · Beldar: 130 man-days against 110 planned for the work done (+18.2%)",
	} {
		if !strings.Contains(alerts, want) {
			t.Errorf("alert %q missing", want)
		}
	}

	// Changing an input makes the plan stale until it is generated again.
	mustCode(t, postHX(t, owner, p+"/labour/setup/wages", url.Values{"trade_id": {beldar}, "daily": {"760"}, "effective_from": {"2026-11-01"}}), 200, "new beldar rate")
	r = get(t, owner, p+"/labour")
	if !strings.Contains(r.body, `data-testid="plan-stale"`) {
		t.Error("the plan must show as out of date after a wage change")
	}
	if got := cell(t, r.body, key(ms, "Beldar"), "actual-cost"); got != "₹97,500.00" {
		t.Errorf("a new rate must not reprice earlier days: beldar actual = %s", got)
	}
}

// TestLabourAccess: a supervisor records attendance and sees man-days, but
// not money or the setup.
func TestLabourAccess(t *testing.T) {
	owner, sup := login(t, "owner"), login(t, "supervisor")
	p := "/projects/" + fx.project.ID.String()
	area := "Zone " + strings.ToUpper(uuid.NewString()[:5])
	mustCode(t, postHX(t, owner, p+"/areas", url.Values{"name": {area}}), 200, "area")
	mustCode(t, postHX(t, owner, p+"/labour/setup/defaults", nil), 200, "defaults")
	r := get(t, sup, p+"/attendance")
	mustCode(t, r, 200, "supervisor attendance page")
	if !strings.Contains(r.body, "राजमिस्त्री") {
		t.Error("trades must show their Hindi names on the attendance form")
	}
	mustCode(t, postHX(t, sup, p+"/attendance", attendanceForm(optionID(t, r.body, area), optionID(t, r.body, "Mason"), "", "2026-11-02", "4")), 200, "supervisor attendance")
	r = get(t, sup, p+"/labour")
	mustCode(t, r, 200, "supervisor labour page")
	if strings.Contains(r.body, "Planned ₹") || strings.Contains(r.body, "/labour/setup") {
		t.Error("a supervisor must not see labour money or the setup link")
	}
	mustCode(t, get(t, sup, p+"/labour/setup"), 403, "supervisor labour setup")
	mustCode(t, postHX(t, sup, p+"/labour/setup/plan", nil), 403, "supervisor generate plan")
	id := idIn(t, get(t, owner, p+"/attendance").body, `data-testid`, "attendance-row", "attendance")
	mustCode(t, postHX(t, sup, p+"/attendance/"+id+"/delete", nil), 403, "supervisor delete")
}
