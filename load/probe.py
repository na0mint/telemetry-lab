"""Record one independent HTTP availability sample per second."""
import argparse
from datetime import datetime, timezone
import os
import time
from urllib.error import URLError
from urllib.request import Request, urlopen


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--seconds", type=int, default=90)
    args = parser.parse_args()
    base = os.getenv("BASE_URL", "http://127.0.0.1:18080")
    request = Request(f"{base}/analyze", headers={"Host": "telemetry.localhost"})
    start = time.monotonic()
    successes = 0
    print("utc,status,elapsed_ms", flush=True)
    for index in range(args.seconds):
        time.sleep(max(0, start + index - time.monotonic()))
        began = time.monotonic()
        utc = datetime.now(timezone.utc).isoformat(timespec="milliseconds")
        try:
            with urlopen(request, timeout=0.9) as response:
                response.read()
                status = response.status
        except (URLError, TimeoutError, OSError) as exc:
            status = getattr(exc, "code", "timeout-or-connection-error")
        successes += status == 200
        print(f"{utc},{status},{(time.monotonic()-began)*1000:.3f}", flush=True)
    print(f"# HTTP 200: {successes}/{args.seconds}", flush=True)


if __name__ == "__main__":
    main()
