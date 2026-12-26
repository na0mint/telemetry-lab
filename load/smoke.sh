#!/usr/bin/env bash
set -euo pipefail

url=${BASE_URL:-http://127.0.0.1:18080}
get() { curl -fsS -H 'Host: telemetry.localhost' "$url/$1"; }
post() {
  curl -fsS -H 'Host: telemetry.localhost' -H 'Content-Type: application/json' \
    --data "$1" "$url/metrics"
}

printf '$ POST /metrics\n'
post "{\"timestamp\":\"$(date -u +%FT%TZ)\",\"cpu\":36.5,\"rps\":510}" | python3 -m json.tool
printf '\n$ GET /analyze (cached) ↔ GET /analyze?mode=raw\n'
match=false
# Concurrent writers can publish a different snapshot between the two reads.
for attempt in {1..20}; do
  cached=$(get analyze)
  raw=$(get 'analyze?mode=raw')
  if [ "$cached" = "$raw" ]; then
    match=true
    break
  fi
done
"$match"
printf 'Response bodies match (bytes=%s)\n' "${#cached}"
printf '\n$ Invalid POST /metrics\n'
status=$(curl -sS -o /dev/null -w '%{http_code}' -H 'Host: telemetry.localhost' --data '{}' "$url/metrics")
[ "$status" = 400 ]
printf 'HTTP %s\n' "$status"
printf '\n$ GET /metrics (Prometheus counters)\n'
get metrics | awk '/^telemetry_(anomalies|scored|queue_dropped|cache_errors)_total /'
