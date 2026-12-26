"""Summarize interleaved cache measurements from k6 and Prometheus."""
import argparse
import json
import os
from pathlib import Path
from urllib.parse import urlencode
from urllib.request import urlopen


def query(expression):
    url = os.getenv("PROMETHEUS_URL", "http://127.0.0.1:19090")
    with urlopen(f"{url}/api/v1/query?" + urlencode({"query": expression}), timeout=5) as response:
        return json.load(response)["data"]["result"]


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("summary", nargs="?", type=Path, default=Path("evidence/logs/cache-k6.json"))
    args = parser.parse_args()
    report = json.loads(args.summary.read_text())["metrics"]
    selector = '{job="telemetry",route="analyze",mode=~"cached|raw"}'
    expr = (
        f"1000 * sum by (mode)(increase(telemetry_http_duration_seconds_sum{selector}[45s]))"
        f" / sum by (mode)(increase(telemetry_http_duration_seconds_count{selector}[45s]))"
    )
    handler = {item["metric"]["mode"]: float(item["value"][1]) for item in query(expr)}
    cached = report["cached_ms"]
    raw = report["raw_ms"]
    print("Paired read test: 100 pairs/s for 30 s; alternate order; identical snapshot")
    print("Both modes use Redis. Cached returns report bytes; raw decodes and recomputes.")
    print("Scope                  cached (ms)   raw (ms)   change vs. raw")
    for label, a, b in [
        ("Ingress client mean", cached["avg"], raw["avg"]),
        ("Ingress client p50", cached["med"], raw["med"]),
        ("Ingress client p95", cached["p(95)"], raw["p(95)"]),
        ("Go handler mean", handler["cached"], handler["raw"]),
    ]:
        print(f"{label:<24}{a:>8.3f}{b:>12.3f}{(a / b - 1) * 100:>12.1f}%")
    print(f"HTTP checks passed: {report['checks']['passes']:.0f}")
    print("Prometheus: increase(sum)/increase(count), grouped by mode, 45-second window.")


if __name__ == "__main__":
    main()
