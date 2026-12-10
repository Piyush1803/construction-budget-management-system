#!/bin/sh
# Puts the demo back to the exact SEED_STORIES.md figures before a demo:
# takes a backup, drops the database, lets the app re-create the schema and
# re-seeds it. Everything entered since the last seed is lost (it is in the
# backup). Run from the repo root on the VPS:
#   SEED_PASSWORD=... sh deploy/reset-demo.sh
set -eu
: "${SEED_PASSWORD:?set SEED_PASSWORD (the password for every demo login)}"
COMPOSE="docker compose -f deploy/compose.prod.yaml --env-file .env"

echo "backup first…"
$COMPOSE exec -T backup /bin/sh /backup.sh now

echo "re-creating the database…"
$COMPOSE stop app
$COMPOSE exec -T db sh -ec 'dropdb -U cbms --if-exists --force cbms && createdb -U cbms cbms'
$COMPOSE start app

echo "waiting for the app to apply the migrations…"
i=0
until $COMPOSE exec -T db psql -U cbms -d cbms -tAc "SELECT to_regclass('public.users')" 2>/dev/null | grep -q users; do
	i=$((i + 1))
	[ "$i" -lt 60 ] || { echo "the app did not create the schema; see: $COMPOSE logs app" >&2; exit 1; }
	sleep 2
done

echo "seeding…"
$COMPOSE run --rm -e SEED_PASSWORD="$SEED_PASSWORD" --entrypoint /seed app
echo "demo reset done"
