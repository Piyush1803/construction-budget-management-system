# Decisions

Newest first. Each entry gives what was decided, why, and what would make us revisit it.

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
