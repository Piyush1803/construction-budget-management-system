package web_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/piyush1803/construction-budget-management-system/internal/db"
	"github.com/piyush1803/construction-budget-management-system/internal/web"
)

// newTestServer needs a real Postgres. Set TEST_DATABASE_URL (CI does; locally
// `make test` points it at the compose database). Without it the test is skipped.
func newTestServer(t *testing.T) http.Handler {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("TEST_DATABASE_URL must be set in CI; database tests may not skip there")
		}
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return web.NewServer(pool).Routes()
}

func get(t *testing.T, h http.Handler, path string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	body, _ := io.ReadAll(rec.Result().Body)
	return rec.Code, string(body)
}

func TestHomeShowsOrgFromDatabase(t *testing.T) {
	h := newTestServer(t)
	code, body := get(t, h, "/")
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", code, body)
	}
	if !strings.Contains(body, "Celertus Demo Builders") {
		t.Errorf("home page does not show the org name read from Postgres:\n%s", body)
	}
}

func TestHealthz(t *testing.T) {
	h := newTestServer(t)
	if code, body := get(t, h, "/healthz"); code != http.StatusOK || body != "ok" {
		t.Fatalf("healthz = %d %q, want 200 \"ok\"", code, body)
	}
}

func TestUnknownPathIs404(t *testing.T) {
	h := newTestServer(t)
	if code, _ := get(t, h, "/no-such-page"); code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", code)
	}
}

func TestStaticHtmxServed(t *testing.T) {
	h := newTestServer(t)
	code, body := get(t, h, "/static/js/htmx.min.js")
	if code != http.StatusOK || !strings.Contains(body, "htmx") {
		t.Fatalf("htmx asset not served: status %d", code)
	}
}
