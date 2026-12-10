package seed_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alexedwards/scs/v2/memstore"
	"github.com/google/uuid"

	"github.com/piyush1803/construction-budget-management-system/internal/db"
	"github.com/piyush1803/construction-budget-management-system/internal/db/dbgen"
	"github.com/piyush1803/construction-budget-management-system/internal/notify"
	"github.com/piyush1803/construction-budget-management-system/internal/seed"
	"github.com/piyush1803/construction-budget-management-system/internal/web"
)

const password = "seed-test-password"

// TestSeedStories seeds a fresh copy of the demo and checks every story in
// SEED_STORIES.md through the pages the demo shows.
func TestSeedStories(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("TEST_DATABASE_URL must be set in CI")
		}
		t.Skip("TEST_DATABASE_URL not set")
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx := context.Background()
	pool, err := db.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	today := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	opts := seed.Options{Password: password, Today: today, Suffix: "-" + uuid.NewString()[:6]}
	if testing.Verbose() {
		opts.Log = os.Stdout
	}
	res, err := seed.Run(ctx, pool, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Created {
		t.Fatal("a fresh suffix must create the demo project")
	}
	again, err := seed.Run(ctx, pool, opts)
	if err != nil || again.Created || again.ProjectID != res.ProjectID {
		t.Fatalf("a second run must leave the project alone: created=%v err=%v", again.Created, err)
	}

	mail := &notify.Capture{}
	srv := httptest.NewServer(web.NewServer(pool, web.Options{
		SessionStore: memstore.New(), Mailer: mail, GotenbergURL: os.Getenv("GOTENBERG_URL"), SyncAlerts: true,
	}).Routes())
	defer srv.Close()
	owner := login(t, srv.URL, res.Emails["owner"])
	p := srv.URL + "/projects/" + res.ProjectID.String()

	report := get(t, owner, p+"/cost-report")
	row := func(code string) string { return `data-testid="cost-row" data-code="` + code + `"` }

	// 1. Superstructure forecast ₹14,10,000 over, from steel and concrete rates.
	if got := cell(t, report, row("SS"), "vac"); got != "-₹14,10,000.00" {
		t.Errorf("Superstructure VAC = %s, want -₹14,10,000.00", got)
	}
	detail := get(t, owner, p+"/cost-report/"+headID(t, report, "SS"))
	for _, want := range []string{"₹78,000.00", "₹72,000.00"} {
		if !strings.Contains(detail, want) {
			t.Errorf("Superstructure detail lacks the steel rate %s", want)
		}
	}

	// 2. Floor 3 masonry about 18% over planned man-days, both trades.
	labour := get(t, owner, p+"/labour")
	for _, trade := range []string{"Mason", "Beldar"} {
		key := `data-testid="labour-row" data-key="Floor 3|MS-01 Brickwork 230 mm in CM 1:6|` + trade + `"`
		if got := cell(t, labour, key, "over"); !strings.HasPrefix(got, "+18.") {
			t.Errorf("Floor 3 masonry %s over plan = %s, want about +18%%", trade, got)
		}
	}

	// 3. Plastering under budget.
	if got := cell(t, report, row("PL"), "vac"); strings.HasPrefix(got, "-") || got == "₹0.00" {
		t.Errorf("Plastering VAC = %s, want under budget", got)
	}

	// 4. Contingency 40% drawn: ₹40 lakh original, ₹24 lakh left.
	if ob, rb := cell(t, report, row("CT"), "ob"), cell(t, report, row("CT"), "rb"); ob != "₹40,00,000.00" || rb != "₹24,00,000.00" {
		t.Errorf("Contingency OB/RB = %s/%s, want ₹40,00,000.00/₹24,00,000.00", ob, rb)
	}

	// 5. Three open alerts: the forecast overrun and the two masonry lines.
	alerts, err := dbgen.New(pool).ListProjectAlerts(ctx, res.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	// The only others are "budget used" on the two finished heads, which the
	// PM has marked as seen.
	var open, seen []string
	for _, a := range alerts {
		var m struct{ Title string }
		_ = json.Unmarshal(a.Metric, &m)
		t.Logf("alert %s %s %s", a.Status, a.Level, m.Title)
		switch a.Status {
		case "open":
			open = append(open, a.Level+" "+m.Title)
		case "acknowledged":
			seen = append(seen, a.Level+" "+m.Title)
		}
	}
	if want := []string{"high EW Earthwork: 95.6% of budget used", "high FD Foundation & substructure: 97.8% of budget used"}; !slices.Equal(sorted(seen), want) {
		t.Errorf("alerts marked as seen:\n%s\nwant:\n%s", strings.Join(sorted(seen), "\n"), strings.Join(want, "\n"))
	}
	if len(alerts) != len(open)+len(seen) {
		t.Errorf("%d alerts resolved; the seed should not leave any", len(alerts)-len(open)-len(seen))
	}
	if len(open) != 3 {
		t.Errorf("open alerts = %d, want 3:\n%s", len(open), strings.Join(open, "\n"))
	}
	for _, want := range []string{"SS Superstructure RCC: forecast ₹2,14,10,000.00 is 7.05% over budget", "Floor 3 · MS-01 · Mason", "Floor 3 · MS-01 · Beldar"} {
		if !strings.Contains(strings.Join(open, "\n"), want) {
			t.Errorf("no open alert %q in:\n%s", want, strings.Join(open, "\n"))
		}
	}

	t.Run("dashboard shows the stories", func(t *testing.T) { checkDashboard(t, owner, p) })
	t.Run("excel workbook", func(t *testing.T) { checkWorkbook(t, owner, p) })
	t.Run("monthly report", func(t *testing.T) { checkReport(t, owner, p) })

	// Six months of actuals; progress about 55%.
	if got := cell(t, report, `data-testid="cost-total"`, "progress"); got < "50" || got > "58" {
		t.Errorf("project progress = %s, want about 55%%", got)
	}

	// Last, because the supervisor's steel bill changes the figures.
	for run := 1; run <= 2; run++ {
		if !t.Run(fmt.Sprintf("demo script run %d", run), func(t *testing.T) {
			demoScript(t, srv.URL, p, res.Emails, mail, run)
		}) {
			break
		}
	}
}

func login(t *testing.T, base, email string) *http.Client {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.PostForm(base+"/login", url.Values{"email": {email}, "password": {password}})
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("login as %s = %d", email, res.StatusCode)
	}
	return c
}

func get(t *testing.T, c *http.Client, u string) string {
	t.Helper()
	res, err := c.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET %s = %d", u, res.StatusCode)
	}
	return string(b)
}

func cell(t *testing.T, body, rowAttr, field string) string {
	t.Helper()
	m := regexp.MustCompile(`(?s)` + regexp.QuoteMeta(rowAttr) + `.*?data-testid="` + field + `">\s*([^<]*?)\s*<`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no %s in row %s", field, rowAttr)
	}
	return m[1]
}

func headID(t *testing.T, body, code string) string {
	t.Helper()
	m := regexp.MustCompile(`(?s)data-code="` + code + `".*?/cost-report/([0-9a-f-]{36})`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no link for head %s", code)
	}
	return m[1]
}

func sorted(s []string) []string {
	out := slices.Clone(s)
	slices.Sort(out)
	return out
}
