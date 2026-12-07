# CBMS — instructions for coding agents

Read [docs/research-report.md](docs/research-report.md) sections 2–5 before changing domain logic, the schema or the plan. Read [DECISIONS.md](DECISIONS.md) and [SEED_STORIES.md](SEED_STORIES.md) before changing seed data or architecture.

## Non-negotiable rules
- **Money is `int64` paise** in Go and `bigint` paise in Postgres. Never use float for money. Use `shopspring/decimal` only for qty × rate, then round to paise. Format ₹ with Indian grouping (1,00,00,000) through the one helper in `internal/domain`.
- **Quantities** are `numeric(14,3)`.
- **sqlc for every query, no ORM.** Write SQL in `internal/db/queries/*.sql`, then run `make sqlc`. Never edit `internal/db/dbgen/` by hand.
- **Migrations are append-only goose files** in `internal/db/migrations/` (`NNNNN_name.sql`, with `-- +goose Up/Down`). Never edit a migration that has been pushed; add a new one. A human reviews every migration.
- **Every handler checks project membership**, in middleware *and* in the query (`WHERE project_id = ANY(...)`).
- **Domain functions are pure and test-first** (table tests in `internal/domain`).
- **Never overwrite the original budget**: variations and transfers are separate records that produce the revised budget.
- **Forms that create entries are idempotent** through a client-generated `client_uuid` column with a unique index.
- **HTMX 4: inheritance is explicit.** Write `hx-target:inherited="…"` etc. on a parent; a plain `hx-target` on a parent does not apply to children.
- Keep pages light: server-rendered templ + HTMX, ECharts only for charts, no SPA framework.

## Workflow
- After editing `.templ` files run `make templ`; after SQL changes run `make sqlc`. Commit the generated code.
- `make test` and `make vet` must pass before a commit.
- Commits are authored by Piyush Dhanwal only. **Do not add `Co-Authored-By` or any AI attribution trailer to commits or PRs in this repo.**
- Stage explicit paths. Never `git add -A` / `git add .`.
- Secrets live only in `.env` (git-ignored). Never write a password or token into a tracked file.
