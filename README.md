# Construction Budget Management System (CBMS)

A cost-control cockpit for Indian builders. For each cost head it keeps the budget, commitments, actuals, forecast and labour in one place. It raises forecast-based overrun alerts and draws owner-level charts.

Stack: Go · net/http · templ · HTMX 4 · Tailwind 4 · PostgreSQL 18 (pgx v5, sqlc, goose) · ECharts · Gotenberg.

The full research, domain rules and 8-week build plan are in [docs/research-report.md](docs/research-report.md). Architecture choices are in [DECISIONS.md](DECISIONS.md), and the demo narrative the seed data must tell is in [SEED_STORIES.md](SEED_STORIES.md).

## Quick start

You need Go (the version in `go.mod`), Docker, GNU make and a POSIX shell (Git Bash works on Windows).

```sh
cp .env.example .env      # then set POSTGRES_PASSWORD (and the same value in the two URLs)
make tools                # downloads the Tailwind CLI into bin/
make dev                  # starts Postgres + Gotenberg, generates code, runs the app
```

Open http://localhost:8080. The home page shows the organisation name read from Postgres. http://localhost:8080/healthz returns `ok` when the database is reachable.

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

Week 0 (setup) is done. See the week-by-week table in section 5 of the research report.
