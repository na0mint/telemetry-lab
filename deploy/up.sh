#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
KIND=${KIND:-kind}
HELM=${HELM:-helm}
name=telemetry-lab
context=kind-$name

k() { kubectl --context "$context" "$@"; }
h() { "$HELM" --kube-context "$context" "$@"; }

if ! "$KIND" get clusters | grep -Fxq "$name"; then
  "$KIND" create cluster --name "$name" --image kindest/node:v1.32.5 --config deploy/kind.yaml --wait 120s
fi
docker build -t telemetry-lab:1.0.0 .
"$KIND" load docker-image telemetry-lab:1.0.0 --name "$name"
for namespace in telemetry monitoring; do
  k create namespace "$namespace" --dry-run=client -o yaml | k apply -f -
done
if ! k -n telemetry get secret redis-auth >/dev/null 2>&1; then
  openssl rand -hex 24 | tr -d '\n' |
    k -n telemetry create secret generic redis-auth --from-file=redis-password=/dev/stdin
fi

if ! k -n kube-system get deployment metrics-server >/dev/null 2>&1; then
  k apply -f https://github.com/kubernetes-sigs/metrics-server/releases/download/v0.7.2/components.yaml
fi
k -n kube-system patch deployment metrics-server --patch-file deploy/metrics-server-patch.yaml
h upgrade --install redis oci://registry-1.docker.io/bitnamicharts/redis \
  --version 21.2.14 -n telemetry -f deploy/redis-values.yaml --wait --timeout 180s
h upgrade --install nginx oci://ghcr.io/nginx/charts/nginx-ingress \
  --version 2.4.3 -n ingress-nginx --create-namespace -f deploy/nginx-values.yaml --wait --timeout 180s

# Apply replicas only on first installation. HPA controls the scale on later runs.
if k -n telemetry get deployment telemetry >/dev/null 2>&1; then
  sed '/^  replicas: 2$/d' deploy/app.yaml | k apply --server-side --field-manager=telemetry-lab -f -
  k -n telemetry rollout restart deployment/telemetry
else
  k apply --server-side --field-manager=telemetry-lab -f deploy/app.yaml
fi
k -n telemetry rollout status deployment/telemetry --timeout=120s

"$HELM" repo add prometheus-community https://prometheus-community.github.io/helm-charts --force-update
"$HELM" repo add grafana https://grafana.github.io/helm-charts --force-update
h upgrade --install telemetry-prometheus prometheus-community/prometheus --version 31.3.1 \
  -n monitoring -f deploy/prometheus-values.yaml --wait --timeout 180s
k -n monitoring create configmap telemetry-dashboards --from-file=deploy/dashboards --dry-run=client -o yaml | k apply -f -
h upgrade --install telemetry-grafana grafana/grafana --version 10.5.15 \
  -n monitoring -f deploy/grafana-values.yaml --wait --timeout 180s
