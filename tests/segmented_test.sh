#!/usr/bin/env sh
# Real services behind the generated firewall: what must work, and what must not.
set -eu
cd "$(dirname "$0")/.."
export MSYS_NO_PATHCONV=1
dc() { docker compose -f lab/segmented/compose.yml "$@"; }
dc up -d --build
trap 'dc down -v >/dev/null 2>&1' EXIT
fail() { echo "FAIL $1"; dc ps -a; dc logs --tail 15; exit 1; }
# tcp FROM IP PORT: succeeds when a TCP connection can be opened.
tcp() { docker run --rm --network "container:$(dc ps -q "$1")" benteng-segmented-user nc -z -w 2 "$2" "$3" >/dev/null 2>&1; }
allow() { tcp "$1" "$2" "$3" || fail "$1 should reach $2:$3"; echo "ok   allowed  $1 -> $2:$3"; }
deny() { if tcp "$1" "$2" "$3"; then fail "$1 must not reach $2:$3"; fi; echo "ok   blocked  $1 -> $2:$3"; }

i=0
until [ "$(curl -s -o /dev/null -w '%{http_code}' --max-time 3 http://127.0.0.1:8090/readyz || true)" = 200 ]; do
  i=$((i + 1)); [ $i -lt 60 ] || fail "service did not become ready from the WAN side"; sleep 1
done
echo "ok   WAN -> gateway DNAT -> HAProxy -> Klyro -> PostgreSQL"

allow user 10.10.30.100 80
deny  user 10.10.40.11 5432
deny  user 10.10.20.11 30080
allow klyro1 10.10.40.11 5432
deny  edge 10.10.40.11 5432
allow edge 10.10.20.11 30080
allow prometheus 10.10.20.11 30091
deny  prometheus 10.10.40.11 5432
deny  internet 10.10.40.11 5432
deny  internet 10.10.20.11 30080

i=0
until dc exec -T prometheus wget -qO- 'http://127.0.0.1:9090/api/v1/query?query=sum(up)' | grep -q '"2"'; do
  i=$((i + 1)); [ $i -lt 30 ] || fail "Prometheus cannot scrape through the firewall"; sleep 1
done
echo "ok   Prometheus scrapes both instances across VLANs"
docker stats --no-stream --format '{{.MemUsage}}' $(dc ps -q) | awk '{v=$1+0; if ($1 ~ /GiB/) v*=1024; t+=v} END {printf "lab memory: %.0f MiB\n", t}'
echo "segmented lab test passed"
