#!/usr/bin/env sh
# End-to-end test of the local lab: smoke, failover (chaos) and restore (DR).
set -eu
cd "$(dirname "$0")/.."
export MSYS_NO_PATHCONV=1
dc() { docker compose -f lab/compose.yml "$@"; }
base=http://127.0.0.1:8080
auth="Authorization: Bearer ${API_TOKEN:-lab-token}"
status() { curl -s -o /dev/null -w '%{http_code}' --max-time 5 "$@" || true; }
expect() { # expect CODE DESCRIPTION curl-args...
  want=$1 what=$2; shift 2
  got=$(status "$@")
  [ "$got" = "$want" ] || { echo "FAIL $what: got $got, want $want"; exit 1; }
  echo "ok   $what ($got)"
}
wait_for() { # wait_for CODE URL
  i=0
  until [ "$(status "$2")" = "$1" ]; do
    i=$((i + 1)); [ $i -lt 60 ] || { echo "FAIL timeout waiting for $2"; dc logs --tail 20; exit 1; }
    sleep 1
  done
}

dc up -d --build
trap 'dc down -v >/dev/null 2>&1' EXIT
wait_for 200 $base/readyz

code="t$(date +%s)"
expect 401 "API rejects anonymous writes" -X POST $base/api/links -d '{"url":"https://go.dev"}'
expect 201 "create link" -X POST $base/api/links -H "$auth" -d "{\"url\":\"https://go.dev\",\"alias\":\"$code\"}"
expect 302 "redirect" $base/$code

echo "--- chaos: stop one instance"
dc stop klyro1 >/dev/null 2>&1
failed=0
for _ in $(seq 1 50); do
  [ "$(status $base/$code)" = 302 ] || failed=$((failed + 1))
done
[ $failed -eq 0 ] || { echo "FAIL $failed/50 requests failed during failover"; exit 1; }
echo "ok   50/50 requests served with one instance down"
dc start klyro1 >/dev/null 2>&1

echo "--- disaster recovery: dump, destroy, restore"
dc exec -T postgres pg_dump -U klyro --format=custom -f /tmp/klyro.dump klyro
dc exec -T postgres psql -U klyro -q -c 'DROP TABLE links'
expect 500 "data is gone" $base/$code
started=$(date +%s)
dc exec -T postgres pg_restore -U klyro -d klyro --clean --if-exists /tmp/klyro.dump
expect 302 "restored link redirects" $base/$code
echo "ok   restore took $(($(date +%s) - started))s"

i=0
until curl -s "http://127.0.0.1:9090/api/v1/query?query=sum(up)" | grep -q '"2"'; do
  i=$((i + 1)); [ $i -lt 30 ] || { echo "FAIL Prometheus does not see both instances"; exit 1; }
  sleep 1
done
echo "ok   Prometheus scrapes both instances"
echo "lab test passed"
