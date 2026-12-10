# Deploying the demo to a VPS

The production stack is `deploy/compose.prod.yaml`:

| Service | What it does |
|---|---|
| Caddy | HTTPS on ports 80/443. It gets and renews the Let's Encrypt certificate itself. |
| App | The app, built from the `Dockerfile`. |
| Postgres | The database, Postgres 18. |
| Gotenberg | Makes the PDF reports. |
| Backup | Runs a nightly backup. |

Only Caddy is reachable from outside. CI runs this same stack on `https://localhost` on every push (the `deploy` job): it seeds, runs the smoke test twice, backs up, restores the backup, resets the demo and smoke-tests again.

## 1. The server

- **Size:** Ubuntu 24.04 LTS, 2 vCPU, 4 GB RAM, 40 GB disk. Gotenberg's Chromium needs about 1 GB while it makes a PDF.
  - Any Indian region of a mainstream provider works, for low latency to NCR.
- **DNS:** an A record for the demo name (for example `cbms-demo.<your-domain>`) pointing at the server's IP. Check it before step 3:

  ```sh
  dig +short cbms-demo.<your-domain>
  ```
- **Firewall:** open 22, 80 and 443/tcp, and 443/udp (HTTP/3). Close everything else.
- **Docker:** install Docker Engine and the compose plugin from Docker's apt repository, following Docker's own install guide for Ubuntu. Add your user to the `docker` group.

## 2. The code and the secrets

The repository is private. Give the server a read-only deploy key, then clone:

```sh
git clone git@github.com:Piyush1803/construction-budget-management-system.git cbms
cd cbms
```

Create `.env` in the repo root. Never commit it.

```sh
DOMAIN=cbms-demo.<your-domain>
ACME_EMAIL=<an inbox you read>   # Let's Encrypt expiry notices
POSTGRES_PASSWORD=<long random>  # openssl rand -hex 24
# Optional: real alert emails. Without SMTP_HOST they go to the app log.
SMTP_HOST=
SMTP_PORT=587
SMTP_USERNAME=
SMTP_PASSWORD=
SMTP_FROM=CBMS <alerts@your-domain>
# Optional backup settings (defaults shown): local time, days kept.
BACKUP_AT=02:30
BACKUP_KEEP_DAYS=14
```

Then restrict it:

```sh
chmod 600 .env
```

## 3. Start, seed and check

```sh
docker compose -f deploy/compose.prod.yaml --env-file .env up -d --build --wait
read -rs SEED_PASSWORD; export SEED_PASSWORD   # the password for every demo login
docker compose -f deploy/compose.prod.yaml --env-file .env run --rm -e SEED_PASSWORD --entrypoint /seed app
sh deploy/smoke.sh "https://$DOMAIN" owner@cbms.demo "$SEED_PASSWORD"
```

- **Logins:** the seed prints one per role: `admin@`, `owner@`, `pm@` and `supervisor@cbms.demo`.
- **Smoke test:** it checks health, login, the dashboard, the PDF and the Excel workbook, and ends with `smoke test passed`.
- **Phone check:** open the URL on a phone and log in as the supervisor.

## 4. Before each demo

The demo script adds a project and a steel bill. The bill pushes Superstructure past 10% over budget, so its alert turns critical. To put the exact SEED_STORIES.md figures back, run:

```sh
SEED_PASSWORD=... sh deploy/reset-demo.sh
```

This takes a backup first and then re-seeds, which takes about 1–2 minutes. The seed dates its six months of actuals back from the day it runs. Reset on the morning of the demo, so "today" in the figures is the demo day.

Rehearse the 10-minute script (SEED_STORIES.md) twice. `TestSeedStories` runs the same eight steps twice on every push.

## 5. Backups and restore

**What gets backed up:** every night at `BACKUP_AT` (IST), the `backup` service writes two files to `./backups/` and deletes ones older than `BACKUP_KEEP_DAYS`:

- `cbms-YYYYMMDD-HHMM.dump`: the database, as `pg_dump -Fc`;
- `attachments-….tar.gz`: the bill photos.

**Back up now:**

```sh
docker compose -f deploy/compose.prod.yaml --env-file .env exec backup /bin/sh /backup.sh now
```

**Off-site copy:** a backup on the same disk is not a backup. Copy `./backups` off the server daily, for example with a cron job that runs `rclone copy` or `rsync` to object storage or another machine. Which target to use is your choice.

**Restore** (replaces the database):

```sh
C="docker compose -f deploy/compose.prod.yaml --env-file .env"
$C stop app
$C exec -T db sh -ec 'dropdb -U cbms --force cbms && createdb -U cbms cbms'
$C exec -T backup pg_restore -h db -U cbms -d cbms --no-owner /backups/cbms-YYYYMMDD-HHMM.dump
$C start app
# Bill photos:
$C run --rm --entrypoint sh -v cbms-prod_attachments:/a backup -c 'tar -xzf /backups/attachments-YYYYMMDD-HHMM.tar.gz -C /a'
```

CI restores a fresh backup on every push and checks that it has the cost entries.

## 6. Updating and logs

```sh
git pull
docker compose -f deploy/compose.prod.yaml --env-file .env up -d --build --wait
docker compose -f deploy/compose.prod.yaml --env-file .env logs -f app   # JSON logs
```

Migrations run when the app starts. Take a backup before pulling a version that adds a migration.
