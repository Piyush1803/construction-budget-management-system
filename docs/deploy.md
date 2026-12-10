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

## 1b. A server that already runs nginx on 80/443

If the VPS already serves other sites with nginx, Caddy cannot take ports 80 and 443. Leave nginx as the front door instead:

1. In `/srv/cbms/.env` (section 2), add:

   ```sh
   CADDY_REPLICAS=0   # do not start Caddy
   APP_PORT=8090      # the app listens on 127.0.0.1:8090 only; pick a free port
   ```

   `ACME_EMAIL` must still be set (compose checks it), but nothing uses it.
2. Add an nginx site, `/etc/nginx/sites-available/<DOMAIN>.conf`, and link it into `sites-enabled`:

   ```nginx
   server {
       server_name cbms-demo.<your-domain>;
       client_max_body_size 25m;   # the app limits each upload itself
       location / {
           proxy_pass http://127.0.0.1:8090;
           proxy_http_version 1.1;
           proxy_set_header Host $host;
           proxy_set_header X-Real-IP $remote_addr;
           proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
           proxy_set_header X-Forwarded-Proto $scheme;
           proxy_read_timeout 120s;  # the PDF report can take a few seconds
       }
       listen 80;
       listen [::]:80;
   }
   ```
3. Run `nginx -t && systemctl reload nginx`, then `certbot --nginx -d <DOMAIN>`. Certbot adds HTTPS and the http→https redirect, and its timer renews the certificate.

The rest of this runbook is the same: the deploy workflow, backups, the seed and the demo reset all use the same compose file.

## 2. Deploy user, folder and secrets (one time, on the VPS)

GitHub Actions deploys the code (section 7). The VPS only needs a user that can run Docker, a folder, and the `.env`:

```sh
sudo adduser --disabled-password --gecos "" deploy
sudo usermod -aG docker deploy
sudo install -d -o deploy -g deploy /srv/cbms
# Paste the public half of the deploy key (section 7) into this file:
sudo -u deploy sh -c 'install -d -m 700 ~/.ssh && cat >> ~/.ssh/authorized_keys'
```

Create `/srv/cbms/.env`, owned by `deploy`. It never leaves the VPS, and the deploy never overwrites it.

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

The first deploy (section 7) starts the stack. Then seed it once, as `deploy` in `/srv/cbms`:

```sh
read -rs SEED_PASSWORD; export SEED_PASSWORD   # the password for every demo login
docker compose -f deploy/compose.prod.yaml --env-file .env run --rm -e SEED_PASSWORD --entrypoint /seed app
sh deploy/smoke.sh "https://$(grep ^DOMAIN= .env | cut -d= -f2)" owner@cbms.demo "$SEED_PASSWORD"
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

## 6. Logs

```sh
cd /srv/cbms
docker compose -f deploy/compose.prod.yaml --env-file .env logs -f app   # JSON logs
cat REVISION                                                            # the commit that is live
```

Migrations run when the app starts. Every deploy takes a backup first.

## 7. Continuous deployment with GitHub Actions

`.github/workflows/deploy.yml` runs after `ci` passes on `main`, and on demand from **Actions → deploy → Run workflow**. On the VPS it:

1. takes a backup;
2. copies the commit to `DEPLOY_PATH` with rsync over SSH (`.env`, `backups/` and `data/` are never touched);
3. runs `docker compose up -d --build --wait`;
4. runs `deploy/smoke.sh` against `DEMO_URL`.

Until the settings below exist, it skips with a notice.

**Deploy key:** a dedicated key, used only for this:

```sh
ssh-keygen -t ed25519 -N "" -C cbms-deploy -f cbms-deploy
```

`cbms-deploy.pub` goes into `~deploy/.ssh/authorized_keys` on the VPS. `cbms-deploy` goes into GitHub, then delete both local files.

**Known host:** from the VPS itself, so the host key is not taken on trust from the network:

```sh
ssh-keyscan -t ed25519 localhost | sed "s/^localhost/<VPS IP or name>/"
```

Use the same name or IP as in `VPS_HOST`. If SSH is not on port 22, the line must start with `[name]:port`.

**GitHub:** go to **Settings → Environments → New environment** and name it `production`. Optionally, add yourself as a required reviewer, so each deploy waits for your click. Then add these:

| Kind | Name | Value |
|---|---|---|
| Secret | `VPS_HOST` | server IP or name |
| Secret | `VPS_USER` | `deploy` |
| Secret | `VPS_PORT` | SSH port (optional; default 22) |
| Secret | `VPS_SSH_KEY` | the private key `cbms-deploy` |
| Secret | `VPS_KNOWN_HOSTS` | the known-host line above |
| Secret | `DEPLOY_PATH` | `/srv/cbms` |
| Secret | `SEED_PASSWORD` | the demo password, for the smoke test login. Add it **after** the first seed: before that there is no login, and only `/healthz` is checked. |
| Variable | `DEMO_URL` | `https://cbms-demo.<your-domain>` |

**Rollback:** run the workflow from an older commit (**Run workflow → Use workflow from**, a tag or branch), or revert the commit on `main`.
