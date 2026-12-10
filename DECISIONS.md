# Decisions

Newest first. Each entry gives what was decided, why, and what would make us revisit it.

## 2026-12-08 — Week 6: alert engine, alert centre and alert emails

- **Migration 00010:**
  - `users.email_alerts` lets each person turn alert emails off. In-app alerts stay on.
  - It adds an index for pending emails and one for notifications by alert.
  - Please review it.
- **The rules are a pure function** (`domain.Evaluate`, table-tested). They implement report §2.3 rules 1–5:
  - **Budget used:** actual + open orders against the revised budget (RB). Warning and high come from the head's own `warn_pct` and `high_pct`; critical is at 100%.
  - **Forecast overrun:** EAC over RB by more than the head's tolerance gives high; 10% or more over gives critical. The project as a whole is checked too, at 2%.
  - **Spend ahead of work:** % of budget spent − % of the head's measurable work done. Over 15 points gives a warning; over 30 gives high. **Only money spent counts, not open orders.** Placing a purchase order early is normal, and counting it would fire on every new PO.
  - **Rate drift:** cost per unit booked on a BOQ item against its budget rate, once 10% of the quantity is done. Over 10% gives a warning; over 25% gives high.
  - **Labour overrun:** actual man-days against the plan for the work done, the same figures as the labour page. Over 10% gives a warning; over 25% gives high.
  - Rule 6, an order over budget, is a warning at entry time, not an alert. It is not built yet.
  - Contingency heads and heads with sub-heads are not checked. Their leaf heads are.
- **One alert row per rule and scope, which differs from the report.** The report's dedupe key included the level, which would make a new row on every escalation. Instead, the key is `rule|scope type|scope id`, and the level is a column that **only goes up**.
  - A resolved alert that fires again is reopened as the same row, and notifies again.
  - Escalation reopens an acknowledged alert.
  - Area × trade labour lines get a stable name-based UUID as their scope id.
- **Hysteresis is 2 points below the lowest threshold.** An open alert resolves only when its metric is below that. For example, a forecast 1.39% over a 2% tolerance keeps its alert open; one at 0% resolves it.
- **Notify only on open or escalation.** Re-running the evaluation with nothing changed writes no notification and sends no email. Each evaluation takes `pg_advisory_xact_lock` for its project, so two evaluations never interleave.
- **Routing**, from §2.3:
  - The PM gets every alert, in the app and by email.
  - The owner gets critical and forecast alerts, plus a Monday summary of open alerts.
  - The supervisor gets labour alerts, in the app only.
  - Viewers get nothing.
  - On the alert page, everyone sees the project's alerts, but site staff see labour alerts only, because the others show ₹.
- **When emails go:**
  - Critical and forecast-overrun alerts are emailed at once.
  - Everything else waits for the 08:00 IST digest, one email per person.
  - Emails that fail are marked failed with the error. They are not retried.
  - Pending emails are claimed with `FOR UPDATE SKIP LOCKED`, so none is sent twice.
- **Triggers:**
  - Any POST to a project route queues an evaluation, debounced by 5 s.
  - An hourly sweep evaluates every project that is not completed or archived.
  - The digest runs at 08:00 IST.
- **No River.** It is one in-process loop (`internal/jobs`), because the app runs as one instance and every job is safe to repeat. Anything missed while the app is down is caught by the next sweep or digest. Revisit this if we run more than one instance, or need retries with backoff.
- **Email:**
  - Plain text through SMTP with STARTTLS (port 587), with a 30 s limit on each send. Settings come from `SMTP_*` in the environment, and links use `APP_BASE_URL`.
  - With no `SMTP_HOST` set, emails go to the log, which is the default in development.
  - Port 465 (implicit TLS) is not supported.
  - `alert_rules` (per-project rule overrides) is not used yet.
- **Done when** is `TestSteelRateForecastAlert`. Its hand calculation is in the test's comment:
  - Steel is 120 MT at ₹72,000 with 60 MT done. A debit note takes the rate to ₹78,000, so EAC is ₹93,60,000, 8.33% over. That opens exactly one forecast-overrun alert and sends one email.
  - Re-running the evaluation twice sends nothing.
  - A credit note to ₹73,000 (1.39% over) keeps the alert open; a credit note to ₹72,000 resolves it. The digest then adds nothing.
  - The test then checks the reopen, the escalation to critical and the acknowledge.
  - The Week 5 Floor 3 test now also checks both labour-overrun alerts.

## 2026-12-08 — Week 5: trades, wages, labour norms, labour plan and attendance

- **Migration 00009:**
  - `boq_items.activity_code` says which labour activity an item is. It may be set after the BOQ is locked, because it is planning data, not budget.
  - `boq_item_areas` splits a whole-building item's quantity by area, e.g. brickwork 650 cum → Floor 3: 130.
  - `labour_plan_lines.generated_by`.
  - An attendance lookup index.
  - Please review it.
- **Plan** (`domain.BuildLabourPlan`, table-tested, §2.4):
  - Planned man-days = quantity in an area × labour constant per trade, rounded to 3 decimals.
  - Planned ₹ = man-days × the trade's wage in force on the day the plan is generated.
  - Quantity not split by area stays on the item's own area, or shows as "Area not set".
  - An item whose unit differs from its activity's unit is not planned and is reported. So is a split larger than the BOQ quantity.
  - All norms of one activity must use the same unit.
- **The plan is a stored baseline, generated on demand** ("Generate plan" replaces it as a whole). It does not change silently when an input changes. Instead, the plan is recomputed on every page view and compared with the stored one, and a banner says when it is out of date.
- **Wages are per project and trade, effective-dated** (`domain.WageOn`). Actual labour ₹ prices each day's man-days at the rate in force that day, so a new rate never reprices past days. Days before any rate are counted and flagged as unpriced. Enter the rates actually paid, checked against the current state minimum wage. None are hard-coded.
- **Planned vs actual compares like with like:**
  - Plan for work done = planned man-days × min(1, quantity done in that area ÷ planned quantity), using progress measurements tagged with the area.
  - Over plan = actual ÷ plan for work done − 1, shown in red above 10% (the labour-overrun rule, §2.3 rule 5).
  - Attendance without a BOQ item shows as "General" labour of the area.
- **Labour ₹ here is a productivity measure, not booked cost.** Direct wages reach the cost report through "Wages" cost entries, and thekedar labour through RA bills against labour contracts. Counting attendance × wage as cost as well would count it twice.
- **Library:**
  - Trades and norms belong to the organisation. "Load default trades and norms" adds the §2.4 constants: illustrative, IS 7272 / DAR style, each with a source saying to verify against CPWD DAR 2023. Loading again adds only what is missing and never overwrites edits.
  - Trades carry Hindi names, shown on the attendance form.
- **Who does what:** owner, PM and supervisor record attendance, as headcount per trade, area and optional BOQ item per day. Every member sees man-days. Only managers see labour ₹, open Labour setup and delete attendance. Attendance is idempotent through `client_uuid`.
- **Done when** is `TestFloor3MasonryPlannedVsActual`. Its hand calculation is in the test's comment: Floor 3 masonry planned 91 + 143 man-days, plan for the 100 cum done 70 + 110, actual 83 + 130 (+18.6% and +18.2%), with the wage change on 1 Oct priced correctly. Re-sending the same attendance form adds nothing.

## 2026-12-08 — Week 4: commitments, cost entries, progress and the forecast

- **Migration 00008** adds `forecast_overrides` (the PM's own ETC per cost head, with a note; earlier values live in the audit log), `commitments.client_uuid` (unique, so a double-tapped "Save commitment" creates one order) and an index on cost entries by BOQ item. The tables for vendors, commitments, cost entries, attachments and progress came with 00004. Please review it.
- **Actual = certified/booked cost, not paid** (§2.2). A bill adds its taxable value, plus GST only when the project's budget basis is GST-inclusive. TDS, retention and other deductions change what is paid, not what the work cost. `paid` is recorded for cash flow and does not affect the report.
- **Bill arithmetic** (`domain.ComputeBill`, table-tested): GST, TDS and retention are each taxable × rate, rounded to the paisa; net payable = taxable + GST − TDS − retention − other. Rates are entered on each bill because they differ by item and change over time. Retention is taken on the taxable value. A negative taxable value is a credit note: it carries GST but no TDS, retention or other deductions. Revisit if the client's contracts take retention on the GST-inclusive value.
- **Commitments:**
  - Committed = open and closed orders, excluding cancelled ones.
  - Not billed = for open orders only, the order value minus the cost billed against it, never below zero. Closing an order says no more bills will come.
  - Order values are entered on the project's budget basis.
  - Orders cannot be edited yet: cancel and re-enter. Revisit when amendments become common.
- **Where costs go:**
  - Costs and orders are booked on heads without sub-heads.
  - A BOQ item decides its head. An order decides its head, BOQ item and vendor.
  - A bill that contradicts its order is refused, not silently corrected.
  - A bill against a cancelled order is refused.
- **Forecast** (`domain.ForecastHead`, table-tested, §2.2):
  - **Quantity-based:** once an item has at least 10% of its quantity measured and some cost booked, its ETC = remaining qty × cost per unit so far, but never less than what is still ordered on it.
  - **Rest of the head:** the remaining budget, actual and orders are forecast with max(RB − A, not billed).
  - **Manual:** a PM's ETC replaces the calculation for that head, with a note shown on the report.
  - EAC = A + ETC and VAC = RB − EAC.
  - This is what makes the steel rate drift show as an overrun before the money is spent.
  - Parents sum their sub-heads, and overrides are allowed only on heads without sub-heads.
- **Progress** comes from measurements: each one records the quantity done since the last, as in the measurement book. A head's progress % is weighted by BOQ budget. Only managers delete measurements and cost entries; both deletions are audited. A deleted entry's attachment is no longer served.
- **Who does what:**
  - Owner, PM and supervisor record bills and progress; viewers only read.
  - Only managers see the cost report and commitments, and manage vendors.
  - Vendors belong to the organisation, so every project shares them.
  - A GSTIN must match its PAN (characters 3–12).
- **Bill copies:**
  - Uploads are photos (JPEG, PNG, WebP) or PDFs up to 10 MB.
  - The type is sniffed from the bytes, not taken from the upload.
  - Files are stored under `ATTACHMENT_DIR` (default `data/attachments`, git-ignored) with a random name.
  - Files are served only to members of the project whose cost entry uses them, with `Content-Security-Policy: sandbox`.
  - A retried form leaves no orphan file or row.
  - Revisit for S3-compatible storage at deploy time (Week 8).
- **"Matches a hand-calculated spreadsheet":** the seed project arrives in Week 7, so Week 4 is checked against a cut-down seed scenario: the report's sample BOQ with steel at ₹78,000/MT against ₹72,000. It is worked by hand in `docs/week4-cost-report-check.md`. `TestCostReportMatchesHandCalculation` enters it through the forms and compares every cell to the paisa.

## 2026-12-08 — Week 3: Excel BOQ import, original budget, variations and transfers

- **Migration 00007** adds `boq_imports` (the uploaded file, its mapping and outcome), `boq_items.source_import_id`, and `budget_changes.client_uuid` (unique) so a double-tapped "Request change" creates one request. Please review it.
- **Import flow: upload → map columns → preview → commit.** The uploaded `.xlsx` is stored in Postgres (≤ 5 MB) so preview and commit read the same bytes and an import stays traceable (file name, SHA-256, who, when). The commit re-parses the stored file with the posted mapping inside one transaction; it never trusts numbers from the preview page. Committing twice is a no-op.
- **Mapping is suggested, not assumed.** The header row is the row in the first 30 with the most recognised headings ("S.No", "Description of Item", "Qty", "Rate (Rs)", "Amount"…). The user can change sheet, header row and every column; HTMX re-renders the preview on each change.
- **Row rules:** a line with neither quantity nor rate is a heading or total and is skipped. Every other line must have item no., description, unit, quantity (≤ 3 decimals, not negative), rate (≤ 2 decimals, not negative) and a cost head (from a cost-head column by code or name, or a default head). Duplicate item nos. (in the file or already in the BOQ) are errors. All problems of a row are listed with its Excel row number; bad rows are not imported, good rows are.
- **"Totals match Excel to the paisa":** values are read raw, not display-formatted, and float noise such as `12.345000000000001` is accepted only within 10⁻⁶ of a value with the allowed decimals; more real decimals are an error, never silently rounded. If an Amount column is mapped, each row's amount must equal qty × rate to the paisa, and the preview shows both totals.
- **Upload safety:** 5 MB body limit, zip limits (100 MB unpacked, 50 MB per XML part), 5,000 rows, 60 columns, 20 sheets. Formulas are not evaluated; their cached values are read.
- **One audit row per import** (file, row counts, total, SHA-256), not 300; each item points back to its import.
- **Template and export** use the same layout the importer recognises, with a "Cost heads" sheet of valid codes. Amounts are written as values, not formulas, so a downloaded file imports correctly without being opened in Excel first. Any member can download; only managers import.
- **Original budget (version 1) is a copy of the BOQ** taken when the owner approves it. Lump sums (contingency, approvals, consultants) are BOQ items with unit LS. After approval the BOQ is locked (add, edit, delete and import are refused); every later change is a variation or a transfer. Revisit if the client needs to correct BOQ typos after approval.
- **RB = OB + approved variations + transfers in − transfers out** (`domain.RevisedBudget`, table-tested). Sub-heads roll up into their parent; the project total sums heads once.
- **Who decides:** owners and PMs see the budget and request changes; only the owner (or an org admin) approves the original budget and approves or rejects changes. Supervisors and viewers do not see the budget. An owner may approve their own request, as small builders do.
- **Approval re-checks against the current budget** with the project row locked (`SELECT … FOR UPDATE`): a transfer cannot exceed the source head's revised budget, and an omission cannot take a head below zero. The same lock serialises BOQ writes, imports and the budget approval, so the BOQ cannot change while it is being copied.

## 2026-12-08 — Week 2: project setup, cost heads, areas and BOQ

- **Any logged-in user can create a project and becomes its owner.** The plan's check is "an owner creates a project", and a builder's owner is usually the person setting it up. Revisit if an org wants only admins to create projects.
- **Owners, PMs and admins change the setup; every member can read it.** Supervisors and viewers see cost heads, BOQ and areas without edit controls; their POSTs get 403. The audit log and settings are for managers only.
- **Two levels of cost heads, three levels of areas** (tower → floor → zone), checked in the handler. Parents are chosen when a row is created and are not moved later; delete and re-add instead. This keeps roll-ups simple.
- **Every child row is read and written through `(project_id, id)`.** With the composite foreign keys this means an id from another project never matches: an update gets "no longer exists", a link gets a validation error, and nothing changes. `TestIdsFromAnotherProjectAreRefused` covers it.
- **Deleting a row that is still used is refused by the database** (foreign key, SQLSTATE 23503) and shown as a 409 with an explanation. There is no soft delete yet.
- **Audit log:** each create, update, delete and reorder writes an `audit_log` row with JSON before/after snapshots **in the same transaction** as the change, so neither can exist without the other. The audit page shows the fields that changed (e.g. `warn pct: 80 → 70`).
- **HTMX pattern:** each page has one section (`#cost-heads`, `#areas`, `#boq`). Every action posts and swaps the whole section (`hx-swap="outerHTML"`); inline edit is `GET …?edit=<id>`, which renders that row as a form. The same URLs work without JavaScript: a plain POST redirects (303) and a GET renders the full page. Validation errors return 422 and HTMX 4 swaps them (it swaps every status except 204 and 304).
- **Codes are upper-cased** (project, cost head, BOQ item no.) so "civ" and "CIV" cannot both exist.
- **BOQ amount = qty × rate rounded to the paisa** by `domain.AmountFromQtyRate`; the server always recomputes it and never trusts a posted amount.

## 2026-12-08 — Week 1: schema, auth and access rules

- **Full §4.3 schema in five migrations** (00002–00006), so it can be reviewed once. The `cost_head_rollup` view and the BOQ import table come with Weeks 4 and 3.
- **Composite foreign keys keep projects apart.** Project-scoped tables reference `(project_id, x_id)`, so a BOQ item, bill or budget line can never point at another project's cost head, area or commitment. `org_id` sits only on org-level tables (users, projects, vendors, trades, labour norms, attachments, audit log), not on every table: the report suggested it everywhere, but it is redundant once `project_id` is there.
- **Integrity in the database, not only in Go:** `net_payable = taxable + GST − TDS − retention − other`; transfers are positive and between two different heads; every budget change needs a reason; thresholds satisfy warn ≤ high ≤ 100; `client_uuid` is unique on every entry form table. A trigger maintains `updated_at`. `internal/db/schema_test.go` covers these rules.
- **Money and numbers:** `bigint` paise; Postgres `numeric` ↔ `shopspring/decimal` (registered on each pgx connection by `pgx-shopspring-decimal`). `domain.AmountFromQtyRate` rounds half away from zero to the paisa.
- **Roles:** `project_members.role` ∈ owner, pm, supervisor, viewer. `users.is_admin` makes an org admin who acts as `admin` on every project in their org. "Managers" (owner, pm, admin) can open the members page; any member can open the project.
- **Access is checked twice:** middleware (`requireProject`) and the SQL itself (`GetProjectForMember` joins `project_members`). A project the user cannot see returns **403, the same as a project id that does not exist**, so ids cannot be probed. A malformed id returns 404.
- **Passwords:** argon2id, 64 MiB, 3 passes, parallelism 2 (RFC 9106 second option), PHC string format. An unknown email still runs a dummy hash so timing does not reveal which accounts exist. Login errors are generic.
- **Login rate limit:** 10 failures per email+IP per 15 minutes, held in memory. That is enough for one instance; revisit if we run more than one.
- **Sessions:** scs + pgxstore in Postgres; cookie `cbms_session`, HttpOnly, SameSite=Lax, Secure in prod; 30-day lifetime, 7-day idle timeout (supervisors stay logged in on their phones). The token is renewed on login.
- **CSRF:** Go's `http.CrossOriginProtection` (Sec-Fetch-Site / Origin checks) instead of tokens. No token plumbing is needed in forms or HTMX. Revisit only if we must support browsers older than 2023.
- **Demo logins** come from `cmd/seed` (admin, owner, pm and supervisor `@cbms.demo`). The password is taken from `SEED_PASSWORD` and is never committed. The supervisor is deliberately not on the second project, "Sohna Villas", so the demo can show a 403.

## 2026-12-10 — Week 8: polish and deploy

- **Hindi labels only on the supervisor's screens**, written "English · हिन्दी" so the English a manager or a test looks for is unchanged. Full Hindi stays in the v2 backlog. For a user who does not manage the project, the site tabs (attendance, bills, progress, alerts) come first in the tab bar, and the current tab is scrolled into view on a phone.
- **Loading state is CSS on `.htmx-request`**, which htmx 4 puts on the form or link that sent the request: a spinner on the button. `hx-disable="find button"` on every HTMX form stops a second tap while the first is in flight. The `client_uuid` would also catch a double post; this makes the wait visible.
- **The VPS stack is plain Docker Compose with Caddy** (`deploy/compose.prod.yaml`). Caddy handles the certificate, so there is no certbot or nginx config. Only Caddy publishes ports. The app image also carries the `seed` binary, so the demo can be seeded and reset on the server.
- **Attachments stay on a local Docker volume, not S3** (revisiting the Week 4 note): there is one app server, and the volume is in the nightly backup. Move to S3-compatible storage when there is more than one app server.
- **Backups are a `pg_dump -Fc` plus a tar of the attachments, nightly**, kept 14 days, from a small service in the same compose file. The off-site copy is left to the operator (docs/deploy.md), because it needs credentials for wherever the copy goes.
- **CI rehearses the deploy** (`deploy` job): it builds the image, runs the production stack on `https://localhost` with Caddy's local CA, seeds, runs the smoke test twice, takes a backup and restores it into a scratch database, then resets the demo and smoke-tests again. The Docker engine on the development machine does not work, so CI is where this is proven.
- **The demo script changes the demo.** In step 6 the supervisor's steel bill (6 MT at ₹84,000) takes Superstructure past 10% over, so the alert escalates to critical with an email. That is story 5's "critical" happening live. A second run still works, but the steel rate shows the new figure. `deploy/reset-demo.sh` puts the seeded figures back before a real demo.

## 2026-12-09 — Week 7: seed, dashboards, PDF and Excel

- **The seed writes through the app's own forms.** `internal/seed` starts the real server in-process and posts every setup step, bill, measurement and attendance entry as the right role would. That way the demo data passes the same validation, audit log and alert engine as real data, and a broken form breaks the seed. It is deterministic: a fixed random source (PCG 2026, 7) and `client_uuid`s derived with UUIDv5. A second run finds the project and does nothing. `TestSeedStories` seeds a fresh copy and asserts every story through the UI.
- **Story 5 deviates: the alert is high, not critical.** The forecast-overrun rule is critical from 10% over (Week 6), and story 1's ₹14.10 L on a ₹2.00 Cr head is 7.05%. Making it critical would need about ₹20 L of overrun, which breaks story 1. The seed keeps story 1 and fires 1 high + 2 warnings. Earthwork and foundation pass 95% used after the contingency transfers; the seed marks those two alerts as seen by the PM, so they show in the log and not in the open count.
- **The planned S-curve is a standard curve.** There is no baseline schedule in the data model yet, so "planned" spreads the revised budget along a standard S-curve between the start and finish dates. Earned value uses the BOQ rate of the work measured.
- **"Paid" is grouped by the month of the bill, not the payment date**, because bills store paid/unpaid, not a payment date.
- **ECharts 6.1.0 is vendored** (`static/js/echarts.min.js`, 1.1 MB, SVG renderer) and loaded only on manager pages: the dashboard, portfolio and report. Supervisor pages stay light. Every chart has a table view with the same figures.
- **The waterfall's value axis starts just below the smallest bar** (₹7.50 Cr in the demo), so the head-level changes are visible. The chart says so in its note.
- **PDF through Gotenberg 8 is optional.** Set `GOTENBERG_URL`; without it, `report.pdf` returns a 503 page that says so, and the printable `report` page still works. The app sends Gotenberg the HTML plus the CSS and chart scripts, and Gotenberg waits for `window.chartsReady`. CI runs a Gotenberg service and checks that the PDF comes back in under 5 s.
- **One Excel workbook per project** (`report.xlsx`) with sheets for the cost report, commitments, bills and costs, variations, labour, monthly figures and alerts. Money is written as rupee numbers with a ₹ number format, so it can be summed in Excel.

## 2026-12-07 — Week 0 stack and versions

Versions were checked against GitHub releases on 2026-12-07. They are newer than the research report, which was written from mid-2025 knowledge.

| Component | Version | Note |
|---|---|---|
| Go | 1.27 | stdlib `ServeMux` with method + wildcard patterns; `go tool` directives for templ and staticcheck |
| templ | v0.3.1118 | run with `go tool templ` |
| HTMX | 4.0.2 (vendored in `internal/web/static/js`) | **Breaking vs 2.x: attribute inheritance is explicit (`hx-target:inherited`)**. CSRF header goes on `<html>` or `<body>` with `hx-headers:inherited`. |
| Tailwind | v4.3.5 standalone CLI | No Node. Config is CSS-first (`@import "tailwindcss"; @source …`) |
| PostgreSQL | 18 (alpine image) | The image keeps its data under `/var/lib/postgresql`, which is why the volume is mounted there |
| pgx | v5 | pgxpool |
| sqlc | 1.31.1 | Run in Docker locally (it needs cgo), and with `setup-sqlc` in CI |
| goose | v3 | Provider API with embedded migrations, applied at startup |
| Gotenberg | 8 | For PDF, from Week 7 |

Later weeks: chi v5.5 (only if middleware groups are needed), River v0.51, excelize v2.11, scs v2.9.

## 2026-12-07 — Database tests use a real Postgres through `TEST_DATABASE_URL`

The tests use a real Postgres through `TEST_DATABASE_URL`, not testcontainers. In CI it is a GitHub Actions service container; locally it is the `cbms_test` database in compose. Without the variable, the tests skip. This keeps tests fast on Windows and avoids Docker-in-Docker. Revisit if tests need isolated databases per package. Then the options are testcontainers, or a template database cloned per test.

## 2026-12-07 — Generated code is committed

`*_templ.go` and `internal/db/dbgen/` are committed, so `go build` works without code generators. CI regenerates them and fails on any diff. The Tailwind output (`app.css`) is **not** committed. It is built by `make css`, by the Dockerfile and by CI.

## 2026-12-07 — No open-source licence

The repository is private and the code is Celertus IP (report §6: perpetual licence to the client, or a paid source transfer). A licence is added only when that decision is made.
