// Package seed loads the deterministic demo data: the logins, two projects,
// and on Aravali Heights the six months of figures behind the stories in
// SEED_STORIES.md.
//
// Every write goes through the app's own forms, run in-process, so the demo
// data passes the same checks and makes the same derived records (budget
// version, labour plan, audit rows, alerts) as a person using the app.
package seed

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/alexedwards/scs/v2/memstore"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"github.com/piyush1803/construction-budget-management-system/internal/auth"
	"github.com/piyush1803/construction-budget-management-system/internal/db/dbgen"
	"github.com/piyush1803/construction-budget-management-system/internal/domain"
	"github.com/piyush1803/construction-budget-management-system/internal/notify"
	"github.com/piyush1803/construction-budget-management-system/internal/web"
)

// Options configure a seed run.
type Options struct {
	Password string    // for every demo login
	Today    time.Time // the demo's "today"; six months of work end before it
	// Suffix is added to emails, project codes and vendor names so tests can
	// seed a fresh copy into a shared database. Empty for the real demo.
	Suffix string
	Log    io.Writer // progress messages; nil for none
}

// Result says what was seeded.
type Result struct {
	ProjectID uuid.UUID         // Aravali Heights
	Created   bool              // false when it already had data
	Emails    map[string]string // role -> login email
}

var ist = time.FixedZone("IST", 5*3600+1800)

type demoUser struct {
	role, local, name string
	admin             bool
}

var users = []demoUser{
	{"admin", "admin", "Demo Admin", true},
	{"owner", "owner", "Rajesh Malhotra (Owner)", false},
	{"pm", "pm", "Sunita Verma (PM)", false},
	{"supervisor", "supervisor", "Ramesh Yadav (Supervisor)", false},
}

// Run seeds the logins and projects, then the demo figures on Aravali
// Heights unless it already has cost heads. It is safe to run again.
func Run(ctx context.Context, pool *pgxpool.Pool, o Options) (Result, error) {
	if len(o.Password) < 8 {
		return Result{}, errors.New("the demo password needs at least 8 characters")
	}
	if o.Today.IsZero() {
		o.Today = time.Now()
	}
	if o.Log == nil {
		o.Log = io.Discard
	}
	q := dbgen.New(pool)
	org, err := q.FirstOrg(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("load org: %w", err)
	}
	res := Result{Emails: map[string]string{}}
	ids := map[string]uuid.UUID{}
	hash, err := auth.HashPassword(o.Password)
	if err != nil {
		return res, err
	}
	for _, du := range users {
		email := du.local + o.Suffix + "@cbms.demo"
		u, err := q.UpsertUser(ctx, dbgen.UpsertUserParams{OrgID: org.ID, Name: du.name, Email: email, PasswordHash: hash, IsAdmin: du.admin})
		if err != nil {
			return res, fmt.Errorf("user %s: %w", email, err)
		}
		ids[du.role], res.Emails[du.role] = u.ID, email
	}
	projects := []struct {
		code, name, location string
		members              map[string]auth.Role
	}{
		{"AH", "Aravali Heights", "Sector 8x, Gurugram", map[string]auth.Role{
			"owner": auth.RoleOwner, "pm": auth.RolePM, "supervisor": auth.RoleSupervisor}},
		// The supervisor is deliberately not a member: the demo shows a 403.
		{"SV", "Sohna Villas", "Sohna Road, Gurugram", map[string]auth.Role{"owner": auth.RoleOwner, "pm": auth.RolePM}},
	}
	var ah dbgen.Project
	for i, dp := range projects {
		p, err := q.UpsertProjectByCode(ctx, dbgen.UpsertProjectByCodeParams{
			OrgID: org.ID, Code: dp.code + strings.ToUpper(o.Suffix), Name: dp.name, Location: dp.location,
		})
		if err != nil {
			return res, fmt.Errorf("project %s: %w", dp.code, err)
		}
		for role, r := range dp.members {
			if err := q.UpsertProjectMember(ctx, dbgen.UpsertProjectMemberParams{ProjectID: p.ID, UserID: ids[role], Role: string(r)}); err != nil {
				return res, fmt.Errorf("member %s on %s: %w", role, dp.code, err)
			}
		}
		if i == 0 {
			ah = p
		}
	}
	res.ProjectID = ah.ID
	existing, err := q.ListCostHeads(ctx, ah.ID)
	if err != nil {
		return res, err
	}
	if len(existing) > 0 {
		fmt.Fprintln(o.Log, "Aravali Heights already has data: left as it is. Start from an empty database to seed it again.")
		return res, nil
	}

	s, err := newRun(ctx, pool, o, ah, res.Emails)
	if err != nil {
		return res, err
	}
	defer s.close()
	if err := s.build(); err != nil {
		return res, err
	}
	res.Created = true
	return res, nil
}

// run holds one seeding session: an in-process app and a client per role.
type run struct {
	ctx     context.Context
	o       Options
	q       *dbgen.Queries
	app     *web.Server
	srv     *httptest.Server
	project dbgen.Project
	path    string // /projects/<id>
	owner   *http.Client
	pm      *http.Client
	sup     *http.Client
	rng     *rand.Rand
	start   time.Time // Monday of week 0

	head   map[string]uuid.UUID // code -> id
	item   map[string]dbgen.BoqItem
	area   map[string]uuid.UUID
	trade  map[string]uuid.UUID
	vendor map[string]uuid.UUID
	posts  atomic.Int64
}

func newRun(ctx context.Context, pool *pgxpool.Pool, o Options, p dbgen.Project, emails map[string]string) (*run, error) {
	app := web.NewServer(pool, web.Options{SessionStore: memstore.New(), Mailer: &notify.Capture{}, BaseURL: "http://localhost:8080"})
	s := &run{
		ctx: ctx, o: o, q: dbgen.New(pool), app: app, srv: httptest.NewServer(app.Routes()), project: p,
		path: "/projects/" + p.ID.String(), rng: rand.New(rand.NewPCG(2026, 7)),
		head: map[string]uuid.UUID{}, item: map[string]dbgen.BoqItem{}, area: map[string]uuid.UUID{},
		trade: map[string]uuid.UUID{}, vendor: map[string]uuid.UUID{},
	}
	// Six months of work: week 0 starts on the Monday on or before the first
	// day of the month six months back, so week 25 ends before this month.
	t := o.Today.In(ist)
	first := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -6, 0)
	s.start = first.AddDate(0, 0, -((int(first.Weekday()) + 6) % 7))
	var err error
	for role, c := range map[string]**http.Client{"owner": &s.owner, "pm": &s.pm, "supervisor": &s.sup} {
		if *c, err = s.login(emails[role]); err != nil {
			s.close()
			return nil, err
		}
	}
	return s, nil
}

func (s *run) close() { s.srv.Close() }

func (s *run) logf(format string, a ...any) { fmt.Fprintf(s.o.Log, format+"\n", a...) }

func (s *run) login(email string) (*http.Client, error) {
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.PostForm(s.srv.URL+"/login", url.Values{"email": {email}, "password": {s.o.Password}})
	if err != nil {
		return nil, err
	}
	res.Body.Close()
	if res.StatusCode != http.StatusSeeOther {
		return nil, fmt.Errorf("log in as %s: status %d", email, res.StatusCode)
	}
	return c, nil
}

// post sends a form the way HTMX does and wants it accepted.
func (s *run) post(c *http.Client, path string, form url.Values) error {
	req, err := http.NewRequestWithContext(s.ctx, http.MethodPost, s.srv.URL+path, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	res, err := c.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	// Read the whole answer, so the server never writes to a closed connection.
	b, _ := io.ReadAll(res.Body)
	s.posts.Add(1)
	// Most forms answer HTMX with the updated section; a few redirect.
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusSeeOther {
		return fmt.Errorf("POST %s %v: status %d: %s", path, form, res.StatusCode, errorText(string(b)))
	}
	return nil
}

// postAll sends independent forms from a few workers at once.
func (s *run) postAll(c *http.Client, path string, forms []url.Values) error {
	work := make(chan url.Values)
	errs := make(chan error, 8)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for f := range work {
				if err := s.post(c, path, f); err != nil {
					errs <- err
					for range work { // drain, so the sender finishes
					}
					return
				}
			}
		})
	}
	for _, f := range forms {
		work <- f
	}
	close(work)
	wg.Wait()
	close(errs)
	return <-errs
}

// errorText pulls the validation messages out of a 422 page.
func errorText(body string) string {
	var msgs []string
	for _, part := range strings.Split(body, `data-testid="error"`)[1:] {
		if i := strings.Index(part, ">"); i >= 0 {
			if j := strings.Index(part[i:], "<"); j > 0 {
				msgs = append(msgs, strings.TrimSpace(part[i+1:i+j]))
			}
		}
	}
	if len(msgs) == 0 && len(body) > 300 {
		body = body[:300]
	}
	if len(msgs) == 0 {
		return body
	}
	return strings.Join(msgs, "; ")
}

func (s *run) day(week, d int) time.Time { return s.start.AddDate(0, 0, 7*week+d) }

func date(t time.Time) string { return t.Format(time.DateOnly) }

func rupees(p domain.Paise) string { return fmt.Sprintf("%d.%02d", p/100, p%100) }

// qtyString formats thousandths of a unit.
func qtyString(milli int64) string { return decimal.New(milli, -3).String() }

// cuid makes a stable client_uuid for a form, so a retried run of the same
// data would not duplicate it.
func (s *run) cuid(parts ...any) string {
	return uuid.NewSHA1(s.project.ID, []byte(fmt.Sprint(parts...))).String()
}

func (s *run) build() error {
	started := time.Now()
	steps := []struct {
		what string
		fn   func() error
	}{
		{"project settings", s.settings},
		{"areas, cost heads and BOQ", s.setup},
		{"original budget, transfers and a variation", s.budget},
		{"trades, wages, norms and labour plan", s.labour},
		{"vendors and orders", s.orders},
		{"six months of progress, attendance and bills", s.siteWork},
		{"alerts", s.alerts},
	}
	for _, st := range steps {
		s.logf("  %s…", st.what)
		if err := st.fn(); err != nil {
			return fmt.Errorf("%s: %w", st.what, err)
		}
	}
	s.logf("  done: %d forms in %s", s.posts.Load(), time.Since(started).Round(time.Second))
	return nil
}

func (s *run) settings() error {
	end := s.start.AddDate(1, 0, -1)
	return s.post(s.owner, s.path+"/settings", url.Values{
		"code": {s.project.Code}, "name": {s.project.Name}, "location": {s.project.Location},
		"start_date": {date(s.start)}, "end_date": {date(end)}, "budget_basis": {"gst_exclusive"}, "status": {"active"},
	})
}

func (s *run) setup() error {
	for _, a := range areaNames {
		if err := s.post(s.owner, s.path+"/areas", url.Values{"name": {a}}); err != nil {
			return err
		}
	}
	areas, err := s.q.ListAreas(s.ctx, s.project.ID)
	if err != nil {
		return err
	}
	for _, a := range areas {
		s.area[a.Name] = a.ID
	}
	for _, h := range heads {
		f := url.Values{"code": {h.code}, "name": {h.name}, "name_hi": {h.nameHi}, "warn_pct": {"80"}, "high_pct": {"95"}, "tolerance_pct": {"2"}}
		if h.contingency {
			f.Set("is_contingency", "on")
		}
		if err := s.post(s.owner, s.path+"/cost-heads", f); err != nil {
			return err
		}
	}
	hs, err := s.q.ListCostHeads(s.ctx, s.project.ID)
	if err != nil {
		return err
	}
	for _, h := range hs {
		s.head[h.Code] = h.ID
	}
	for _, it := range items {
		f := url.Values{"cost_head_id": {s.head[it.head].String()}, "code": {it.code}, "description": {it.desc},
			"unit": {it.unit}, "qty": {strconv.FormatInt(it.qty, 10)}, "rate": {strconv.FormatInt(it.rate, 10)}}
		if it.area != "" {
			f.Set("area_id", s.area[it.area].String())
		}
		if err := s.post(s.owner, s.path+"/boq", f); err != nil {
			return err
		}
	}
	bi, err := s.q.ListBOQItems(s.ctx, s.project.ID)
	if err != nil {
		return err
	}
	for _, it := range bi {
		s.item[it.Code] = it
	}
	return nil
}

func (s *run) budget() error {
	if err := s.post(s.owner, s.path+"/budget/freeze", nil); err != nil {
		return err
	}
	for _, t := range transfers {
		if err := s.post(s.pm, s.path+"/budget/changes", url.Values{
			"client_uuid": {s.cuid("change", t.ref)}, "type": {"transfer"}, "ref_no": {t.ref},
			"from_head": {s.head["CT"].String()}, "to_head": {s.head[t.to].String()},
			"amount": {strconv.FormatInt(t.rupees, 10)}, "reason": {t.reason},
		}); err != nil {
			return err
		}
	}
	changes, err := s.q.ListBudgetChanges(s.ctx, s.project.ID)
	if err != nil {
		return err
	}
	for _, c := range changes {
		if err := s.post(s.owner, s.path+"/budget/changes/"+c.ID.String()+"/approve", nil); err != nil {
			return err
		}
	}
	// One request still waiting for the owner, for the variation register.
	return s.post(s.pm, s.path+"/budget/changes", url.Values{
		"client_uuid": {s.cuid("change", "V-01")}, "type": {"variation"}, "ref_no": {"V-01"},
		"to_head": {s.head["EX"].String()}, "amount": {"350000"}, "reason": {"Owner asked for a rainwater harvesting pit"},
	})
}

// norms returns the default labour constants of an activity.
func norms(activity string) []domain.DefaultNorm {
	_, all := domain.DefaultLabourLibrary()
	var out []domain.DefaultNorm
	for _, n := range all {
		if n.Activity == activity {
			out = append(out, n)
		}
	}
	return out
}

func (s *run) labour() error {
	if err := s.post(s.owner, s.path+"/labour/setup/defaults", nil); err != nil {
		return err
	}
	trades, err := s.q.ListTrades(s.ctx, s.project.OrgID)
	if err != nil {
		return err
	}
	for _, t := range trades {
		s.trade[t.Name] = t.ID
	}
	names := make([]string, 0, len(wages))
	for n := range wages {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		id, ok := s.trade[n]
		if !ok {
			return fmt.Errorf("trade %q is not in the default library", n)
		}
		if err := s.post(s.owner, s.path+"/labour/setup/wages", url.Values{
			"trade_id": {id.String()}, "daily": {strconv.FormatInt(wages[n], 10)}, "effective_from": {date(s.start)},
		}); err != nil {
			return err
		}
	}
	for _, it := range items {
		if it.activity == "" {
			continue
		}
		id := s.item[it.code].ID.String()
		if err := s.post(s.owner, s.path+"/labour/setup/items/"+id+"/activity", url.Values{"activity": {it.activity}}); err != nil {
			return err
		}
		if it.split == nil {
			continue
		}
		f := url.Values{}
		for a, qty := range it.split {
			f.Set("area_"+s.area[a].String(), strconv.FormatInt(qty, 10))
		}
		if err := s.post(s.owner, s.path+"/labour/setup/items/"+id+"/areas", f); err != nil {
			return err
		}
	}
	return s.post(s.owner, s.path+"/labour/setup/plan", nil)
}

func (s *run) orders() error {
	for _, v := range vendors {
		if err := s.post(s.pm, s.path+"/vendors", url.Values{"name": {v.name + s.o.Suffix}, "type": {v.typ}}); err != nil {
			return err
		}
	}
	vs, err := s.q.ListVendors(s.ctx, s.project.OrgID)
	if err != nil {
		return err
	}
	byName := map[string]uuid.UUID{}
	for _, v := range vs {
		byName[v.Name] = v.ID
	}
	for _, v := range vendors {
		s.vendor[v.key] = byName[v.name+s.o.Suffix]
	}
	// The shuttering contractor works on one work order for the whole item.
	it := s.item["SS-03"]
	return s.post(s.pm, s.path+"/commitments", url.Values{
		"client_uuid": {s.cuid("order", "WO-SH-01")}, "kind": {"work_order"}, "ref_no": {"WO-SH-01"}, "date": {date(s.day(8, 0))},
		"vendor_id": {s.vendor["shutter"].String()}, "item_id": {it.ID.String()}, "amount": {"1010000"},
		"description": {"Shuttering to columns, beams and slabs, all floors"},
	})
}

// split divides total into n parts that are multiples of unit, as evenly as
// possible, the larger parts first.
func split(total int64, n int, unit int64) []int64 {
	units := total / unit
	out := make([]int64, n)
	for i := range out {
		out[i] = units / int64(n) * unit
		if int64(i) < units%int64(n) {
			out[i] += unit
		}
	}
	return out
}

// shares divides total in proportion to weights (largest remainder).
func shares(total int64, weights []int64) []int64 {
	var sum int64
	for _, w := range weights {
		sum += w
	}
	out := make([]int64, len(weights))
	if sum == 0 {
		return out
	}
	type rem struct {
		i int
		r int64
	}
	var left = total
	rems := make([]rem, len(weights))
	for i, w := range weights {
		out[i] = total * w / sum
		left -= out[i]
		rems[i] = rem{i, total * w % sum}
	}
	slices.SortStableFunc(rems, func(a, b rem) int { return int(b.r - a.r) })
	for k := 0; left > 0; k, left = k+1, left-1 {
		out[rems[k%len(rems)].i]++
	}
	return out
}

// bill is one month's cost on one item.
type bill struct {
	item        string
	month       time.Time
	date, first time.Time // last and first measurement day in the month
	milli       int64     // quantity, thousandths of a unit
}

func (s *run) siteWork() error {
	itemByCode := map[string]demoItem{}
	for _, it := range items {
		itemByCode[it.code] = it
	}
	bills := map[string]*bill{} // item|month
	var billOrder []string
	type att struct {
		day   time.Time
		area  uuid.UUID
		item  string
		trade uuid.UUID
		n     int64
	}
	var attendance []att

	for ti, t := range tasks {
		it := itemByCode[t.item]
		n := t.to - t.from + 1
		unit := int64(1000)
		if it.unit == "LS" {
			unit = 1
		}
		weekly := split(t.done, n, unit)
		for k, milli := range weekly {
			if milli == 0 {
				continue
			}
			w := t.from + k
			on := s.day(w, 5)
			f := url.Values{"client_uuid": {s.cuid("measure", ti, w)}, "item_id": {s.item[t.item].ID.String()},
				"qty": {qtyString(milli)}, "measured_on": {date(on)}}
			if t.area != "" {
				f.Set("area_id", s.area[t.area].String())
			}
			if err := s.post(s.sup, s.path+"/progress", f); err != nil {
				return err
			}
			if _, ok := billings[t.item]; ok {
				month := time.Date(on.Year(), on.Month(), 1, 0, 0, 0, 0, time.UTC)
				key := t.item + "|" + month.Format("2006-01")
				b := bills[key]
				if b == nil {
					b = &bill{item: t.item, month: month, first: on}
					bills[key] = b
					billOrder = append(billOrder, key)
				}
				b.milli += milli
				b.date = maxTime(b.date, on)
				b.first = minTime(b.first, on)
			}
		}
		// Labour: the norms' man-days for the work done, times the gang's
		// productivity, spread over the weeks in proportion to the work and
		// over six working days.
		if it.activity == "" {
			continue
		}
		factor := t.factor
		if factor == 0 {
			factor = 0.95 + 0.09*s.rng.Float64()
		}
		for _, nm := range norms(it.activity) {
			per, _ := nm.PerUnit.Float64()
			total := int64(math.Round(float64(t.done) / 1000 * per * factor))
			for k, md := range shares(total, weekly) {
				for d, c := range split(md, 6, 1) {
					if c > 0 {
						attendance = append(attendance, att{s.day(t.from+k, d), s.area[t.area], t.item, s.trade[nm.Trade], c})
					}
				}
			}
		}
	}
	// Electricians and plumbers on conduits and sleeves, not tied to a BOQ item.
	for w := 6; w < weeks; w++ {
		area := "Floor 1"
		if w >= 16 {
			area = "Floor 2"
		}
		for _, trade := range []string{"Electrician", "Plumber"} {
			for d := range 6 {
				attendance = append(attendance, att{s.day(w, d), s.area[area], "", s.trade[trade], 2 + s.rng.Int64N(2)})
			}
		}
	}
	slices.SortStableFunc(attendance, func(a, b att) int { return a.day.Compare(b.day) })
	forms := make([]url.Values, len(attendance))
	for i, a := range attendance {
		forms[i] = url.Values{"client_uuid": {s.cuid("attendance", i)}, "area_id": {a.area.String()}, "trade_id": {a.trade.String()},
			"work_date": {date(a.day)}, "headcount": {strconv.FormatInt(a.n, 10)}}
		if a.item != "" {
			forms[i].Set("item_id", s.item[a.item].ID.String())
		}
	}
	// Attendance rows are independent of each other: send them in parallel.
	if err := s.postAll(s.sup, s.path+"/attendance", forms); err != nil {
		return err
	}

	// Bills, month by month.
	slices.SortStableFunc(billOrder, func(a, b string) int { return bills[a].date.Compare(bills[b].date) })
	raNo := map[string]int{}
	for _, key := range billOrder {
		b := bills[key]
		it, how := itemByCode[b.item], billings[b.item]
		amount := domain.Paise(b.milli * it.cost / 10) // thousandths × ₹ / 1000 × 100 paise
		parts := []struct {
			vendor, kind, gst, tds, ret string
			amount                      domain.Paise
		}{{how.vendor, how.kind, how.gst, how.tds, how.ret, amount}}
		if how.material > 0 {
			mat := amount * domain.Paise(how.material) / 100
			parts = []struct {
				vendor, kind, gst, tds, ret string
				amount                      domain.Paise
			}{
				{"material", "bill", "18", "0.1", "0", mat},
				{how.vendor, how.kind, how.gst, how.tds, how.ret, amount - mat},
			}
		}
		var order string
		if how.po {
			ref := fmt.Sprintf("PO-%s-%s", strings.ReplaceAll(b.item, "-", ""), b.month.Format("0601"))
			if err := s.post(s.pm, s.path+"/commitments", url.Values{
				"client_uuid": {s.cuid("order", ref)}, "kind": {"po"}, "ref_no": {ref}, "date": {date(b.first)},
				"vendor_id": {s.vendor[how.vendor].String()}, "item_id": {s.item[b.item].ID.String()}, "amount": {rupees(amount)},
				"description": {fmt.Sprintf("%s for %s", it.desc, b.month.Format("January"))},
			}); err != nil {
				return err
			}
			order = ref
		} else if how.order != "" {
			order = how.order
		}
		orderID, err := s.commitmentID(order)
		if err != nil {
			return err
		}
		for pi, p := range parts {
			f := url.Values{"client_uuid": {s.cuid("bill", key, pi)}, "kind": {p.kind}, "entry_date": {date(b.date)},
				"item_id": {s.item[b.item].ID.String()}, "taxable": {rupees(p.amount)},
				"gst_rate": {p.gst}, "tds_rate": {p.tds}, "retention_pct": {p.ret}}
			if p.vendor != "" {
				f.Set("vendor_id", s.vendor[p.vendor].String())
			}
			if orderID != "" && pi == len(parts)-1 {
				f.Set("commitment_id", orderID)
			}
			switch p.kind {
			case "ra_bill":
				k := p.vendor + "|" + b.item
				raNo[k]++
				f.Set("ra_no", strconv.Itoa(raNo[k]))
				f.Set("ref_no", fmt.Sprintf("RA-%d", raNo[k]))
			case "bill":
				f.Set("ref_no", fmt.Sprintf("%s/%s", strings.ToUpper(p.vendor[:3]), b.date.Format("0102")))
			case "expense":
				f.Set("description", "Site office, security, water and power: "+b.month.Format("January"))
			}
			if err := s.payIfOld(f, p.amount, b.date); err != nil {
				return err
			}
			if err := s.post(s.pm, s.path+"/costs", f); err != nil {
				return err
			}
		}
	}
	for i, e := range headExpenses {
		f := url.Values{"client_uuid": {s.cuid("expense", i)}, "kind": {"expense"}, "entry_date": {date(s.day(e.week, 4))},
			"head_id": {s.head[e.head].String()}, "taxable": {rupees(domain.Paise(e.rupees * 100))}, "description": {e.desc},
			"gst_rate": {"0"}, "tds_rate": {"0"}, "retention_pct": {"0"}}
		if err := s.payIfOld(f, domain.Paise(e.rupees*100), s.day(e.week, 4)); err != nil {
			return err
		}
		if err := s.post(s.pm, s.path+"/costs", f); err != nil {
			return err
		}
	}
	return nil
}

// payIfOld marks a bill paid in full once it is a month old.
func (s *run) payIfOld(f url.Values, taxable domain.Paise, on time.Time) error {
	if !on.Before(s.o.Today.AddDate(0, 0, -30)) {
		return nil
	}
	pct := func(k string) decimal.Decimal { return decimal.RequireFromString(f.Get(k)) }
	b, err := domain.ComputeBill(taxable, pct("gst_rate"), pct("tds_rate"), pct("retention_pct"), 0)
	if err != nil {
		return err
	}
	f.Set("paid", rupees(b.Net))
	return nil
}

func (s *run) commitmentID(ref string) (string, error) {
	if ref == "" {
		return "", nil
	}
	cs, err := s.q.ListCommitments(s.ctx, dbgen.ListCommitmentsParams{ProjectID: s.project.ID})
	if err != nil {
		return "", err
	}
	for _, c := range cs {
		if c.RefNo == ref {
			return c.ID.String(), nil
		}
	}
	return "", fmt.Errorf("order %s not found", ref)
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// alerts runs the engine once, as the hourly sweep would, then has the PM
// mark as seen everything but the three alerts the story leaves for the
// owner (see plan.go).
func (s *run) alerts() error {
	if err := s.app.EvaluateProject(s.ctx, s.project.ID); err != nil {
		return err
	}
	all, err := s.q.ListProjectAlerts(s.ctx, s.project.ID)
	if err != nil {
		return err
	}
	for _, a := range all {
		if a.Status != "open" || storyAlert(a, s.head["SS"]) {
			continue
		}
		if err := s.post(s.pm, s.path+"/alerts/"+a.ID.String()+"/ack", nil); err != nil {
			return err
		}
	}
	return nil
}

// storyAlert is the Superstructure forecast overrun or a Floor 3 masonry
// labour line.
func storyAlert(a dbgen.Alert, ss uuid.UUID) bool {
	switch a.RuleType {
	case domain.RuleForecastOverrun:
		return a.ScopeType == domain.ScopeCostHead && a.ScopeID == ss
	case domain.RuleLabourOverrun:
		return strings.Contains(string(a.Metric), "Floor 3 · MS-01")
	}
	return false
}
