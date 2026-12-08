package web_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/alexedwards/scs/pgxstore"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/piyush1803/construction-budget-management-system/internal/auth"
	"github.com/piyush1803/construction-budget-management-system/internal/db"
	"github.com/piyush1803/construction-budget-management-system/internal/db/dbgen"
	"github.com/piyush1803/construction-budget-management-system/internal/notify"
	"github.com/piyush1803/construction-budget-management-system/internal/web"
)

const testPassword = "test-password-123"

// fixture is created once per test run with unique emails and codes, so the
// tests can run repeatedly against the same database.
type fixture struct {
	srv         *httptest.Server
	project     dbgen.Project // owner, pm, supervisor are members; outsider is not
	otherProj   dbgen.Project // only owner is a member
	emails      map[string]string
	rateLimited string // a user reserved for the rate-limit test
	app         *web.Server
	mail        *notify.Capture // alert emails sent
}

var fx *fixture

func TestMain(m *testing.M) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		if os.Getenv("CI") != "" {
			fmt.Fprintln(os.Stderr, "TEST_DATABASE_URL must be set in CI; database tests may not skip there")
			os.Exit(1)
		}
		fmt.Fprintln(os.Stderr, "TEST_DATABASE_URL not set: skipping database tests")
		os.Exit(0)
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, url)
	if err != nil {
		fmt.Fprintln(os.Stderr, "connect:", err)
		os.Exit(1)
	}
	if err := db.Migrate(ctx, pool); err != nil {
		fmt.Fprintln(os.Stderr, "migrate:", err)
		os.Exit(1)
	}
	fx, err = newFixture(ctx, dbgen.New(pool))
	if err != nil {
		fmt.Fprintln(os.Stderr, "fixture:", err)
		os.Exit(1)
	}
	store := pgxstore.NewWithCleanupInterval(pool, 0)
	files, err := os.MkdirTemp("", "cbms-attachments-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "attachment dir:", err)
		os.Exit(1)
	}
	fx.mail = &notify.Capture{}
	fx.app = web.NewServer(pool, web.Options{
		SessionStore: store, AttachmentDir: files, Mailer: fx.mail, BaseURL: "https://cbms.test", SyncAlerts: true,
	})
	fx.srv = httptest.NewServer(fx.app.Routes())

	code := m.Run()
	fx.srv.Close()
	pool.Close()
	_ = os.RemoveAll(files)
	os.Exit(code)
}

func newFixture(ctx context.Context, q *dbgen.Queries) (*fixture, error) {
	org, err := q.FirstOrg(ctx)
	if err != nil {
		return nil, err
	}
	hash, err := auth.HashPassword(testPassword)
	if err != nil {
		return nil, err
	}
	run := uuid.NewString()[:8]
	f := &fixture{emails: map[string]string{}}
	ids := map[string]uuid.UUID{}
	for _, name := range []string{"owner", "pm", "supervisor", "outsider", "admin", "ratelimited"} {
		email := fmt.Sprintf("%s-%s@test.cbms", name, run)
		u, err := q.CreateUser(ctx, dbgen.CreateUserParams{
			OrgID: org.ID, Name: "Test " + name, Email: email, PasswordHash: hash,
			Locale: "en", IsAdmin: name == "admin",
		})
		if err != nil {
			return nil, err
		}
		f.emails[name], ids[name] = email, u.ID
	}
	f.rateLimited = f.emails["ratelimited"]

	mk := func(code string) (dbgen.Project, error) {
		return q.UpsertProjectByCode(ctx, dbgen.UpsertProjectByCodeParams{
			OrgID: org.ID, Code: code + "-" + run, Name: "Project " + code + " " + run,
			Location: "Gurugram", StartDate: pgtype.Date{}, EndDate: pgtype.Date{},
		})
	}
	if f.project, err = mk("T1"); err != nil {
		return nil, err
	}
	if f.otherProj, err = mk("T2"); err != nil {
		return nil, err
	}
	members := []dbgen.UpsertProjectMemberParams{
		{ProjectID: f.project.ID, UserID: ids["owner"], Role: "owner"},
		{ProjectID: f.project.ID, UserID: ids["pm"], Role: "pm"},
		{ProjectID: f.project.ID, UserID: ids["supervisor"], Role: "supervisor"},
		{ProjectID: f.otherProj.ID, UserID: ids["owner"], Role: "owner"},
	}
	for _, m := range members {
		if err := q.UpsertProjectMember(ctx, m); err != nil {
			return nil, err
		}
	}
	return f, nil
}

// client is a browser-like client: it keeps cookies and does not follow redirects.
func client(t *testing.T) *http.Client {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	return &http.Client{
		Jar:           jar,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

type resp struct {
	code     int
	body     string
	location string
}

func do(t *testing.T, c *http.Client, req *http.Request) resp {
	t.Helper()
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return resp{code: res.StatusCode, body: string(b), location: res.Header.Get("Location")}
}

func get(t *testing.T, c *http.Client, path string) resp {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, fx.srv.URL+path, nil)
	return do(t, c, req)
}

func post(t *testing.T, c *http.Client, path string, form url.Values) resp {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, fx.srv.URL+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return do(t, c, req)
}

func login(t *testing.T, who string) *http.Client {
	t.Helper()
	c := client(t)
	r := post(t, c, "/login", url.Values{"email": {fx.emails[who]}, "password": {testPassword}})
	if r.code != http.StatusSeeOther || r.location != "/projects" {
		t.Fatalf("login as %s: status %d location %q", who, r.code, r.location)
	}
	return c
}

func TestHealthz(t *testing.T) {
	if r := get(t, client(t), "/healthz"); r.code != http.StatusOK || r.body != "ok" {
		t.Fatalf("healthz = %d %q, want 200 \"ok\"", r.code, r.body)
	}
}

func TestStaticHtmxServed(t *testing.T) {
	r := get(t, client(t), "/static/js/htmx.min.js")
	if r.code != http.StatusOK || !strings.Contains(r.body, "htmx") {
		t.Fatalf("htmx asset not served: status %d", r.code)
	}
}

func TestUnknownPathIs404(t *testing.T) {
	if r := get(t, client(t), "/no-such-page"); r.code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", r.code)
	}
}

func TestAnonymousIsSentToLogin(t *testing.T) {
	c := client(t)
	if r := get(t, c, "/projects"); r.code != http.StatusSeeOther || r.location != "/login?next=%2Fprojects" {
		t.Fatalf("GET /projects anonymous = %d %q", r.code, r.location)
	}
	if r := get(t, c, "/projects/"+fx.project.ID.String()); r.code != http.StatusSeeOther {
		t.Fatalf("GET project anonymous = %d, want 303", r.code)
	}

	req, _ := http.NewRequest(http.MethodGet, fx.srv.URL+"/projects", nil)
	req.Header.Set("HX-Request", "true")
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized || !strings.HasPrefix(res.Header.Get("HX-Redirect"), "/login") {
		t.Fatalf("htmx anonymous = %d HX-Redirect %q", res.StatusCode, res.Header.Get("HX-Redirect"))
	}
}

func TestLoginFailures(t *testing.T) {
	cases := map[string]url.Values{
		"wrong password": {"email": {fx.emails["pm"]}, "password": {"nope"}},
		"unknown email":  {"email": {"nobody@test.cbms"}, "password": {testPassword}},
		"empty":          {},
	}
	for name, form := range cases {
		t.Run(name, func(t *testing.T) {
			c := client(t)
			r := post(t, c, "/login", form)
			if r.code != http.StatusUnauthorized || !strings.Contains(r.body, "Email or password is incorrect.") {
				t.Fatalf("status %d, body lacks the generic error", r.code)
			}
			if r := get(t, c, "/projects"); r.code != http.StatusSeeOther {
				t.Fatalf("failed login still gave a session: GET /projects = %d", r.code)
			}
		})
	}
}

func TestLoginIsCaseInsensitiveOnEmail(t *testing.T) {
	c := client(t)
	r := post(t, c, "/login", url.Values{"email": {strings.ToUpper(fx.emails["pm"])}, "password": {testPassword}})
	if r.code != http.StatusSeeOther {
		t.Fatalf("upper-case email login = %d, want 303", r.code)
	}
}

func TestEachRoleCanLogInAndLogOut(t *testing.T) {
	for _, who := range []string{"owner", "pm", "supervisor", "admin"} {
		t.Run(who, func(t *testing.T) {
			c := login(t, who)
			r := get(t, c, "/projects")
			if r.code != http.StatusOK || !strings.Contains(r.body, fx.project.Name) {
				t.Fatalf("project list = %d, missing %q", r.code, fx.project.Name)
			}
			if r := post(t, c, "/logout", nil); r.code != http.StatusSeeOther || r.location != "/login" {
				t.Fatalf("logout = %d %q", r.code, r.location)
			}
			if r := get(t, c, "/projects"); r.code != http.StatusSeeOther {
				t.Fatalf("after logout GET /projects = %d, want 303 to login", r.code)
			}
		})
	}
}

func TestProjectAccessByRole(t *testing.T) {
	p := "/projects/" + fx.project.ID.String()
	other := "/projects/" + fx.otherProj.ID.String()
	tests := []struct {
		who                         string
		project, members, otherProj int
	}{
		{"owner", 200, 200, 200},
		{"pm", 200, 200, 403},
		{"supervisor", 200, 403, 403},
		{"outsider", 403, 403, 403},
		{"admin", 200, 200, 200},
	}
	for _, tt := range tests {
		t.Run(tt.who, func(t *testing.T) {
			c := login(t, tt.who)
			for path, want := range map[string]int{p: tt.project, p + "/members": tt.members, other: tt.otherProj} {
				if r := get(t, c, path); r.code != want {
					t.Errorf("GET %s = %d, want %d", path, r.code, want)
				}
			}
			// A project id that does not exist looks the same as one without access.
			if r := get(t, c, "/projects/"+uuid.NewString()); r.code != http.StatusForbidden && tt.who != "admin" {
				t.Errorf("unknown project = %d, want 403", r.code)
			}
			if r := get(t, c, "/projects/not-a-uuid"); r.code != http.StatusNotFound {
				t.Errorf("malformed project id = %d, want 404", r.code)
			}
		})
	}
}

func TestProjectListShowsOnlyMemberProjects(t *testing.T) {
	r := get(t, login(t, "supervisor"), "/projects")
	if !strings.Contains(r.body, fx.project.Name) || strings.Contains(r.body, fx.otherProj.Name) {
		t.Fatal("supervisor must see their project and not the other one")
	}
	r = get(t, login(t, "outsider"), "/projects")
	if !strings.Contains(r.body, `data-testid="no-projects"`) {
		t.Fatal("outsider must see the empty state")
	}
}

func TestMembersPageListsTeam(t *testing.T) {
	r := get(t, login(t, "pm"), "/projects/"+fx.project.ID.String()+"/members")
	for _, who := range []string{"owner", "pm", "supervisor"} {
		if !strings.Contains(r.body, fx.emails[who]) {
			t.Errorf("members page lacks %s", who)
		}
	}
	if strings.Contains(r.body, fx.emails["outsider"]) {
		t.Error("members page lists a non-member")
	}
}

func TestLoginRedirectsToSafeNextOnly(t *testing.T) {
	target := "/projects/" + fx.project.ID.String()
	for next, want := range map[string]string{target: target, "//evil.example": "/projects", "https://evil.example": "/projects"} {
		c := client(t)
		r := post(t, c, "/login", url.Values{"email": {fx.emails["owner"]}, "password": {testPassword}, "next": {next}})
		if r.location != want {
			t.Errorf("next=%q redirected to %q, want %q", next, r.location, want)
		}
	}
}

func TestCrossOriginPostIsRefused(t *testing.T) {
	req, _ := http.NewRequest(http.MethodPost, fx.srv.URL+"/login",
		strings.NewReader(url.Values{"email": {fx.emails["owner"]}, "password": {testPassword}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	if r := do(t, client(t), req); r.code != http.StatusForbidden {
		t.Fatalf("cross-site POST = %d, want 403", r.code)
	}
}

func TestLoginRateLimit(t *testing.T) {
	c := client(t)
	bad := url.Values{"email": {fx.rateLimited}, "password": {"wrong"}}
	for i := 0; i < 10; i++ {
		if r := post(t, c, "/login", bad); r.code != http.StatusUnauthorized {
			t.Fatalf("attempt %d = %d, want 401", i+1, r.code)
		}
	}
	good := url.Values{"email": {fx.rateLimited}, "password": {testPassword}}
	if r := post(t, c, "/login", good); r.code != http.StatusTooManyRequests {
		t.Fatalf("after 10 failures, even the right password = %d, want 429", r.code)
	}
}
