package views

// Week 5: trades, wage rates, labour norms, the labour plan and attendance.

type TradeRow struct {
	ID, Name, NameHi, Skill string
}

type WageRow struct {
	ID, Trade, Daily, From string
	Current                bool // the rate in force today
}

type NormRow struct {
	ID, Activity, Description, Unit, Trade, PerUnit, Source string
}

// ActivityRow is a BOQ item with its labour activity and split by area.
type ActivityRow struct {
	ItemID, Code, Description, Unit, Qty, Area string
	Activity                                   string
	Splits                                     string // "Floor 3: 130 · Floor 4: 120"
	CanSplit                                   bool   // only items without their own area
}

type SplitField struct {
	AreaID, Area, Qty string
}

type TradeForm struct {
	Name, NameHi, Skill string
	Errors              FormErrors
}

type WageForm struct {
	TradeID, Daily, From string
	Errors               FormErrors
}

type NormForm struct {
	Activity, Description, Unit, TradeID, PerUnit, Source string
	Errors                                                FormErrors
}

type LabourSetup struct {
	Project      ProjectItem
	Trades       []TradeRow
	Wages        []WageRow
	Norms        []NormRow
	Items        []ActivityRow
	TradeOpts    []Option
	ActivityOpts []Option
	TradeForm    TradeForm
	WageForm     WageForm
	NormForm     NormForm
	// The item whose split by area is being edited.
	SplitItem, SplitLabel string
	Splits                []SplitField
	SplitErrors           FormErrors
	Plan                  PlanStatus
	Saved, Error          string
}

// PlanStatus says when the plan was made and whether it is out of date.
type PlanStatus struct {
	Info   string // "" when no plan has been generated
	Lines  int
	Stale  bool
	Issues []string
}

// LabourRow compares planned and actual labour for one BOQ item and trade
// in one area.
type LabourRow struct {
	Item, Trade                         string
	PlannedQty, Done, DonePct           string
	Planned, Earned, Actual, Over       string
	OverBad                             bool // actual more than 10% above the plan for the work done
	PlannedCost, EarnedCost, ActualCost string
}

type LabourArea struct {
	Area  string
	Rows  []LabourRow
	Total LabourRow
}

type Labour struct {
	Project   ProjectItem
	ShowMoney bool
	Areas     []LabourArea
	Total     LabourRow
	Plan      PlanStatus
	Unpriced  string // man-days with no wage rate on their day
}

type AttendanceForm struct {
	ClientUUID, Date, AreaID, TradeID, ItemID, Headcount, ThekedarID string
	Errors                                                           FormErrors
}

type AttendanceRow struct {
	ID, Date, Area, Trade, Item, Headcount, Thekedar, By string
}

type Attendance struct {
	Project   ProjectItem
	CanDelete bool
	Form      AttendanceForm
	Areas     []Option
	Trades    []Option
	Items     []Option
	Thekedars []Option
	Rows      []AttendanceRow
	Saved     string
	Error     string
}
