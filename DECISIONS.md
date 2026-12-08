# Decisions

Newest first. Each entry gives what was decided, why, and what would make us revisit it.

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
