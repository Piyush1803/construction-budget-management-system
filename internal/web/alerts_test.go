package web_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/piyush1803/construction-budget-management-system/internal/notify"
)

// emailsAbout returns the alert emails whose body names the project.
func emailsAbout(project string) []notify.Message {
	var out []notify.Message
	for _, m := range fx.mail.Sent() {
		if strings.Contains(m.Body, project) {
			out = append(out, m)
		}
	}
	return out
}

type alertCard struct{ id, status, level, title string }

func alertCards(t *testing.T, body string) []alertCard {
	t.Helper()
	var out []alertCard
	for _, part := range strings.Split(body, `data-testid="alert" `)[1:] {
		attr := func(name string) string {
			_, v, _ := strings.Cut(part, name+`="`)
			v, _, _ = strings.Cut(v, `"`)
			return v
		}
		_, title, _ := strings.Cut(part, `data-testid="alert-title">`)
		title, _, _ = strings.Cut(title, "<")
		out = append(out, alertCard{attr("data-id"), attr("data-status"), attr("data-level"), title})
	}
	return out
}

// TestSteelRateForecastAlert is Week 6's "done when": raising the steel bill
// rate opens exactly one forecast-overrun alert and sends one email; lowering
// it resolves the alert; running the job again sends nothing new.
//
// Steel: 120 MT at ₹72,000 = ₹86,40,000 budget. 60 MT done.
//   - billed ₹43,20,000 (₹72,000/MT): forecast = budget, no alert.
//   - debit note ₹3,60,000 → ₹78,000/MT: EAC 120 × 78,000 = ₹93,60,000,
//     8.33% over the 2% tolerance → one high alert, emailed at once.
//     Rate drift is 8.3% (under 10%), budget used 54% and spend 4 points
//     ahead of work, so nothing else fires. The project as a whole is
//     ₹7,20,000 over on ₹10,86,40,000, 0.66%: inside its 2%.
//   - credit note ₹3,00,000 → ₹73,000/MT: 1.39% over, inside tolerance but
//     inside the 2-point hysteresis band too, so the alert stays open.
//   - credit note ₹60,000 → ₹72,000/MT: 0% over → resolved.
func TestSteelRateForecastAlert(t *testing.T) {
	owner := login(t, "owner")
	code := "W6" + strings.ToUpper(uuid.NewString()[:6])
	name := "Week6 " + code
	r := post(t, owner, "/projects/new", url.Values{
		"code": {code}, "name": {name}, "location": {"Gurugram"}, "budget_basis": {"gst_exclusive"},
	})
	mustCode(t, r, http.StatusSeeOther, "create project")
	p := r.location
	projectID := uuid.MustParse(strings.TrimPrefix(p, "/projects/"))

	heads := addHeads(t, owner, p, "ST", "CV")
	items := map[string]string{}
	for _, it := range []url.Values{
		item(heads["ST"], "ST-01", "MT", "120", "72000"),
		item(heads["CV"], "CV-01", "LS", "1", "100000000"),
	} {
		r = postHX(t, owner, p+"/boq", it)
		mustCode(t, r, 200, "BOQ "+it.Get("code"))
		items[it.Get("code")] = idIn(t, r.body, "data-code", it.Get("code"), "boq")
	}
	mustCode(t, postHX(t, owner, p+"/budget/freeze", nil), 200, "approve original budget")
	mustCode(t, postHX(t, owner, p+"/progress", measure(items["ST-01"], "60")), 200, "measure steel")

	bill := func(ref, taxable string) {
		t.Helper()
		r := postHX(t, owner, p+"/costs", entry("bill", "ref_no", ref, "item_id", items["ST-01"], "taxable", taxable))
		mustCode(t, r, 200, "bill "+ref)
		if !strings.Contains(r.body, `data-testid="saved"`) {
			t.Fatalf("bill %s not saved:\n%s", ref, r.body)
		}
	}
	page := func() []alertCard {
		t.Helper()
		r := get(t, owner, p+"/alerts")
		mustCode(t, r, 200, "alerts page")
		return alertCards(t, r.body)
	}

	bill("ST/1", "43,20,000")
	if cards := page(); len(cards) != 0 {
		t.Fatalf("alerts at the budget rate: %+v", cards)
	}

	bill("ST/1-DN", "3,60,000")
	cards := page()
	if len(cards) != 1 || cards[0].status != "open" || cards[0].level != "high" {
		t.Fatalf("after the rate rise: %+v, want one open high alert", cards)
	}
	if want := "ST Head ST: forecast ₹93,60,000.00 is 8.33% over budget"; cards[0].title != want {
		t.Errorf("title = %q, want %q", cards[0].title, want)
	}
	mails := emailsAbout(name)
	if len(mails) != 1 {
		t.Fatalf("emails = %d, want 1: %+v", len(mails), mails)
	}
	m := mails[0]
	if m.To != fx.emails["owner"] || !strings.HasPrefix(m.Subject, "[CBMS] HIGH: ST Head ST: forecast") ||
		!strings.Contains(m.Body, "https://cbms.test"+p+"/cost-report/"+heads["ST"]) {
		t.Errorf("email = %+v", m)
	}

	// Re-running the job with nothing changed sends nothing.
	ctx := context.Background()
	for range 2 {
		if err := fx.app.EvaluateProject(ctx, projectID); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(emailsAbout(name)); n != 1 {
		t.Fatalf("emails after re-running = %d, want 1", n)
	}

	bill("ST/1-CN1", "-3,00,000")
	cards = page()
	if len(cards) != 1 || cards[0].status != "open" || cards[0].level != "high" || !strings.Contains(cards[0].title, "1.39% over") {
		t.Fatalf("inside the hysteresis band: %+v, want the alert still open at 1.39%%", cards)
	}

	bill("ST/1-CN2", "-60,000")
	r = get(t, owner, p+"/alerts")
	cards = alertCards(t, r.body)
	if len(cards) != 1 || cards[0].status != "resolved" || !strings.Contains(r.body, `data-testid="no-alerts"`) {
		t.Fatalf("after the rate fell back: %+v, want the alert resolved", cards)
	}
	if err := fx.app.EvaluateProject(ctx, projectID); err != nil {
		t.Fatal(err)
	}
	// The morning digest has nothing for this project either: the only
	// alert was emailed at once.
	if err := fx.app.SendDigest(ctx, time.Date(2026, 12, 8, 8, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if n := len(emailsAbout(name)); n != 1 {
		t.Fatalf("emails at the end = %d, want 1", n)
	}

	// Firing again reopens the same alert and emails again.
	bill("ST/1-DN2", "3,60,000")
	if cards := page(); len(cards) != 1 || cards[0].status != "open" {
		t.Fatalf("after the second rise: %+v, want the same alert reopened", cards)
	}
	if n := len(emailsAbout(name)); n != 2 {
		t.Fatalf("emails after the second rise = %d, want 2", n)
	}

	// A further rise to ₹87,000/MT (20.8% over) escalates it to critical and
	// emails again. Rate drift (20.8%) now fires too, but only as a warning,
	// which the owner does not get.
	bill("ST/1-DN3", "3,60,000")
	var forecast alertCard
	for _, c := range page() {
		if strings.Contains(c.title, "forecast") {
			forecast = c
		}
	}
	if forecast.status != "open" || forecast.level != "critical" {
		t.Fatalf("after the escalation: %+v, want the forecast alert critical", forecast)
	}
	if n := len(emailsAbout(name)); n != 3 {
		t.Fatalf("emails after the escalation = %d, want 3", n)
	}

	// Marking it seen keeps it listed, as acknowledged.
	r = postHX(t, owner, p+"/alerts/"+forecast.id+"/ack", nil)
	mustCode(t, r, 200, "acknowledge")
	for _, c := range alertCards(t, r.body) {
		if c.id == forecast.id && c.status != "acknowledged" {
			t.Errorf("acknowledged alert shows %q", c.status)
		}
	}
	mustCode(t, postHX(t, owner, p+"/alerts/"+forecast.id+"/ack", nil), http.StatusConflict, "acknowledge twice")
}

func TestAlertsAccess(t *testing.T) {
	p := "/projects/" + fx.project.ID.String()
	sup := login(t, "supervisor")
	mustCode(t, get(t, sup, p+"/alerts"), 200, "supervisor sees alerts")
	mustCode(t, postHX(t, sup, p+"/alerts/"+uuid.NewString()+"/ack", nil), http.StatusForbidden, "supervisor acknowledges")
	mustCode(t, get(t, login(t, "outsider"), p+"/alerts"), http.StatusForbidden, "outsider sees alerts")

	// Turning emails off and on again.
	pm := login(t, "pm")
	r := postHX(t, pm, p+"/alerts/email", url.Values{"email_alerts": {"off"}})
	mustCode(t, r, 200, "emails off")
	if !strings.Contains(r.body, "Alert emails are off for you.") {
		t.Error("emails not shown as off")
	}
	r = postHX(t, pm, p+"/alerts/email", url.Values{"email_alerts": {"on"}})
	if !strings.Contains(r.body, "Alert emails are on for you.") {
		t.Error("emails not shown as on")
	}
}
