#!/usr/bin/env bash
set -euo pipefail

context=${CONTEXT:-kind-telemetry-lab}
printf 'utc\tcpu_pct\tcurrent\tdesired\tready\n'
while true; do
  time_utc=$(date -u +%FT%TZ)
  hpa=$(kubectl --context "$context" -n telemetry get hpa telemetry -o jsonpath='{.status.currentMetrics[0].resource.current.averageUtilization}{"\t"}{.status.currentReplicas}{"\t"}{.status.desiredReplicas}')
  ready=$(kubectl --context "$context" -n telemetry get deploy telemetry -o jsonpath='{.status.readyReplicas}')
  printf '%s\t%s\t%s\n' "$time_utc" "$hpa" "$ready"
  sleep 5
done
