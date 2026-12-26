import os
import random
from datetime import datetime, timezone

from locust import FastHttpUser, constant_throughput, task


class Stream(FastHttpUser):
    wait_time = constant_throughput(float(os.getenv("PER_USER_RPS", "10")))

    @task
    def push_metric(self):
        rps = 500 + random.gauss(0, 10)
        if random.random() < 0.02:
            rps += 120
        self.client.post(
            "/metrics", name="POST /metrics",
            headers={"Host": "telemetry.localhost"},
            json={"timestamp": datetime.now(timezone.utc).isoformat(), "cpu": 35, "rps": rps},
        )
