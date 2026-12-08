package views

// Week 4: vendors, commitments, cost entries, progress and the cost report.

type VendorRow struct {
	ID, Name, Type, GSTIN, PAN, Phone string
}

type VendorForm struct {
	Name, Type, GSTIN, PAN, Phone string
	Errors                        FormErrors
}

type Vendors struct {
	Project ProjectItem
	Rows    []VendorRow
	Form    VendorForm
	Error   string
}

type CommitmentRow struct {
	ID, Ref, Kind, Date, Vendor, Head, Item, Description string
	Amount, Billed, Outstanding, Status                  string
}

type CommitmentForm struct {
	ClientUUID, Kind, RefNo, Date, VendorID, HeadID, ItemID string
	Description, Amount                                     string
	Errors                                                  FormErrors
}

type Commitments struct {
	Project ProjectItem
	Basis   string // "excl. GST" or "incl. GST"
	Rows    []CommitmentRow
	Form    CommitmentForm
	Vendors []Option
	Heads   []Option
	Items   []Option
	Open    string // total outstanding on open commitments
	Error   string
}

type CostEntryRow struct {
	ID, Date, Kind, Ref, Vendor, Head, Item, Area, Commitment, Description string
	Taxable, GST, TDS, Retention, Other, Net, Paid, By                     string
	AttachmentURL                                                          string
}

type CostEntryForm struct {
	ClientUUID, Kind, RefNo, RANo, Date                      string
	HeadID, ItemID, AreaID, CommitmentID, VendorID           string
	Description, Taxable, GSTRate, TDSRate, Retention, Other string
	Paid                                                     string
	Errors                                                   FormErrors
}

type CostEntries struct {
	Project     ProjectItem
	CanDelete   bool
	Basis       string
	Rows        []CostEntryRow
	Form        CostEntryForm
	Heads       []Option
	Items       []Option
	Areas       []Option
	Commitments []Option
	Vendors     []Option
	Saved       string // confirmation of the last entry
	Error       string
}

type MeasurementRow struct {
	ID, Date, Item, Area, Qty, Note, By string
}

type ItemDoneRow struct {
	Code, Description, Unit, Qty, Done, Pct string
}

type MeasurementForm struct {
	ClientUUID, ItemID, AreaID, Date, Qty, Note string
	Errors                                      FormErrors
}

type Progress struct {
	Project   ProjectItem
	CanDelete bool
	Rows      []MeasurementRow
	Items     []ItemDoneRow
	Form      MeasurementForm
	ItemOpts  []Option
	Areas     []Option
	Saved     string
	Error     string
}

// CostReportRow is one head of the cost report (report §2.2).
type CostReportRow struct {
	ID, Code, Name                         string
	Depth                                  int
	IsContingency, IsLeaf                  bool
	OB, RB, Committed, Actual, Outstanding string
	ETC, EAC, VAC                          string
	Consumed, Progress, Method             string
	Overrun                                bool
	OverrideNote                           string // "₹… by X on …: note"
}

type OverrideForm struct {
	ETC, Note string
	Errors    FormErrors
}

type CostReport struct {
	Project     ProjectItem
	Frozen      bool
	Basis       string
	Rows        []CostReportRow
	Total       CostReportRow
	CanOverride bool
	EditID      string // head whose forecast is being overridden
	Edit        OverrideForm
	Error       string
}

// ItemForecastRow is one BOQ item on a head's drill-down page.
type ItemForecastRow struct {
	Code, Description, Unit               string
	Qty, Done, Progress                   string
	Budget, Rate, Actual, UnitCost, Drift string
	Outstanding, ETC, EAC, VAC            string
	QtyBased, Overrun                     bool
}

type CostHeadDetail struct {
	Project ProjectItem
	Basis   string
	Head    CostReportRow
	Items   []ItemForecastRow
	Rest    string // how the part of the head outside measured items was forecast
	Entries []CostEntryRow
}
