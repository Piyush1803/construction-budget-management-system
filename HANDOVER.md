# Handover: Windows PC → MacBook (2026-12-10)

Temporary note. Read it once on the MacBook, then delete it in a commit.

## Where the project stands

- All 8 weeks of the plan in `docs/research-report.md` §5 are done in code.
- Last commits:
  - `939bc76`: Week 7, dashboards, PDF and Excel reports, demo seed.
  - `f5ae5d0`: Week 8, Hindi labels, loading states, production stack and the demo rehearsal.
  - `0cf5930`: the CD workflow, `.github/workflows/deploy.yml`.
- `ci` is green on `main`. Its `deploy` job rehearses the whole production stack on `https://localhost`:
  - seed;
  - smoke test, run three times;
  - backup, then restore;
  - demo reset.
- `deploy.yml` runs after every green `ci` on `main`, or by hand from the Actions tab. It skips with a notice until the `production` environment has its secrets.
- **Not done yet:**
  1. the real VPS deploy;
  2. testing on a real cheap Android phone.

## Next job: first deploy to the VPS

The full runbook is `docs/deploy.md`. In order:

1. **Server:** install Docker and the compose plugin, and open ports 80 and 443 only (plus SSH). Section 1.
2. **Folder and user:** create a `deploy` user in the `docker` group and the folder `/srv/cbms`. Section 2.
3. **Server `.env`:** write `/srv/cbms/.env` with `chmod 600`. It needs these values:
   - `DOMAIN`
   - `ACME_EMAIL`
   - `POSTGRES_PASSWORD`
   - SMTP settings, which are optional. Without them, alert emails go to the app log.

   Generate the password on the server (`openssl rand -hex 24`). Never paste them into chat or a commit. Section 2.
4. **DNS:** point the demo name (for example `cbms-demo.<domain>`) at the VPS with an A record. Do this before the first start, so Caddy can get its certificate.
5. **Deploy key and known host:** create both as described in section 7.
6. **GitHub secrets:** in the `production` environment, set:
   - `VPS_HOST`
   - `VPS_USER=deploy`
   - `VPS_PORT`
   - `VPS_SSH_KEY`
   - `VPS_KNOWN_HOSTS`
   - `DEPLOY_PATH=/srv/cbms`

   Also set the variable `DEMO_URL`. You can do all of this with `gh secret set … --env production` and `gh variable set DEMO_URL --env production`.
7. **First deploy:** run the deploy workflow.
8. **Seed:** on the VPS, run the seed as in section 3. It asks for `SEED_PASSWORD` with `read -rs`, and that password is used for every demo login. It is not stored in `.env`.
9. **Last secret:** add `SEED_PASSWORD` as a GitHub secret too, then re-run the workflow. The smoke test then logs in and checks the dashboard, PDF and Excel, not only `/healthz`.
10. **Off-site backup:** set up a copy of `/srv/cbms/backups` to somewhere off the server (not done yet).

## Developing on the Mac

```sh
brew install go          # version in go.mod (1.27)
cp .env.example .env     # set POSTGRES_PASSWORD (same value in both URLs) and SEED_PASSWORD
make tools               # Tailwind + sqlc for darwin/arm64 into bin/
make db-up seed          # Postgres + Gotenberg in Docker, demo data
make dev                 # http://localhost:8080, log in as owner@cbms.demo / your SEED_PASSWORD
make test && make vet    # must pass before every commit
```

`bin/` and `.env` are git-ignored, so the Mac needs its own copies.

On Windows, Docker and `make` did not work, so tests ran against an embedded Postgres. None of that applies on the Mac: use plain `make`.

## Rules (also in CLAUDE.md)

- **Commits:** author is Piyush Dhanwal only. No `Co-Authored-By` or AI trailer. Set the repo-local git `user.name` and `user.email` on the Mac before the first commit.
- **Staging:** stage explicit paths only. Never `git add -A` or `git add .`.
- **History:** never force-push.
- **Secrets:** only in `.env` on each machine, and in GitHub environment secrets.
- **Money:** `int64` paise, never float.
- **Database:** sqlc for every query. Migrations are append-only and a human reviews each one.
- **Generated code:** after editing `.templ` or SQL files, run `make templ` / `make sqlc` and commit what they generate.

## Things worth knowing

- **Demo flow:**
  - The step-by-step demo script is tested by `internal/seed/demo_test.go`, and `SEED_STORIES.md` describes the stories.
  - Step 6 (a supervisor's steel bill on SS-02) pushes story 5's alert from high to critical.
  - Before a client demo, run `deploy/reset-demo.sh` (runbook section 4).
- **Architecture:** reasons for the architecture choices are in `DECISIONS.md`, one entry per week. For example, attachments stay on a local Docker volume and are not moved to S3.
- **Production stack:** `deploy/compose.prod.yaml` runs these services:
  - Caddy (automatic HTTPS);
  - the app (distroless image, runs as uid 65532);
  - Postgres 18;
  - Gotenberg;
  - a nightly backup service (`pg_dump` plus the attachments, kept 14 days, at times in Asia/Kolkata).
