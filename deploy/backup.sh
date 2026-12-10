#!/bin/sh
# Nightly backup, run by the `backup` service in deploy/compose.prod.yaml.
# Writes a pg_dump (custom format) and a tar of the bill attachments to
# /backups, and keeps the last $KEEP_DAYS days. Copy /backups off the VPS
# (docs/deploy.md) — a backup on the same disk is not a backup.
set -eu
KEEP_DAYS="${KEEP_DAYS:-14}"
AT="${BACKUP_AT:-02:30}" # local time (TZ), HH:MM

backup() {
	ts=$(date +%Y%m%d-%H%M)
	pg_dump -h db -U cbms -d cbms -Fc -f "/backups/cbms-$ts.dump.part"
	mv "/backups/cbms-$ts.dump.part" "/backups/cbms-$ts.dump"
	tar -czf "/backups/attachments-$ts.tar.gz.part" -C /attachments .
	mv "/backups/attachments-$ts.tar.gz.part" "/backups/attachments-$ts.tar.gz"
	find /backups -name 'cbms-*.dump' -mtime "+$KEEP_DAYS" -delete
	find /backups -name 'attachments-*.tar.gz' -mtime "+$KEEP_DAYS" -delete
	echo "backup $ts done: $(du -h "/backups/cbms-$ts.dump" | cut -f1) database"
}

if [ "${1:-}" = "now" ]; then
	backup
	exit 0
fi

while true; do
	now=$(date +%s)
	next=$(date -d "$(date +%Y-%m-%d) $AT" +%s 2>/dev/null || echo 0)
	[ "$next" -le "$now" ] && next=$((next + 86400))
	[ "$next" -le 86400 ] && next=$((now + 86400)) # date -d failed: run daily from now
	sleep $((next - now))
	backup || echo "backup FAILED" >&2
done
