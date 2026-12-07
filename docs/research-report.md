# Construction Budget & Labour Management System for an Indian Builder: Research Report and Build Plan (Go)

Build a narrow, custom "cost-control cockpit" rather than a general construction ERP. That means one shared place for budget, commitments, actuals, forecast and labour per cost head. It should have forecast-based overrun alerts and owner-grade charts, built as a Go monolith (net/http + templ + HTMX + PostgreSQL via pgx/sqlc). A one-person team can demo it in about 8 part-time weeks.

> **Important sourcing caveat.** I had no live web access for this research: no web search or page-fetch tool was available. Market prices, tax rates, wage notifications, labour constants and library versions below come from background knowledge that was accurate up to about mid-2025. **Treat every such figure as unverified and possibly more than 12 months old.** Each is marked ⚠ where it matters. Section 7 gives the exact checklist of what to verify, and where, before you put any number in front of the client. The architecture, domain logic, schema and plan do not depend on these figures and can be used as written.

## TL;DR
- **Position it as a custom layer, not a Procore competitor.** Indian site apps (Powerplay, Onsite) are cheap and good at site entries but weak at owner-level forecasting. Global tools (Procore, Autodesk Build, Primavera) are expensive, Western-workflow and heavy for a mid-sized NCR builder. The gap you fill is the client's own cost heads + BOQ + forecast-at-completion + labour-cost-by-area + clear alerts, in their language and their Excel formats.
- **The MVP is cost heads → BOQ/budget → commitments → actuals → forecast (EAC) → alerts → dashboard/reports, plus labour planning (quantity × labour constant × wage) vs attendance.** Seed it with a believable G+4 Gurugram residential project of about ₹8 crore so the demo feels real on day one.
- **Stack: Go 1.2x stdlib router (or chi), templ + HTMX + ECharts, PostgreSQL with pgx v5 + sqlc + goose, River (or a simple ticker with an advisory lock) for alert jobs, excelize for Excel, and Gotenberg/Chromium or maroto for PDF.** Store money as int64 paise. Ship as one Docker container + Postgres on a small Mumbai-region VPS. Plan about 8 weeks at ~10–12 h/week to the demo.

---

## 1. Market summary and positioning

### 1.1 Competitor table (⚠ prices unverified, from mid-2025 knowledge; re-check before quoting)

| Product | Budget / cost control | Labour | Alerts / reporting | Target size | Indicative pricing ⚠ | Gaps for a mid-sized Indian builder |
|---|---|---|---|---|---|---|
| **Procore** (US) | Strong: budget, commitments, change orders, forecasting | Timesheets, crews (US-style) | Rich dashboards, Analytics add-on | Mid–large GCs/owners | Quote-based, priced on annual construction volume; typically tens of thousands of USD/yr | Very expensive in INR terms; US contract model (no RA bills, thekedar, BOCW, GST/TDS); heavy training |
| **Autodesk Build** (ACC) | Cost management module (budget, contracts, change orders) | Limited | Insight dashboards | Mid–large, BIM-centric | Roughly USD 1,000+/user/yr or project-based unlimited-user plans | BIM-first; overkill for builders who run on Excel and WhatsApp |
| **Buildertrend** (US) | Budgets, POs, job costing | Time clock | Reports | US home builders/remodelers | Roughly USD 199–499+/month | US-specific (QuickBooks, US taxes); little India presence |
| **Oracle Primavera P6 / Unifier / Aconex** | P6 = scheduling/EVM; Unifier = cost controls; Aconex = document control | Resource loading in P6 | Enterprise reporting | Large developers, infra, PMCs | Enterprise quote | Needs planning engineers; the cost/time to configure is far beyond a mid-sized builder |
| **Fieldwire** (Hilti) | Minimal (task/punch focus) | Minimal | Task reports | Field teams, any size | Free basic tier; paid roughly USD 39–89/user/month | Not a cost tool |
| **Powerplay** (India) | Material, petty cash, basic expenses | Strong attendance & labour payments | Site reports, photos | Small–mid Indian contractors/builders | Freemium; paid plans reportedly low thousands of INR/user/yr | Site-entry tool; weak on BOQ-level budget, commitments, EAC forecasting and owner-level variance |
| **Onsite (onsiteteams)** (India) | Party ledgers, BOQ, budget vs actual, material | Attendance + payroll | Reports, dashboards | Small–mid Indian contractors/builders | Plans reportedly ~₹8,000–25,000+/yr ⚠ | Generic cost heads; limited forecast/EAC logic and alerting; you adapt to their model |
| **Indian construction ERPs** (StrategicERP, Highrise, BuildSupply, Zepth, etc.) | Full ERP: BOQ, procurement, accounting, sales/CRM | Varies | Varies | Mid–large developers | Quote-based, multi-lakh implementations typical | Long implementations, consultants, rigid workflows; the builder pays for modules it does not use |

**Typical complaints from Indian users** (⚠ from general knowledge of app-store/G2-style reviews and industry commentary, not freshly sampled; validate by reading 30–50 recent Play Store reviews of Powerplay and Onsite):
- Site staff don't keep entering data after the first month. Adoption dies when the app needs too many fields.
- Sync problems and crashes on low-end Android phones and weak connectivity.
- Paywalls and upgrade pressure; per-user pricing punishes adding supervisors.
- English-only screens for supervisors who are more comfortable in Hindi.
- Owners still rebuild everything in Excel, because the app's categories don't match their cost heads or their accountant's format.
- Global tools are seen as "too complex" and "made for American contracts".

### 1.2 Build vs buy, and positioning
**When buying is better:** if the client only wants attendance and material entries, Powerplay or Onsite at a few thousand rupees a year will beat any custom build on cost. Say so honestly. It builds trust.

**When custom wins (likely this client):**
1. Cost heads/departments must be **their** structure, nested and editable.
2. Owners want **forecast-based** answers ("Will structure finish over budget?"), not just spend-to-date.
3. **Labour cost by area/activity** from norms is rarely done well by off-the-shelf apps.
4. Integration with their Excel BOQs and accountant formats (Tally exports later).
5. They own the data and the roadmap, and there are no per-seat fees.

**Positioning line for the demo:** "Your budget, your cost heads, your sites — one screen that tells you, every morning, which department will finish over budget and by how much, and what the labour on each floor is costing you." Do not pitch it as "an ERP". Pitch it as a **cost-control cockpit** that can later absorb site entry (attendance, bills via photo).

---

## 2. Domain primer (for implementation)

### 2.1 How budgets are structured
- **Project → Cost head (department) → sub-head/work package → BOQ item.** Example: Superstructure → RCC slabs → "RCC M25 in slabs, per cum".
- **BOQ item fields:** code, description, unit (cum, sqm, rmt, kg, MT, nos, LS), quantity, rate, amount, and an optional reference to a schedule item (e.g. CPWD DSR item number).
- **Rate sources:** CPWD **DSR** (Delhi Schedule of Rates) and its companion **DAR** (Delhi Analysis of Rates) are the reference in NCR. The latest edition I can confirm is DSR/DAR 2023 ⚠ (check for a 2025 edition). States publish their own SORs (e.g. Haryana PWD HSR). Private builders use market rates but often benchmark against DSR.
- **Rate analysis** = materials + labour + machinery + water charges + contractor's overheads and profit (CPWD analyses typically add about 15% CP&OH ⚠), per unit.
- **Typical cost heads** (make them editable seed data): Preliminaries/site setup; Earthwork; Foundation/substructure; Superstructure RCC (concrete, steel, shuttering); Masonry; Plastering; Flooring & tiling; Doors/windows/glazing; Waterproofing; Electrical; Plumbing & sanitary; Fire-fighting; Lifts; HVAC/DG; Painting & finishing; External development (roads, drains, landscaping, boundary wall); Approvals & statutory; Consultants; Contingency.
- **Variations/change orders:** extra items, quantity deviations, client-driven spec changes. Keep them as separate records that adjust the **revised budget**. Never overwrite the original budget.

### 2.2 Cost-control formulas (implement exactly)

For each BOQ item, cost head and project:

| Term | Definition |
|---|---|
| **Original Budget (OB)** | Approved baseline |
| **Revised Budget (RB)** | OB + Σ approved variations + contingency transfers in − transfers out |
| **Committed (C)** | Σ open PO/work-order/contractor-agreement values (net of cancellations) |
| **Actual (A)** | Σ certified bills (RA bills, invoices) + direct wages + petty expenses, **basis = certified/booked, not paid** (track paid separately for cash flow) |
| **Committed-not-yet-billed** | C − A_against_commitments |
| **Estimate to Complete (ETC)** | Default = max(RB − A, committed-not-yet-billed); user may override with a manual forecast and note |
| **Estimate at Completion (EAC / Forecast Final Cost)** | A + ETC |
| **Variance at Completion (VAC)** | RB − EAC (negative = overrun) |
| **% Consumed** | (A + committed-not-yet-billed) / RB |
| **% Physical progress** | Measured quantity done / BOQ quantity (from measurement entries) |

**Quantity-based forecast (more powerful, use for BOQ items with measurements):** EAC_item = A + (BOQ_qty − qty_done) × current_unit_cost, where current_unit_cost = A / qty_done once qty_done is above about 10% of the total, to avoid noise. This catches the classic Indian overrun: rates creeping up (steel, cement, labour) while quantities look fine.

**Earned Value (offer as a v1.5 toggle, not core):** PV = planned % × budget by date; EV = physical % × budget; AC = actual. CPI = EV/AC; SPI = EV/PV; EAC = BAC/CPI. In practice, mid-sized Indian builders rarely keep a resource-loaded baseline schedule, so PV/SPI will be weak. **CPI from measured progress, however, is practical and valuable.** Show CPI per cost head; show SPI only when the client supplies planned dates per work package.

**Contingency:** a separate cost head. Transfers out of it are logged as budget transfers with approver and reason. Alert when contingency drawn exceeds 50% while project progress is below 50%.

### 2.3 Alert design (avoid alert fatigue)
Rules, evaluated per cost head and per project:
1. **Consumption thresholds:** (A + open commitments)/RB crosses **80% (warning)**, **95% (high)**, **100% (critical)**. These are configurable per cost head.
2. **Forecast overrun:** EAC > RB × (1 + tolerance), default tolerance 2%. This is the most important alert. It fires *before* the money is spent.
3. **Burn vs progress:** % consumed − % physical progress > 15 points (spending faster than building).
4. **Rate drift:** current unit cost of a BOQ item > budgeted rate by more than 10% after at least 10% quantity is done.
5. **Labour overrun:** actual man-days on an activity/area > planned man-days × 1.1 at the same progress.
6. **Commitment over budget:** a new PO/work order would push committed above RB. Show it as a blocking warning at entry time.

Anti-fatigue rules:
- **Fire once per level** using a dedupe key (rule, scope, level).
- **Escalate only upward.**
- **Auto-resolve** when the metric drops back below the threshold minus a hysteresis margin of 2 points.
- **Daily digest** email for warnings; **immediate** email only for critical and forecast-overrun alerts.
- **Routing:**
  - Site supervisor: none, or labour only.
  - Project manager: all alerts for their projects.
  - Owner/director: critical and forecast alerts plus a weekly digest.
- Every alert links to a drill-down page that shows *why* (the numbers and the top contributing entries).

### 2.4 Labour estimation and tracking

**Method:** planned man-days per activity = BOQ quantity × labour constant (man-days per unit) per trade. Planned labour cost = Σ man-days × trade daily wage. Plan per **area** (Block/Tower → Floor → Zone) × **activity**.

**Illustrative labour constants** (⚠ approximate, in the style of IS 7272 (Part 1) and CPWD DAR; **must be verified against DAR 2023 before the client sees them**; label them "editable defaults" in the UI):

| Activity (unit) | Mason / skilled | Beldar / mazdoor (unskilled) | Others |
|---|---|---|---|
| Excavation, ordinary soil, up to 1.5 m (cum) | – | 0.40 | – |
| PCC 1:4:8 (cum) | 0.10 | 1.60 | bhisti 0.70 ⚠ |
| RCC concrete in slab/beam, excluding steel & shuttering (cum) | 0.17 | 2.00 | bhisti 0.90 ⚠ |
| Reinforcement cutting/bending/binding (MT) | bar bender 6.0 ⚠ | 6.0 ⚠ | – |
| Shuttering, slabs (sqm) | carpenter 0.25 ⚠ | 0.25 ⚠ | – |
| Brickwork in CM 1:6 (cum) | 0.70 | 1.10 | – |
| 12 mm cement plaster (sqm) | 0.08 | 0.08 | – |
| Vitrified tile flooring (sqm) | 0.12 | 0.10 | – |
| Painting, 2 coats acrylic emulsion (sqm) | painter 0.025 | 0.02 | – |

**Trades to seed:** Mason (skilled), Carpenter/shuttering (skilled), Bar bender (skilled), Electrician (skilled), Plumber (skilled), Painter (semi-skilled/skilled), Welder/fabricator (skilled), Helper/Beldar/Mazdoor (unskilled), Bhisti/water carrier (unskilled, mostly legacy in DAR).

**Wages:**
- The legal floor is the state minimum wage, revised half-yearly with DA in Delhi (April/October).
- For reference, Delhi's Oct 2024 notification was about **₹695/day unskilled, ~₹767 semi-skilled, ~₹843 skilled** ⚠. These are definitely stale by Dec 2026; fetch the latest from labour.delhi.gov.in.
- Haryana (Gurugram) rates are lower and revised half-yearly ⚠.
- NCR **market** rates paid via thekedars are usually above the minimum. Model wages as **per-project, per-trade, effective-dated** rates so the client enters their real rates.

**Labour models:**
- **Thekedar (labour contractor) piece-rate:** e.g. ₹/sqft for brickwork labour, or "labour-only" contracts per floor. This is a *commitment* with RA bills.
- **Daily-wage/direct muster roll:** attendance × wage.
- Support both. Labour cost on an area/activity = labour-contract bills allocated + direct wages allocated.

**Attendance practice:**
- A supervisor or thekedar's munshi keeps a paper muster or WhatsApp photo.
- Apps capture headcount per trade per day, sometimes per worker with photo or geo-tag.
- For the MVP, capture **headcount by trade by area/activity per day** (fast to enter). Per-worker attendance with wages and advances is v2.

### 2.5 Indian business context (⚠ verify current rates)
- **GST:**
  - Works contracts generally 18%; certain government/affordable-housing works contracts were at 12%.
  - Sale of residential apartments: 5% without ITC, or 1% for affordable housing.
  - The **Sept 2025 GST rationalisation** reportedly cut cement from 28% to 18% and removed or reshaped most of the 12% slab ⚠.
  - **Implementation:** store `taxable_amount`, `gst_rate`, `gst_amount` separately on every bill. Budget comparisons should use a per-project setting of **inclusive or exclusive of GST**. A builder selling residential units under the 5%-no-ITC scheme usually cannot claim ITC, so **GST is a real cost: default to GST-inclusive budgets for such builders.**
- **TDS on contractor payments:** Section 194C, 1% to individuals/HUF and 2% to others, with thresholds of ₹30,000 per payment and ₹1,00,000 per year ⚠. The Income-tax Act 2025 (effective 1 April 2026) renumbers sections ⚠. Store the TDS rate and amount on payments; don't hard-code section numbers.
- **Retention money:** typically 5–10% held from RA bills and released after the defect liability period. Track `retention_held` as a liability; it is part of actual cost but not yet paid.
- **RA bills (running account bills):** cumulative, measurement-based bills (this bill = cumulative to date − previous). Support RA bill number, cumulative quantity per BOQ item, deductions (TDS, retention, advances recovered, material issued to contractor, BOCW cess if deducted).
- **Measurement Book (MB):** the record of measured quantities. In the MVP, "progress measurements" per BOQ item per area per date stand in for it.
- **Material reconciliation:** theoretical consumption (e.g. cement bags per cum by mix) vs issued. Wastage norms (often 2–5% for steel/cement ⚠) are a v2 feature.
- **Price volatility:** steel and cement swings are the main overrun driver. The rate-drift alert and an optional "price escalation" cost line address this.
- **BOCW welfare cess:** 1% of the cost of construction (excluding land), payable to the state BOCW Board. Often deducted from contractor bills or paid by the builder on project cost. Model it as an auto-calculated line (1% × construction actuals) under "Statutory" so it never surprises the owner.
- **RERA:** Section 4(2)(l)(D) requires that 70% of amounts realised from allottees be kept in a separate account and withdrawn in proportion to completion, certified by an engineer, architect and CA. **Support it lightly:** project-wise accounting is already native. A v2 "RERA withdrawal workings" report (cost incurred to date vs estimated total cost, % completion) is a strong upsell, because the EAC you already compute is exactly the "estimated cost of project" the CA certificate needs.

### 2.6 Reports and charts by persona
- **Owner/director:**
  - Portfolio table (project, RB, EAC, VAC, % progress, alerts).
  - Top 10 overruns.
  - Budget vs actual vs forecast bar by cost head.
  - Monthly cash-out vs plan (S-curve).
  - Labour cost trend.
- **Project manager:**
  - Cost-head drill-down (OB → RB → C → A → EAC).
  - Commitments register.
  - RA bill status.
  - Labour histogram (planned vs actual man-days per week by trade).
  - Area × activity labour heat-map.
  - Variation register.
- **Site supervisor:**
  - Today's entry screen: attendance by trade, progress quantity, expense photo.
  - Their own last 7 days.
- **Exports:** Excel (every table) and PDF (Monthly Cost Report: cover, summary KPIs, cost-head table, charts, top overruns, alerts log).

### 2.7 Data-entry realities
- Supervisors use mid-range Android phones and patchy 4G. Pages must be light (HTMX partials, no big JS bundle), use large tap targets, and post short forms.
- Offline-first is **v2** (a PWA with a background-sync queue). The MVP should tolerate a retry: forms are idempotent with a client-generated UUID.
- Bilingual UI: Hindi/English labels through a simple i18n map. Trade and cost-head names should carry a `name_hi` field.
- BOQs arrive as messy Excel files. The import must be column-mapping based (user selects which column is qty/rate/unit) with a preview and row-level errors.
- Bills arrive as photos. Allow an attachment upload in the MVP; AI extraction is v2.

---

## 3. MVP scope for the client demo

### 3.1 In scope (demo)
1. **Auth & roles:** Owner, Project Manager, Site Supervisor (plus Admin). Project-level membership.
2. **Projects:** multiple projects, each with areas (Tower/Block → Floor).
3. **Customizable cost heads:** a tree (2 levels) with seed defaults, editable, reorderable, with per-head alert thresholds.
4. **BOQ/budget import from Excel:** column mapping, preview, validation, and an export template. Manual edit is also supported.
5. **Variations & budget transfers:** these produce the revised budget.
6. **Commitments:** work orders/POs/labour contracts against cost heads and BOQ items.
7. **Actuals:** bills/RA bills (simple: gross, GST, TDS, retention, net), direct expenses, and wages from attendance. Photo attachment.
8. **Progress measurements:** quantity done per BOQ item per area.
9. **Labour planning:** labour constants library (editable) × BOQ quantities × trade wages gives planned man-days and cost by area × activity. Actual attendance (headcount by trade/area/activity/day) gives actual man-days and cost.
10. **Forecast engine:** EAC per item, cost head and project (rules in §2.2).
11. **Alert engine:** the 6 rules in §2.3, an in-app alert centre, and email (immediate + daily digest).
12. **Dashboards:** an owner portfolio view, a project dashboard and a cost-head drill-down, with ECharts.
13. **Reports:** a Monthly Cost Report PDF and Excel exports.
14. **Audit log** for budget changes (a demo talking point: "who changed the budget and why").

### 3.2 Out of scope for the demo (show as roadmap slides)
WhatsApp alerts, offline PWA, per-worker attendance and payroll, Tally integration, material inventory/reconciliation, RERA report, AI features, native app, and multi-tenant SaaS.

### 3.3 Sample demo project (all figures **illustrative**, not quotations)
**"Celertus Demo — Aravali Heights, Sector 8x, Gurugram":**
- Stilt + 4 residential (16 flats, 4 per floor).
- Plot of about 1,000 sqm; built-up area about 3,600 sqm (~38,750 sqft).
- Construction budget ₹8.00 crore, about ₹22,200/sqm (~₹2,065/sqft). This is a plausible mid-segment NCR construction cost excluding land and approvals ⚠ (sanity-check with the client).
- Areas: Basement/Foundation, Stilt, Floors 1–4, Terrace, External.

| Cost head | Share | Budget (₹) |
|---|---|---|
| Preliminaries & site setup | 3% | 24,00,000 |
| Earthwork | 2% | 16,00,000 |
| Foundation & substructure | 10% | 80,00,000 |
| Superstructure RCC (concrete, steel, shuttering) | 25% | 2,00,00,000 |
| Masonry | 6% | 48,00,000 |
| Plastering | 5% | 40,00,000 |
| Flooring & tiling | 8% | 64,00,000 |
| Doors, windows, glazing | 6% | 48,00,000 |
| Electrical | 7% | 56,00,000 |
| Plumbing & sanitary | 6% | 48,00,000 |
| Painting & finishing | 5% | 40,00,000 |
| Lift, fire-fighting, DG | 7% | 56,00,000 |
| External development | 5% | 40,00,000 |
| Contingency | 5% | 40,00,000 |
| **Total** | **100%** | **8,00,00,000** |

**Sample BOQ lines** (illustrative quantities; rates are round market-style numbers including material and labour; ⚠ not DSR rates):

| Code | Item | Unit | Qty | Rate ₹ | Amount ₹ |
|---|---|---|---|---|---|
| EW-01 | Excavation in ordinary soil | cum | 2,400 | 300 | 7,20,000 |
| FD-02 | PCC 1:4:8 below foundations | cum | 120 | 6,500 | 7,80,000 |
| SS-01 | RCC M25 in columns/beams/slabs | cum | 1,150 | 9,000 | 1,03,50,000 |
| SS-02 | Reinforcement Fe 550D | MT | 120 | 72,000 | 86,40,000 |
| MS-01 | Brickwork 230 mm in CM 1:6 | cum | 650 | 7,000 | 45,50,000 |
| PL-01 | 12 mm internal plaster 1:6 | sqm | 14,000 | 280 | 39,20,000 |
| FL-01 | Vitrified tiles 600×600 | sqm | 3,000 | 1,600 | 48,00,000 |
| PT-01 | Acrylic emulsion, 2 coats | sqm | 16,000 | 120 | 19,20,000 |

**Seed the demo state at about 55% progress**, with deliberate stories:
- Superstructure shows a **forecast overrun of about ₹14 lakh** caused by steel rate drift (actual ₹78,000/MT vs ₹72,000/MT budget).
- Masonry labour is running **18% over planned man-days on Floor 3**.
- Plastering is under budget.
- Contingency is 40% drawn.
- 3 open alerts (1 critical, 2 warnings).
- 6 months of actuals give a realistic S-curve.

Generate the data with a Go `seed` command that is deterministic, using a fixed random seed.

**Seed trades and wages** (illustrative NCR market-style rates; ⚠ check against the current Delhi/Haryana minimum-wage notification and the client's thekedar rates):
- Mason ₹1,000/day
- Carpenter ₹1,000/day
- Bar bender ₹950/day
- Electrician ₹1,000/day
- Plumber ₹1,000/day
- Painter ₹900/day
- Helper/Beldar ₹750/day

**Demo script (10 minutes):**
1. Owner dashboard shows the overrun story.
2. Click Superstructure to see the steel rate-drift explanation.
3. Labour heat-map points to Floor 3 masonry.
4. Import their own BOQ Excel live (ask them for one beforehand).
5. Add a cost head named their way.
6. Enter a bill as a supervisor on a phone.
7. The alert fires.
8. Download the PDF report.

---

## 4. Go architecture

### 4.1 Recommended stack (⚠ versions from mid-2025; pin to latest at project start)

| Concern | Recommendation | Why |
|---|---|---|
| Language | Go 1.24+ (use the current stable release) | stdlib routing with methods/wildcards since 1.22 |
| Router | `net/http` ServeMux; add **chi v5** only if you want middleware groups | Fewer dependencies; chi is a thin, stable alternative |
| DB driver | **pgx v5** (pgxpool) | Fastest, native Postgres types |
| Queries | **sqlc** (pgx/v5 output) | Typed SQL; ideal for someone strong in SQL; easy for an AI agent |
| Migrations | **goose** (SQL files, embedded via `embed`) | Simple; runs at startup. Atlas is optional later |
| Sessions/auth | **alexedwards/scs v2** + pgxstore; passwords with **argon2id** or bcrypt; CSRF via `filippo.io/csrf` or gorilla/csrf; Go 1.25 also has `http.CrossOriginProtection` ⚠ | Server-side sessions suit an SSR app |
| Templates | **templ** + **HTMX 2.x** (+ Alpine.js sparingly) | Type-safe components, partial page updates |
| CSS | Tailwind standalone CLI (no Node) or Pico/Bootstrap | Mobile-first quickly |
| Charts | **Apache ECharts** (client-side, JSON from Go handlers) | Rich charts (S-curve, heat-map, waterfall); one library |
| Background jobs | **River** (Postgres-backed queue, periodic jobs) or a simple ticker + `pg_try_advisory_lock` | No Redis needed |
| Email | SMTP via `wneessen/go-mail`, using AWS SES (Mumbai) / Postmark / Zoho ZeptoMail | Transactional delivery |
| Excel | **excelize v2** | Read BOQ, write formatted exports |
| PDF | **Gotenberg** container (HTML→PDF via Chromium), reusing templ templates + ECharts SSR/PNG; alternative **maroto v2** (pure Go) | Reports look like the dashboard |
| Decimal math | `shopspring/decimal` for qty × rate; persist results as int64 paise | Avoids float errors |
| Config/logging | env vars + `log/slog` | stdlib |
| Testing | `testing` + **testcontainers-go** (Postgres) + golden files for reports | Real DB tests |

**Frontend decision: templ + HTMX, not React.**
- One developer, a CRUD-and-reports domain and low-end phones favour server-rendered HTML.
- There is one language and one deployable, with no API/state duplication.
- Pages stay small on 4G, and an AI coding agent produces reliable, consistent SSR code.
- Charts are the only rich-client piece, and ECharts handles them with a JSON endpoint.
- Revisit an SPA or native app only if the v2 offline PWA requirement gets serious. Even then, a PWA shell over HTMX pages plus a small offline queue for attendance is enough.

### 4.2 Project layout
```
cmd/app/main.go          # http server + scheduler
cmd/seed/main.go         # demo data
internal/db/             # sqlc generated + queries/*.sql + migrations/*.sql
internal/domain/         # money, forecast, labour calc, alert rules (pure, unit-tested)
internal/web/            # handlers, middleware, templ components
internal/jobs/           # alert evaluation, digests, report generation
internal/importer/       # excel BOQ import
internal/report/         # pdf/excel
```

### 4.3 Core PostgreSQL schema (abridged DDL intent)
Conventions:
- Every table has `id uuid pk default gen_random_uuid()`, `org_id uuid` (future multi-tenant; single org for now), `created_at` and `updated_at`.
- Money columns are `bigint` **paise**.
- Quantities are `numeric(14,3)`. Rates are `bigint` paise per unit.

- `orgs(id, name)`
- `users(id, org_id, name, email unique, phone, password_hash, locale, is_active)`
- `projects(id, org_id, code, name, location, start_date, end_date, budget_basis {'gst_inclusive','gst_exclusive'}, status)`
- `project_members(project_id, user_id, role {'owner','pm','supervisor','viewer'})`
- `areas(id, project_id, parent_id null, name, sort)` (Tower → Floor → Zone)
- `cost_heads(id, project_id, parent_id null, code, name, name_hi, sort, warn_pct default 80, high_pct default 95, forecast_tolerance_pct default 2, is_contingency bool)`
- `boq_items(id, project_id, cost_head_id, area_id null, code, description, unit, qty, rate_paise, amount_paise, dsr_ref null, source_import_id)`
- `budget_versions(id, project_id, label, approved_by, approved_at)` and `budget_lines(id, version_id, cost_head_id, boq_item_id null, amount_paise)`. The original budget is version 1.
- `budget_changes(id, project_id, type {'variation','transfer'}, from_cost_head_id null, to_cost_head_id null, amount_paise, reason, status, approved_by, approved_at)`
- `vendors(id, org_id, name, type {'supplier','contractor','thekedar'}, gstin, pan)`
- `commitments(id, project_id, vendor_id, cost_head_id, boq_item_id null, ref_no, date, amount_paise, status {'open','closed','cancelled'})`
- `cost_entries(id, project_id, cost_head_id, boq_item_id null, area_id null, commitment_id null, vendor_id null, kind {'bill','ra_bill','expense','wages','cess'}, ref_no, entry_date, taxable_paise, gst_paise, tds_paise, retention_paise, net_payable_paise, paid_paise, attachment_id null, client_uuid unique)`
- `progress_measurements(id, boq_item_id, area_id, measured_on, qty_done, recorded_by)`
- `trades(id, org_id, name, name_hi, skill {'unskilled','semi','skilled'})`
- `wage_rates(id, project_id, trade_id, daily_paise, effective_from)`
- `labour_norms(id, org_id, activity_code, description, unit, trade_id, mandays_per_unit numeric(8,4), source text)`. The `source` field stores the citation, e.g. "IS 7272 / DAR 2023 item x.y".
- `labour_plan_lines(id, project_id, area_id, boq_item_id, trade_id, planned_qty, planned_mandays, planned_cost_paise)` (generated, re-computable)
- `attendance(id, project_id, area_id, boq_item_id null, trade_id, work_date, headcount, thekedar_vendor_id null, recorded_by, client_uuid unique)`
- `alert_rules(id, project_id null, cost_head_id null, rule_type, params jsonb, enabled)`
- `alerts(id, project_id, rule_type, scope_type, scope_id, level {'warn','high','critical'}, dedupe_key unique, metric jsonb, status {'open','acknowledged','resolved'}, first_fired_at, last_evaluated_at, resolved_at)`
- `notifications(id, alert_id, user_id, channel {'email','inapp','whatsapp'}, status, sent_at, error)`
- `attachments(id, org_id, path, mime, size, sha256)` (local disk or S3-compatible store)
- `audit_log(id, org_id, user_id, entity, entity_id, action, before jsonb, after jsonb, at)`
- **View/materialised view** `cost_head_rollup`: RB, C, A, committed-not-billed, ETC, EAC, VAC and % per cost head. Refresh it on write or compute it in sqlc queries; at demo scale a plain view is fine.

Use **integer paise for money**. Do the formatting (₹ with the Indian lakh/crore grouping: 1,00,00,000) in a single helper.

### 4.4 Alert engine
- **Triggers:** (a) after any write that affects a project, enqueue `EvaluateProject(project_id)` (debounced via a River unique job); (b) an hourly periodic sweep of all active projects; (c) a daily 08:00 IST digest job and a Monday weekly owner digest.
- **Evaluation** is a pure function: `Evaluate(snapshot) []AlertCandidate`, where the snapshot holds the rollups. Unit-test it with tables.
- **Idempotency:**
  - `dedupe_key = rule_type|scope_type|scope_id|level`.
  - Upsert with `ON CONFLICT (dedupe_key) DO UPDATE SET last_evaluated_at, metric`.
  - Notify only on insert, or on escalation to a higher level.
  - When a candidate is absent and the metric is below threshold − hysteresis, set `resolved`.
  - Run it inside a transaction holding `pg_advisory_xact_lock(hash(project_id))`.
- **Channels:** a `Notifier` interface (`Email`, `InApp`, later `WhatsApp` via the Meta Cloud API or a BSP such as Gupshup/Interakt). It needs pre-approved templates and incurs per-conversation charges ⚠.
- **Routing table:** by role and level (§2.3), with user opt-outs.

### 4.5 Reports and charts list
1. Portfolio KPI cards + project table (RB, EAC, VAC, progress, open alerts).
2. Budget vs Committed vs Actual vs EAC, clustered bar by cost head.
3. Variance waterfall (OB → variations → transfers → RB → EAC).
4. Cumulative cost S-curve (planned vs actual vs forecast) by month.
5. Monthly cash-out (paid) vs certified.
6. Top 10 overrun items (by VAC).
7. Labour histogram: planned vs actual man-days per week, stacked by trade.
8. Area × activity labour-cost heat-map (planned vs actual %).
9. Rate-drift table for steel, cement and key items.
10. Alerts log.
11. Commitments register.
12. Variation register.
13. PDF Monthly Cost Report, plus Excel export for every table.

### 4.6 Testing, deployment, security
- **Tests:**
  - Domain unit tests: forecast, labour and alert rules, plus money rounding.
  - sqlc query tests on testcontainers Postgres.
  - Import tests with sample messy Excel files.
  - Handler tests with `httptest`.
  - One Playwright smoke script for the demo flow (optional).
- **Deploy:**
  - Multi-stage Dockerfile (distroless or alpine).
  - `docker compose` with app, Postgres 16/17, Gotenberg and Caddy (auto-HTTPS).
  - Target a Mumbai-region VPS (AWS Lightsail ap-south-1, DigitalOcean BLR, Hetzner is not in India) ⚠. Data residency in India is a selling point.
- **Backups:**
  - Nightly `pg_dump` to S3-compatible storage with 30-day retention, plus attachment sync.
  - Test a restore monthly.
  - Consider WAL archiving (pgBackRest/wal-g) post-MVP.
- **Security:**
  - Argon2id passwords, secure/HttpOnly/SameSite cookies, CSRF.
  - Per-project authorization checked in middleware *and* in queries (`WHERE project_id = ANY($user_projects)`).
  - Rate-limit login; upload size/MIME checks; audit log on budget changes.
  - Secrets in env; Postgres not exposed publicly; least-privilege DB user.
  - Note DPDP Act 2023 obligations for worker personal data (phone, Aadhaar). **Do not store Aadhaar in the MVP.**

---

## 5. Week-by-week plan (one part-time developer, ~10–12 h/week; hand to Claude Code step by step)

| Week | Build | Done when |
|---|---|---|
| 0 (setup, ½ week) | Repo, Go module, layout §4.2, Makefile, docker-compose (Postgres, Gotenberg), goose, sqlc config, templ + Tailwind build, slog, CI (go test, vet, staticcheck) | `make dev` serves a "hello" templ page reading a row from Postgres; CI green |
| 1 | Schema migrations for §4.3 (core tables), sqlc queries, money helper (paise, lakh/crore formatting), auth (scs, argon2id, login/logout), roles & project membership middleware | Can log in as owner/pm/supervisor; unauthorized project access returns 403 (tested); money formatter tests pass (₹1,23,45,678.90) |
| 2 | Projects, areas, cost-head tree CRUD (HTMX inline edit, reorder, thresholds); BOQ manual CRUD | Owner creates a project with nested cost heads and BOQ items from a phone-width screen; audit log records changes |
| 3 | Excel BOQ import (excelize): upload → column mapping → preview with row errors → commit; Excel export template; budget version 1 + variations/transfers → RB | Importing a 300-row sample BOQ with 5 bad rows shows the errors, imports the good rows, and totals match Excel to the paisa |
| 4 | Commitments, cost entries (bill/RA bill with GST/TDS/retention, attachments), progress measurements; `cost_head_rollup` + forecast functions (§2.2) with table tests | Cost-head page shows OB/RB/C/A/ETC/EAC/VAC matching a hand-calculated spreadsheet for the seed project |
| 5 | Trades, wage rates (effective-dated), labour norms library (with `source`), labour plan generation (area × BOQ × norm × wage), attendance entry (mobile form, client_uuid), planned vs actual labour | Floor-3 masonry shows planned vs actual man-days and ₹; re-submitting the same attendance form does not duplicate |
| 6 | Alert engine: pure rule evaluation + tests, River (or ticker) jobs, dedupe/escalate/resolve, in-app alert centre, email immediate + daily digest | Changing the steel bill rate triggers exactly one forecast-overrun alert and one email; lowering it resolves the alert; re-running the job sends nothing new |
| 7 | Dashboards with ECharts (charts 1–8 of §4.5), PDF Monthly Cost Report via Gotenberg, Excel exports; deterministic `seed` command (§3.3 stories) | `make seed && make dev`; the owner dashboard shows the 3 demo stories; the PDF downloads in under 5 s and looks print-ready |
| 8 | Polish: Hindi labels for supervisor screens, empty states, loading indicators, mobile QA on a cheap Android, deploy to VPS with HTTPS, backups, demo rehearsal | Public demo URL with demo logins per role; the 10-minute script (§3.3) runs without errors twice in a row |

**How to drive Claude Code:**
- Give it this report plus one week's row at a time.
- Require: "write tests first for domain functions; use sqlc for all queries; no ORM; money as int64 paise; every handler checks project membership."
- Keep a `DECISIONS.md` and a `SEED_STORIES.md` in the repo so the agent preserves the demo narrative.
- Review every migration yourself. Schema mistakes are the most expensive to undo.

**v2 backlog (post-pricing):**
- WhatsApp alerts.
- Offline PWA attendance.
- Per-worker muster roll with advances and wage slips.
- Material inventory and reconciliation (theoretical vs issued cement/steel).
- RERA withdrawal/CA-certificate workings.
- Tally export.
- Client-specific approval workflows (PO/bill approvals).
- Hindi throughout.
- Multi-tenant SaaS.

**Where AI genuinely adds value (v2):**
1. Bill/invoice photo → structured cost entry (LLM vision extracts vendor, GSTIN, amounts and GST, then a human confirms).
2. Weekly plain-language owner summary generated from the rollups ("Structure is forecast ₹14.2 L over, 80% due to steel at ₹78k/MT").
3. Messy BOQ column mapping and cost-head suggestion during import.
4. Overrun prediction once 2–3 completed projects of history exist. Do not promise this before there is data.

---

## 6. Post-demo discovery questions and pricing structure

**Discovery questions:**
1. How many projects run at a time, of what type (plotted floors, group housing, commercial), and of what size?
2. Show us your current budget Excel and cost heads. Who prepares them? Do you budget by BOQ item or only by head?
3. Do you use DSR rates, your own rates, or contractor quotes? Are budgets GST-inclusive?
4. How do you engage labour: thekedar piece-rate, labour-only contracts, direct muster, or a mix? Who records attendance today, and how?
5. Which approvals exist (PO, bill, budget change)? Who approves which amounts?
6. Which alerts would you actually act on, and on which channel (WhatsApp, email)? Who should receive them?
7. Do you need RA bill/measurement workflow with contractors inside the system, or only the cost totals?
8. What accounting software do you use (Tally?), and should costs be pulled from it or entered here?
9. RERA: do you want the withdrawal workings or CA-certificate support?
10. How many users, and do supervisors have smartphones? Is Hindi needed? Is offline needed at specific sites?
11. Hosting and data-ownership expectations; any existing IT vendor.
12. Timeline and budget expectations; who is the decision-maker.

**Pricing structure** (based on Celertus's own judgment, not market-sourced; ⚠ adjust to the client's size):
1. **Demo: free**, which you are already investing. Keep the IP yours, and say the demo is "a working prototype, not the product".
2. **Paid discovery/specification (1–2 weeks):** a small fixed fee that produces a signed scope, the client's real cost heads and BOQ loaded, and a priority list. It can be credited against the build.
3. **Phase 1 build (fixed price, milestone-based):**
   - Milestones: 30% start, 40% UAT, 30% go-live.
   - Scope = MVP + the top 3–5 change requests.
   - Estimate from hours: for a part-time solo developer plus AI assistance, price for value rather than hours. The deliverable replaces a cost-controller's spreadsheet work and catches overruns worth lakhs.
4. **Hosting + AMC (annual):**
   - Typically 15–25% of the build cost per year, plus hosting at cost plus margin.
   - Cover bug fixes, backups, security updates, minor changes (e.g. N hours/month), and an SLA for response.
   - Enhancements (v2 items) are quoted separately as change requests.
5. **Licensing option:** keep the core as Celertus IP with a perpetual licence for the client (cheaper for them, and reusable for you as a vertical product), or charge a premium for a full source-code transfer.

---

## 7. Caveats and verification checklist

**Research limitation:** no live web sources could be retrieved in this session, and the research subagent also lacked web access. Before the demo, verify the following. ⚠ marks the items:

| Item | Where to verify | Why it matters |
|---|---|---|
| Delhi minimum wages (latest Oct 2026 notification) and Haryana rates | labour.delhi.gov.in; hrylabour.gov.in | Wage seed data; legality talk |
| CPWD DSR/DAR latest edition and labour constants | cpwd.gov.in (DSR/DAR PDFs); BIS IS 7272 (Part 1) | Labour norms table |
| GST rates on works contracts, residential sale, cement (post Sept-2025 changes) | cbic-gst.gov.in, GST Council press releases | Bill tax fields and budget basis |
| TDS section numbering under the Income-tax Act 2025 and 194C-equivalent rates/thresholds | incometaxindia.gov.in | Payment deductions |
| BOCW cess 1% and state collection practice (Delhi/Haryana) | BOCW Cess Act 1996; state BOCW board sites | Statutory line |
| RERA 70% rule and Haryana RERA (Gurugram) withdrawal formats | RERA Act 2016 s.4(2)(l)(D); haryanarera.gov.in | v2 RERA report |
| Competitor pricing (Powerplay, Onsite, Procore, Autodesk Build, Buildertrend, Fieldwire) | Vendor pricing pages; G2/Capterra; Play Store reviews | Competitor table credibility |
| Go library versions (Go, chi, templ, sqlc, pgx, goose, River, excelize, maroto, HTMX) | GitHub releases / pkg.go.dev | Pin dependencies |

**Other caveats:**
- Sample project costs and BOQ rates are illustrative round numbers chosen for a believable demo. They are not estimates for any real project.
- EVM schedule metrics (SPI) depend on the client keeping planned dates; expect to show CPI and quantity-based forecasts instead.
- Thekedar-based labour often has no reliable per-worker data. Plan labour tracking around headcount and contract bills, not biometrics, unless the client asks.