"""Export Prometheus JSON series for the measured phases."""
import datetime as dt
import json
import os
from pathlib import Path
from urllib.parse import urlencode
from urllib.request import urlopen


def stamp(path):
    return int(dt.datetime.fromisoformat(path.read_text().strip().replace("Z", "+00:00")).timestamp())


def main():
    directory = Path("evidence/logs")
    source = os.getenv("PROMETHEUS_URL", "http://127.0.0.1:19090")
    start = stamp(directory / "locust-start.txt") - 15
    end = stamp(directory / "k6-end.txt") + 15
    queries = {
        "accepted_rps": 'sum(rate(telemetry_http_requests_total{job="telemetry",route="ingest",code="Accepted"}[30s]))',
        "handler_p95_ms": '1000 * histogram_quantile(0.95,sum by(le)(rate(telemetry_http_duration_seconds_bucket{job="telemetry",route="ingest"}[30s])))',
        "anomalies_per_minute": 'sum(rate(telemetry_anomalies_total{job="telemetry"}[1m])) * 60',
        "desired_replicas": 'kube_horizontalpodautoscaler_status_desired_replicas{namespace="telemetry",horizontalpodautoscaler="telemetry"}',
        "available_replicas": 'kube_deployment_status_replicas_available{namespace="telemetry",deployment="telemetry"}',
        "alert_firing": 'max(ALERTS{alertname="TelemetryAnomalyBurst",alertstate="firing"}) or vector(0)',
        "pod_targets": 'up{job="telemetry"}',
    }
    series = {}
    for key, query in queries.items():
        args = urlencode({"query": query, "start": start, "end": end, "step": 5})
        with urlopen(f"{source}/api/v1/query_range?{args}", timeout=15) as result:
            series[key] = {"query": query, **json.load(result)}
    path = directory / "21-prometheus-range.json"
    path.write_text(json.dumps(series, indent=2) + "\n")
    print(f"{path}: {len(queries)} series, {start}–{end} UTC epoch, step=5s")


if __name__ == "__main__":
    main()
