"""Capture browser evidence for the recorded lab run (requires Playwright)."""
import argparse
import html
import os
from pathlib import Path
import urllib.parse

from playwright.sync_api import sync_playwright

LOGS = Path("evidence/logs")
OUT = Path("evidence/screens")
GRAFANA = os.getenv("GRAFANA_URL", "http://127.0.0.1:13000")
PROM = os.getenv("PROMETHEUS_URL", "http://127.0.0.1:19090")
ALERT = os.getenv("ALERTMANAGER_URL", "http://127.0.0.1:19093")
CHROME = os.getenv("CHROME_EXECUTABLE") or None


def transcript(page, stem, command, source, selector=lambda lines: lines):
    lines = selector((LOGS / source).read_text().splitlines())
    data = "\n".join(lines)
    page.set_content("""<!doctype html><meta charset="utf-8"><style>
    *{box-sizing:border-box} body{margin:0;background:#0e2029;color:#eff8f8}
    header{padding:18px 24px;color:#7ce6cc;background:#173540;font:600 19px ui-monospace,Menlo,monospace}
    pre{padding:18px 24px 24px;margin:0;font:17px/1.53 ui-monospace,Menlo,monospace;white-space:pre-wrap;overflow-wrap:anywhere}
    code{color:#7ce6cc}
    </style>""" + f"<header>Kind · telemetry-lab &nbsp; / &nbsp; {html.escape(source)}</header>"
        + f"<pre><code>$ {html.escape(command)}</code>\n\n{html.escape(data)}</pre>")
    page.locator("body").screenshot(path=OUT / (stem + ".png"))


def dashboards(page, after, before, suffix=""):
    params = urllib.parse.urlencode({"orgId": 1, "from": after, "to": before, "timezone": "utc"})
    for stem, uid in [
        ("06-grafana-traffic", "telemetry-traffic"),
        ("07-grafana-anomalies", "telemetry-anomalies"),
        ("08-grafana-scaling", "telemetry-scaling"),
    ]:
        page.goto(f"{GRAFANA}/d/{uid}/lab?{params}&kiosk", wait_until="domcontentloaded")
        page.locator("canvas").first.wait_for(timeout=20000)
        page.wait_for_timeout(1200)
        page.screenshot(path=OUT / f"{stem}{suffix}.png")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("mode", choices=["terminal", "dashboards", "alert", "targets"])
    parser.add_argument("--from", dest="after", default="now-10m")
    parser.add_argument("--to", dest="before", default="now")
    parser.add_argument("--suffix", default="")
    args = parser.parse_args()
    OUT.mkdir(parents=True, exist_ok=True)
    with sync_playwright() as pw:
        browser = pw.chromium.launch(executable_path=CHROME)
        if args.mode == "terminal":
            page = browser.new_page(viewport={"width": 1240, "height": 900}, device_scale_factor=1.5)
            transcript(page, "01-kind", "kind create cluster --name telemetry-lab --config deploy/kind.yaml",
                       "01-kind.log", lambda x: x[:13])
            transcript(page, "02-image", "docker image inspect telemetry-lab:1.0.0 && kind load docker-image …",
                       "02-image.log", lambda x: x[-7:])
            transcript(page, "03-kubernetes", "kubectl get pods,svc,ingress,hpa · Helm releases",
                       "13-stack.log")
            transcript(page, "04-go-stats", "go test -count=1 -race -v ./...", "06-go-tests.log")
            transcript(page, "05-http-redis", "./load/smoke.sh · redis-cli CONFIG GET", "14-api-redis.log",
                       lambda x: x[-20:])
            transcript(page, "11-locust-500", "locust --headless -u 50 -r 100 --run-time 5m5s",
                       "11-locust-500.log", lambda x: x[-17:])
            transcript(page, "12-k6-1100", "k6 run --summary-export … load/stream.js",
                       "17-k6-1100.log", lambda x: [s for s in x if any(z in s for z in ("accepted_events", "HTTP 202", "http_req_duration", "http_req_failed", "http_reqs", "iterations", "dropped", "running (1m30"))][-13:])
            transcript(page, "13-pprof", "go tool pprof -top -nodecount=12 cpu.prof", "16-pprof.log",
                       lambda x: x[:23])
            transcript(page, "14-cache", "k6 run load/cache.js · Prometheus query_range summary",
                       "20-cache-summary.log")
        elif args.mode == "dashboards":
            page = browser.new_page(viewport={"width": 1560, "height": 910}, device_scale_factor=1.25)
            dashboards(page, args.after, args.before, args.suffix)
        elif args.mode == "alert":
            page = browser.new_page(viewport={"width": 1420, "height": 550}, device_scale_factor=1.25)
            page.goto(ALERT + "/#/alerts", wait_until="domcontentloaded")
            page.get_by_text("TelemetryAnomalyBurst", exact=False).first.wait_for(timeout=20000)
            page.screenshot(path=OUT / ("09-alertmanager" + args.suffix + ".png"))
        else:
            page = browser.new_page(viewport={"width": 1450, "height": 650}, device_scale_factor=1.25)
            page.goto(PROM + "/targets?search=telemetry&health=up", wait_until="domcontentloaded")
            page.get_by_text("telemetry", exact=False).first.wait_for(timeout=20000)
            page.screenshot(path=OUT / ("10-prometheus" + args.suffix + ".png"))
        browser.close()


if __name__ == "__main__":
    main()
