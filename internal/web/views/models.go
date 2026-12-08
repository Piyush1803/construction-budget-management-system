package views

import "github.com/a-h/templ"

// FormErrors maps a field name to its message. The key "" is a form-wide error.
type FormErrors map[string]string

// Option is one <option> of a select.
type Option struct {
	Value string
	Label string
}

// ProjectForm holds the create/edit project form values as typed.
type ProjectForm struct {
	Code, Name, Location string
	StartDate, EndDate   string // yyyy-mm-dd
	BudgetBasis, Status  string
	Errors               FormErrors
}

// CostHeadRow is one cost head in tree order.
type CostHeadRow struct {
	ID, Code, Name, NameHi         string
	WarnPct, HighPct, TolerancePct string
	IsContingency                  bool
	Depth                          int
	BOQTotal                       string
	First, Last                    bool // among its siblings, for the move buttons
}

type CostHeadForm struct {
	ParentID, Code, Name, NameHi   string
	WarnPct, HighPct, TolerancePct string
	IsContingency                  bool
	Errors                         FormErrors
}

// CostHeads is the cost-head page and its HTMX section.
type CostHeads struct {
	Project ProjectItem
	CanEdit bool
	Rows    []CostHeadRow
	EditID  string // row shown as an inline form
	Edit    CostHeadForm
	New     CostHeadForm
	Parents []Option // top-level heads, for "add a sub-head"
	Total   string
	Error   string
}

type AreaRow struct {
	ID, Name    string
	Depth       int
	First, Last bool
}

type AreaForm struct {
	ParentID, Name string
	Errors         FormErrors
}

type Areas struct {
	Project ProjectItem
	CanEdit bool
	Rows    []AreaRow
	EditID  string
	Edit    AreaForm
	New     AreaForm
	Parents []Option // areas that may take a child (depth < 2)
	Error   string
}

type BOQRow struct {
	ID, Code, Description, Unit string
	Qty, Rate, Amount           string
	Area, DsrRef                string
}

type BOQGroup struct {
	Head     string
	Subtotal string
	Items    []BOQRow
}

type BOQForm struct {
	CostHeadID, AreaID, Code, Description string
	Unit, Qty, Rate, DsrRef               string
	Errors                                FormErrors
}

type BOQ struct {
	Project ProjectItem
	CanEdit bool
	Groups  []BOQGroup
	EditID  string
	Edit    BOQForm
	New     BOQForm
	Heads   []Option
	Areas   []Option
	Total   string
	Error   string
}

type AuditRow struct {
	At, User, Action, Entity, Summary, Reason string
}

// hxPost makes a form or button post with HTMX and swap target with the answer.
func hxPost(url, target string) templ.Attributes {
	return templ.Attributes{"hx-post": url, "hx-target": target, "hx-swap": "outerHTML"}
}

func hxGet(url, target string) templ.Attributes {
	return templ.Attributes{"hx-get": url, "hx-target": target, "hx-swap": "outerHTML"}
}

const (
	inputClass = "mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-base"
	btnPrimary = "min-h-11 rounded-md bg-slate-900 px-4 py-2 text-white hover:bg-slate-700"
	btnSecond  = "min-h-11 rounded-md border border-slate-300 bg-white px-3 py-2 hover:bg-slate-100"
	btnSmall   = "min-h-11 min-w-11 rounded-md border border-slate-300 bg-white px-2 py-1 text-sm hover:bg-slate-100"
	btnDanger  = "min-h-11 min-w-11 rounded-md border border-red-300 bg-white px-2 py-1 text-sm text-red-700 hover:bg-red-50"
)

func indent(depth int) string {
	switch depth {
	case 0:
		return "px-4"
	case 1:
		return "pl-8 pr-4"
	default:
		return "pl-12 pr-4"
	}
}
