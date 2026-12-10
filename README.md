# Construction Budget Management System (CBMS)

A cost-control cockpit for Indian builders. For each cost head it keeps the budget, commitments, actuals, forecast and labour in one place. It raises forecast-based overrun alerts and draws owner-level charts.

Stack: Go · net/http · templ · HTMX 4 · Tailwind 4 · PostgreSQL 18 (pgx v5, sqlc, goose) · ECharts · Gotenberg.

The full research, domain rules and 8-week build plan are in [docs/research-report.md](docs/research-report.md). Architecture choices are in [DECISIONS.md](DECISIONS.md), and the demo narrative the seed data must tell is in [SEED_STORIES.md](SEED_STORIES.md).

## Quick start

You need Go (the version in `go.mod`), Docker, GNU make and a POSIX shell (Git Bash works on Windows).

```sh
cp .env.example .env      # set POSTGRES_PASSWORD (same value in the two URLs) and SEED_PASSWORD
make tools                # downloads the Tailwind CLI and sqlc into bin/
make db-up seed           # starts Postgres + Gotenberg, loads the demo logins and projects
make dev                  # generates code and runs the app
```

Open http://localhost:8080 and log in as `owner@cbms.demo`, `pm@cbms.demo`, `supervisor@cbms.demo` or `admin@cbms.demo`. Every demo login uses the password in your `SEED_PASSWORD`. http://localhost:8080/healthz returns `ok` when the database is reachable.

## Common tasks

| Command | What it does |
|---|---|
| `make dev` | Run the app against the compose database |
| `make test` | All tests; database tests use `TEST_DATABASE_URL` (the `cbms_test` database) |
| `make generate` | templ + sqlc + Tailwind |
| `make vet` | `go vet` + staticcheck |
| `make docker` | Build the production image |
| `docker compose --profile app up --build` | Run the whole stack in containers |

## Layout

```
cmd/app/            HTTP server (runs migrations on start)
internal/config/    env-based configuration
internal/db/        migrations/*.sql (goose), queries/*.sql (sqlc), dbgen/ (generated)
internal/domain/    money, forecast, labour, alert rules: pure functions, unit-tested
internal/web/       handlers, middleware, views/*.templ, static/
internal/jobs/      alert evaluation, digests (Week 6)
internal/importer/  Excel BOQ import (Week 3)
internal/report/    PDF and Excel output (Week 7)
deploy/             compose init scripts, later Caddy and backups
```

Generated code (`*_templ.go`, `internal/db/dbgen/`) is committed. CI fails if it is out of date.

## Status

- **Week 0 (setup):** done.
- **Week 1:** done. This covers the full schema (migrations 00002–00006), the money helper (₹1,23,45,678.90 and ₹14.20 L), login and logout, roles, and project-membership checks.
- **Week 2:** done. This covers creating projects and editing their settings, the cost-head tree (two levels, inline edit, reorder, alert thresholds), areas (tower → floor → zone), manual BOQ entry with qty × rate, and an audit log of every change.
- **Week 3:** done. This covers Excel BOQ import (upload, column mapping, preview with row errors, commit), the Excel template and BOQ export, approving the original budget (version 1), and variations and transfers that produce the revised budget. A 300-row sample with 5 bad rows is in `internal/importer/testdata/sample-boq-300.xlsx`.
- **Week 4:** done. This covers vendors, commitments (POs, work orders, labour contracts), bills and RA bills with GST, TDS and retention and a photo of the bill, progress measurements, and the cost report: OB, RB, committed, actual, ETC, EAC and VAC per cost head, with a quantity-based forecast, manual overrides and a drill-down per head. The figures are checked against the hand calculation in `docs/week4-cost-report-check.md`.
- **Week 5:** done. This covers trades (with Hindi names), effective-dated wage rates, a labour-norm library with sources (editable defaults), BOQ items linked to activities and split by area, labour plan generation, a mobile attendance form, and planned vs actual man-days and ₹ by area, against the plan for the work done.
- **Week 6:** done. This covers the alert engine, which applies the budget-used, forecast-overrun, spend-ahead-of-work, rate-drift and labour-overrun rules after every change and hourly. Alerts escalate only upward and resolve with a 2-point margin. It also adds an alert centre with "mark as seen" and links to the figures, immediate emails for critical and forecast alerts, and an 08:00 IST digest for the rest. Set `SMTP_*` and `APP_BASE_URL` in `.env` to send real email; otherwise emails go to the log.
- **Week 7:** done. This covers the owner dashboard (KPIs, what needs attention, and charts of budget by head, budget to forecast, cumulative cost, monthly cost, top overrun items, labour per week and a labour heat map, each with a table view), a portfolio page, the Monthly Cost Report as a printable page and a PDF through Gotenberg (set `GOTENBERG_URL`), a combined Excel workbook, and `make seed`, which builds the Aravali Heights demo through the app's own forms. See SEED_STORIES.md for the figures.
- **Week 8:** done in the repo. This covers Hindi labels on the supervisor screens (attendance, bills, progress, alerts, and the tab bar, with site tabs first for supervisors), a spinner and double-submit guard on every save, phone layouts checked at 360 px, the production stack (`deploy/compose.prod.yaml`: Caddy HTTPS, nightly backups), a smoke test, a demo reset script, and the 10-minute demo script run twice by `TestSeedStories`. CI rehearses the whole deploy on every push. Putting it on a real VPS is in [docs/deploy.md](docs/deploy.md); after one-time setup, `.github/workflows/deploy.yml` deploys every green `main` to it.

See the week-by-week table in section 5 of the research report.
