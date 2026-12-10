#!/bin/sh
# Smoke test of a running deployment, as the demo owner:
#   deploy/smoke.sh https://demo.example.com owner@cbms.demo "$SEED_PASSWORD"
# Checks health, login, the Aravali Heights dashboard, the PDF report and the
# Excel workbook. Exits non-zero on the first failure. Pass CURL_OPTS=-k for a
# self-signed certificate (CI uses Caddy's local CA on https://localhost).
set -eu
BASE="${1:?base URL, e.g. https://demo.example.com}"
EMAIL="${2:?login email}"
PASSWORD="${3:?password}"
CURL="curl -fsS ${CURL_OPTS:-} --retry 3 --retry-all-errors --max-time 60"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
jar="$work/cookies"

fail() { echo "FAIL: $*" >&2; exit 1; }
step() { printf '%-40s' "$1"; }

step "health"
$CURL "$BASE/healthz" >/dev/null || fail "GET /healthz"
echo ok

step "login as $EMAIL"
code=$($CURL -o /dev/null -w '%{http_code}' -c "$jar" -b "$jar" \
	--data-urlencode "email=$EMAIL" --data-urlencode "password=$PASSWORD" --data-urlencode "next=/projects" \
	"$BASE/login") || fail "POST /login"
[ "$code" = 303 ] || fail "login returned $code, want 303 (wrong password, or not seeded?)"
echo ok

step "project list"
$CURL -b "$jar" "$BASE/projects" >"$work/projects.html" || fail "GET /projects"
id=$(grep -o 'href="/projects/[0-9a-f-]\{36\}"[^>]*><div[^>]*><h2[^>]*>Aravali Heights' "$work/projects.html" |
	grep -o '[0-9a-f]\{8\}-[0-9a-f-]\{27\}' | head -1)
[ -n "$id" ] || fail "Aravali Heights is not in the project list (run the seed)"
echo "ok ($id)"
p="$BASE/projects/$id"

step "dashboard"
$CURL -b "$jar" "$p/dashboard" >"$work/dash.html" || fail "GET dashboard"
grep -q 'over budget' "$work/dash.html" || fail "dashboard has no 'over budget' figure"
grep -q 'chart-' "$work/dash.html" || fail "dashboard has no charts"
echo ok

step "monthly report PDF"
start=$(date +%s)
$CURL -b "$jar" -o "$work/report.pdf" "$p/report.pdf" || fail "GET report.pdf (is Gotenberg running?)"
took=$(($(date +%s) - start))
head -c 5 "$work/report.pdf" | grep -q '%PDF-' || fail "report.pdf is not a PDF"
echo "ok ($(wc -c <"$work/report.pdf") bytes, ${took}s)"

step "Excel workbook"
$CURL -b "$jar" -o "$work/report.xlsx" "$p/report.xlsx" || fail "GET report.xlsx"
head -c 2 "$work/report.xlsx" | grep -q 'PK' || fail "report.xlsx is not an xlsx"
echo ok

echo "smoke test passed"
