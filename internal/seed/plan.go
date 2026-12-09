package seed

// The demo project's data (SEED_STORIES.md). Every figure is illustrative.
//
// How the five stories come out:
//  1. Superstructure: concrete is bought at ₹9,600/cum against ₹9,000 and
//     steel at ₹78,000/MT against ₹72,000. The quantity-based forecast turns
//     that into 1,150 × 600 + 120 × 6,000 = ₹14,10,000 over (7.05%).
//  2. Floor 3 masonry: the gang worked 18% more man-days than the norms
//     allow for the 110 cum done; every other line is within ±5%.
//  3. Plastering costs ₹252/sqm against ₹280, so it forecasts under budget.
//  4. ₹16,00,000 of the ₹40,00,000 contingency is transferred out: 40%.
//  5. The alert engine opens three alerts that are left for the owner: the
//     Superstructure forecast overrun and the two Floor 3 masonry lines.
//     Earthwork and Foundation are complete at 96–98% of their budgets, which
//     fires "budget used"; the PM has marked those as seen.

var areaNames = []string{"Basement/Foundation", "Stilt", "Floor 1", "Floor 2", "Floor 3", "Floor 4", "Terrace", "External"}

const areaBF = "Basement/Foundation"

type demoHead struct {
	code, name, nameHi string
	contingency        bool
}

var heads = []demoHead{
	{"PRE", "Preliminaries & site setup", "प्रारंभिक कार्य", false},
	{"EW", "Earthwork", "मिट्टी का काम", false},
	{"FD", "Foundation & substructure", "नींव", false},
	{"SS", "Superstructure RCC", "ढांचा (आरसीसी)", false},
	{"MS", "Masonry", "चिनाई", false},
	{"PL", "Plastering", "प्लास्टर", false},
	{"FL", "Flooring & tiling", "फर्श और टाइल", false},
	{"DW", "Doors, windows, glazing", "दरवाज़े, खिड़कियाँ", false},
	{"EL", "Electrical", "बिजली", false},
	{"PB", "Plumbing & sanitary", "प्लंबिंग", false},
	{"PT", "Painting & finishing", "पेंटिंग", false},
	{"LF", "Lift, fire-fighting, DG", "लिफ्ट, फायर, डीजी", false},
	{"EX", "External development", "बाहरी विकास", false},
	{"CT", "Contingency", "आकस्मिक", true},
}

// demoItem is a BOQ line. cost is what one unit actually costs (₹), which
// drives the bills; activity links it to the labour norms; split divides
// its quantity by area for the labour plan.
type demoItem struct {
	code, head, desc, unit string
	qty, rate              int64 // rate in ₹
	cost                   int64 // actual ₹ per unit
	area                   string
	activity               string
	split                  map[string]int64
}

var items = []demoItem{
	{code: "PRE-01", head: "PRE", desc: "Site setup, hoarding, site office, security and temporary services", unit: "LS", qty: 1, rate: 24_00_000, cost: 24_00_000},
	{code: "EW-01", head: "EW", desc: "Excavation in ordinary soil", unit: "cum", qty: 2400, rate: 300, cost: 290, area: areaBF, activity: "EXC"},
	{code: "EW-02", head: "EW", desc: "Backfilling with excavated earth and disposal of surplus", unit: "cum", qty: 2200, rate: 400, cost: 390, area: areaBF},
	{code: "FD-01", head: "FD", desc: "RCC M25 in raft and footings", unit: "cum", qty: 450, rate: 9000, cost: 9000, area: areaBF, activity: "RCC"},
	{code: "FD-02", head: "FD", desc: "PCC 1:4:8 below foundations", unit: "cum", qty: 120, rate: 6500, cost: 6500, area: areaBF, activity: "PCC"},
	{code: "FD-03", head: "FD", desc: "Reinforcement Fe 550D in foundations", unit: "MT", qty: 40, rate: 72_000, cost: 72_000, area: areaBF, activity: "REBAR"},
	{code: "FD-04", head: "FD", desc: "Waterproofing of raft and retaining walls", unit: "LS", qty: 1, rate: 2_90_000, cost: 2_90_000, area: areaBF},
	{code: "SS-01", head: "SS", desc: "RCC M25 in columns, beams and slabs", unit: "cum", qty: 1150, rate: 9000, cost: 9600, activity: "RCC",
		split: map[string]int64{"Stilt": 230, "Floor 1": 210, "Floor 2": 210, "Floor 3": 210, "Floor 4": 210, "Terrace": 80}},
	{code: "SS-02", head: "SS", desc: "Reinforcement Fe 550D", unit: "MT", qty: 120, rate: 72_000, cost: 78_000, activity: "REBAR",
		split: map[string]int64{"Stilt": 24, "Floor 1": 22, "Floor 2": 22, "Floor 3": 22, "Floor 4": 22, "Terrace": 8}},
	{code: "SS-03", head: "SS", desc: "Shuttering to columns, beams and slabs", unit: "sqm", qty: 10_100, rate: 100, cost: 100, activity: "SHUTTER",
		split: map[string]int64{"Stilt": 2000, "Floor 1": 1850, "Floor 2": 1850, "Floor 3": 1850, "Floor 4": 1850, "Terrace": 700}},
	{code: "MS-01", head: "MS", desc: "Brickwork 230 mm in CM 1:6", unit: "cum", qty: 650, rate: 7000, cost: 7020, activity: "BRICK",
		split: map[string]int64{"Stilt": 50, "Floor 1": 150, "Floor 2": 150, "Floor 3": 150, "Floor 4": 150}},
	{code: "MS-02", head: "MS", desc: "Half-brick partition walls 115 mm", unit: "sqm", qty: 1000, rate: 250, cost: 250},
	{code: "PL-01", head: "PL", desc: "12 mm internal plaster 1:6", unit: "sqm", qty: 14_000, rate: 280, cost: 252, activity: "PLASTER",
		split: map[string]int64{"Stilt": 1000, "Floor 1": 3250, "Floor 2": 3250, "Floor 3": 3250, "Floor 4": 3250}},
	{code: "PL-02", head: "PL", desc: "Drip course and plaster bands", unit: "rmt", qty: 800, rate: 100, cost: 100},
	{code: "FL-01", head: "FL", desc: "Vitrified tiles 600×600", unit: "sqm", qty: 3000, rate: 1600, cost: 1600, activity: "TILE",
		split: map[string]int64{"Floor 1": 750, "Floor 2": 750, "Floor 3": 750, "Floor 4": 750}},
	{code: "FL-02", head: "FL", desc: "Kota stone in stairs, stilt and lobbies", unit: "sqm", qty: 1000, rate: 1600, cost: 1600},
	{code: "DW-01", head: "DW", desc: "Doors, windows and glazing", unit: "LS", qty: 1, rate: 48_00_000, cost: 48_00_000},
	{code: "EL-01", head: "EL", desc: "Electrical wiring, fittings and panels", unit: "LS", qty: 1, rate: 56_00_000, cost: 56_00_000},
	{code: "PB-01", head: "PB", desc: "Plumbing, sanitary fittings and drainage", unit: "LS", qty: 1, rate: 48_00_000, cost: 48_00_000},
	{code: "PT-01", head: "PT", desc: "Acrylic emulsion, 2 coats", unit: "sqm", qty: 16_000, rate: 120, cost: 120, activity: "PAINT",
		split: map[string]int64{"Floor 1": 4000, "Floor 2": 4000, "Floor 3": 4000, "Floor 4": 4000}},
	{code: "PT-02", head: "PT", desc: "External texture paint", unit: "sqm", qty: 5200, rate: 400, cost: 400},
	{code: "LF-01", head: "LF", desc: "Lift, fire-fighting and DG set", unit: "LS", qty: 1, rate: 56_00_000, cost: 56_00_000},
	{code: "EX-01", head: "EX", desc: "External development: roads, drains, boundary wall, landscaping", unit: "LS", qty: 1, rate: 40_00_000, cost: 40_00_000},
	{code: "CT-01", head: "CT", desc: "Contingency", unit: "LS", qty: 1, rate: 40_00_000, cost: 40_00_000},
}

// task is work done on an item in an area, spread evenly over weeks
// [from, to] counted from the project's first Monday. done is in
// thousandths of the item's unit (1 LS = 1000). factor is actual ÷
// planned man-days; 0 means "close to the norm" (a deterministic 0.95–1.04).
type task struct {
	item, area string
	done       int64
	from, to   int
	factor     float64
}

const weeks = 26 // six months of site work

var tasks = []task{
	{item: "PRE-01", done: 750, from: 0, to: 25},
	{item: "EW-01", area: areaBF, done: 2400_000, from: 0, to: 3},
	{item: "FD-02", area: areaBF, done: 120_000, from: 3, to: 4},
	{item: "FD-01", area: areaBF, done: 450_000, from: 4, to: 8},
	{item: "FD-03", area: areaBF, done: 40_000, from: 4, to: 8},
	{item: "FD-04", area: areaBF, done: 1000, from: 6, to: 8},
	{item: "EW-02", area: areaBF, done: 2200_000, from: 8, to: 10},

	{item: "SS-01", area: "Stilt", done: 230_000, from: 8, to: 11},
	{item: "SS-02", area: "Stilt", done: 24_000, from: 8, to: 11},
	{item: "SS-03", area: "Stilt", done: 2000_000, from: 8, to: 11},
	{item: "SS-01", area: "Floor 1", done: 210_000, from: 12, to: 14},
	{item: "SS-02", area: "Floor 1", done: 22_000, from: 12, to: 14},
	{item: "SS-03", area: "Floor 1", done: 1850_000, from: 12, to: 14},
	{item: "SS-01", area: "Floor 2", done: 210_000, from: 15, to: 17},
	{item: "SS-02", area: "Floor 2", done: 22_000, from: 15, to: 17},
	{item: "SS-03", area: "Floor 2", done: 1850_000, from: 15, to: 17},
	// Floor 3 slows down over Diwali and Chhath.
	{item: "SS-01", area: "Floor 3", done: 155_000, from: 18, to: 25},
	{item: "SS-02", area: "Floor 3", done: 16_000, from: 18, to: 25},
	{item: "SS-03", area: "Floor 3", done: 1370_000, from: 18, to: 25},

	{item: "MS-01", area: "Stilt", done: 50_000, from: 12, to: 13},
	{item: "MS-01", area: "Floor 1", done: 150_000, from: 15, to: 17},
	{item: "MS-01", area: "Floor 2", done: 150_000, from: 18, to: 20},
	// A new gang after the festivals: 18% over the norms.
	{item: "MS-01", area: "Floor 3", done: 110_000, from: 21, to: 25, factor: 1.18},
	{item: "MS-02", done: 600_000, from: 18, to: 25},

	{item: "PL-01", area: "Floor 1", done: 3250_000, from: 18, to: 21},
	{item: "PL-01", area: "Floor 2", done: 2000_000, from: 22, to: 25},
	{item: "FL-01", area: "Floor 1", done: 750_000, from: 20, to: 22},
	{item: "FL-01", area: "Floor 2", done: 750_000, from: 23, to: 25},
	{item: "PT-01", area: "Floor 1", done: 800_000, from: 24, to: 25},

	{item: "EL-01", done: 650, from: 6, to: 25},
	{item: "PB-01", done: 650, from: 6, to: 25},
	{item: "DW-01", done: 350, from: 16, to: 25},
	{item: "LF-01", done: 250, from: 20, to: 23},
	{item: "EX-01", done: 100, from: 22, to: 25},
}

// Trades and daily wages (SEED_STORIES.md), in force from the start.
var wages = map[string]int64{
	"Mason": 1000, "Carpenter": 1000, "Bar bender": 950, "Electrician": 1000, "Plumber": 1000,
	"Painter": 900, "Welder": 1000, "Beldar": 750, "Bhisti": 750,
}

type demoVendor struct{ key, name, typ string }

var vendors = []demoVendor{
	{"earth", "Yadav Earthmovers", "contractor"},
	{"rmc", "Gurugram Ready-Mix Concrete", "supplier"},
	{"steel", "Aggarwal Steel Traders", "supplier"},
	{"proof", "Shield Waterproofing Co.", "contractor"},
	{"shutter", "Vishwakarma Shuttering Works", "contractor"},
	{"material", "Shiv Building Materials", "supplier"},
	{"thekedar", "Ramesh Kumar (Thekedar)", "thekedar"},
	{"tiles", "Delhi Tiles & Sanitary", "supplier"},
	{"paint", "Rangoli Painters", "contractor"},
	{"elec", "Bright Electricals", "contractor"},
	{"plumb", "Jal Plumbing Works", "contractor"},
	{"doors", "Aluform Doors & Windows", "contractor"},
	{"lift", "Vertex Elevators", "contractor"},
	{"external", "Green Earth Landscapes", "contractor"},
}

// billing says who bills an item and how. material is the share (in %) a
// supplier bills, the rest goes to the thekedar as labour.
type billing struct {
	vendor   string
	kind     string // bill, ra_bill or expense
	gst, tds string
	ret      string
	material int64  // % billed by "material" when the thekedar bills the rest
	po       bool   // ordered month by month on a purchase order
	order    string // a work order covering the whole item
}

var billings = map[string]billing{
	"PRE-01": {kind: "expense", gst: "0", tds: "0", ret: "0"},
	"EW-01":  {vendor: "earth", kind: "ra_bill", gst: "18", tds: "2", ret: "5"},
	"EW-02":  {vendor: "earth", kind: "ra_bill", gst: "18", tds: "2", ret: "5"},
	"FD-01":  {vendor: "rmc", kind: "bill", gst: "18", tds: "0.1", ret: "0"},
	"FD-02":  {vendor: "rmc", kind: "bill", gst: "18", tds: "0.1", ret: "0"},
	"FD-03":  {vendor: "steel", kind: "bill", gst: "18", tds: "0.1", ret: "0", po: true},
	"FD-04":  {vendor: "proof", kind: "ra_bill", gst: "18", tds: "2", ret: "5"},
	"SS-01":  {vendor: "rmc", kind: "bill", gst: "18", tds: "0.1", ret: "0"},
	"SS-02":  {vendor: "steel", kind: "bill", gst: "18", tds: "0.1", ret: "0", po: true},
	"SS-03":  {vendor: "shutter", kind: "ra_bill", gst: "18", tds: "2", ret: "5", order: "WO-SH-01"},
	"MS-01":  {vendor: "thekedar", kind: "ra_bill", gst: "0", tds: "1", ret: "5", material: 60},
	"MS-02":  {vendor: "thekedar", kind: "ra_bill", gst: "0", tds: "1", ret: "5", material: 60},
	"PL-01":  {vendor: "thekedar", kind: "ra_bill", gst: "0", tds: "1", ret: "5", material: 45},
	"FL-01":  {vendor: "tiles", kind: "bill", gst: "18", tds: "0.1", ret: "0"},
	"PT-01":  {vendor: "paint", kind: "ra_bill", gst: "18", tds: "2", ret: "5"},
	"EL-01":  {vendor: "elec", kind: "ra_bill", gst: "18", tds: "2", ret: "5"},
	"PB-01":  {vendor: "plumb", kind: "ra_bill", gst: "18", tds: "2", ret: "5"},
	"DW-01":  {vendor: "doors", kind: "ra_bill", gst: "18", tds: "2", ret: "5"},
	"LF-01":  {vendor: "lift", kind: "bill", gst: "18", tds: "2", ret: "0"},
	"EX-01":  {vendor: "external", kind: "ra_bill", gst: "18", tds: "2", ret: "5"},
}

// headExpense is cost booked on a head, not an item: the reason the head
// needed money from contingency.
type headExpense struct {
	head, desc string
	week       int
	rupees     int64
}

var headExpenses = []headExpense{
	{"EW", "Rock at 2.5 m: chiselling and breaker hire", 2, 5_50_000},
	{"FD", "Dewatering during raft work (monsoon)", 6, 8_00_000},
}

type transfer struct {
	ref, to, reason string
	rupees          int64
}

// Contingency drawn: 16 of 40 lakh = 40%.
var transfers = []transfer{
	{"T-01", "EW", "Rock met at 2.5 m depth: chiselling and breaker hire", 6_00_000},
	{"T-02", "FD", "Dewatering through the monsoon for raft work", 10_00_000},
}
