package views

// KPI is one stat tile on a dashboard.
type KPI struct {
	Label, Value, Note string
	Tone               string // "", "bad", "good"
	TestID             string
}

// ChartTable is a chart's data as a table: the accessible view of the
// chart, and what the PDF and tests read.
type ChartTable struct {
	Head []string
	Rows [][]string
}

// Chart is an ECharts chart: Option is its JSON option, built on the server.
type Chart struct {
	ID, Title, Note string
	Option          string
	Height          int // px
	Table           ChartTable
	Empty           string // shown instead of the chart when there is no data
}

// AttentionItem is an open alert on the dashboard.
type AttentionItem struct {
	Level, Title, Why, Link string
}

// HeadLine is a cost head that is forecast over or under its budget.
type HeadLine struct {
	Code, Name, VAC, Pct, Link string
	Over                       bool
}

// Dashboard is the owner dashboard of one project (report §4.5 charts 2–8).
type Dashboard struct {
	Project  ProjectItem
	AsOf     string
	Basis    string
	Frozen   bool
	KPIs     []KPI
	Open     []AttentionItem
	Seen     int
	Overruns []HeadLine
	Savings  []HeadLine
	Charts   []Chart
	// The two progress rings: work done (earned against the item budget)
	// and budget spent (actual against the revised budget), 0–100.
	WorkDonePct, SpentPct     float64
	WorkDoneLabel, SpentLabel string
}

// PortfolioRow is one project on the portfolio page (chart 1).
type PortfolioRow struct {
	ID, Code, Name, Location   string
	RB, EAC, VAC, Progress     string
	Over                       bool
	OpenAlerts, OpenAlertsNote string
	HasBudget                  bool
}

// Portfolio is the owner's view across projects.
type Portfolio struct {
	KPIs []KPI
	Rows []PortfolioRow
}

// MonthlyReport is the printable Monthly Cost Report (the PDF).
type MonthlyReport struct {
	Dashboard
	Month     string
	Generated string
	Rows      []CostReportRow
	Total     CostReportRow
	Alerts    []AlertRow
}
