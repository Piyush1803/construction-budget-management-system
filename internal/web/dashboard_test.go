package web_test

import (
	"net/http"
	"strings"
	"testing"
)

// TestDashboardAccess: dashboards, the report and the workbook show money,
// so only managers open them; an empty project still renders.
func TestDashboardAccess(t *testing.T) {
	p := "/projects/" + fx.project.ID.String()
	owner, sup, outsider := login(t, "owner"), login(t, "supervisor"), login(t, "outsider")
	for _, path := range []string{"/dashboard", "/report", "/report.xlsx", "/report.pdf"} {
		mustCode(t, get(t, sup, p+path), http.StatusForbidden, "supervisor "+path)
		mustCode(t, get(t, outsider, p+path), http.StatusForbidden, "outsider "+path)
	}
	r := get(t, owner, p+"/dashboard")
	mustCode(t, r, http.StatusOK, "owner dashboard")
	for _, want := range []string{`data-testid="kpi-rb"`, `data-testid="chart-s-curve"`, `href="/projects/` + fx.project.ID.String() + `/report.pdf"`} {
		if !strings.Contains(r.body, want) {
			t.Errorf("dashboard lacks %s", want)
		}
	}
	if strings.Contains(get(t, sup, p).body, "/dashboard") {
		t.Error("a supervisor must not see the Dashboard tab")
	}
	mustCode(t, get(t, owner, p+"/report"), http.StatusOK, "printable report")
	x := get(t, owner, p+"/report.xlsx")
	mustCode(t, x, http.StatusOK, "workbook")
	if !strings.HasPrefix(x.body, "PK") {
		t.Error("the workbook is not an xlsx (zip) file")
	}
	// The test server has no Gotenberg: a clear 503, not a 500.
	pdf := get(t, owner, p+"/report.pdf")
	if pdf.code != http.StatusServiceUnavailable || !strings.Contains(pdf.body, "printable page") {
		t.Errorf("PDF without Gotenberg = %d", pdf.code)
	}

	r = get(t, owner, "/portfolio")
	mustCode(t, r, http.StatusOK, "portfolio")
	if !strings.Contains(r.body, `data-code="`+fx.project.Code+`"`) || !strings.Contains(r.body, `data-code="`+fx.otherProj.Code+`"`) {
		t.Error("the owner's portfolio must list both projects")
	}
	r = get(t, sup, "/portfolio")
	mustCode(t, r, http.StatusOK, "supervisor portfolio")
	if strings.Contains(r.body, `data-testid="portfolio-row"`) {
		t.Error("a supervisor manages no project: the portfolio must be empty")
	}
}
