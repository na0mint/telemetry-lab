import http from 'k6/http';
import { check } from 'k6';
import { Counter } from 'k6/metrics';

const rate = Number(__ENV.RATE || 1100);
const duration = __ENV.DURATION || '90s';
const url = __ENV.BASE_URL || 'http://127.0.0.1:18080';
const accepted = new Counter('accepted_events');

export const options = {
  discardResponseBodies: true,
  scenarios: {
    ingest: {
      executor: 'constant-arrival-rate', rate, timeUnit: '1s', duration,
      preAllocatedVUs: 250, maxVUs: 400,
    },
  },
  summaryTimeUnit: 'ms',
  summaryTrendStats: ['avg', 'med', 'p(95)', 'p(99)', 'max'],
  thresholds: {
    http_req_failed: ['rate<0.01'],
    http_req_duration: ['p(95)<50'],
    checks: ['rate>0.99'],
    dropped_iterations: ['count<10'],
  },
};

export default function () {
  const noise = (Math.random() + Math.random() + Math.random() - 1.5) * 32;
  const rps = 500 + noise + (Math.random() < 0.02 ? 120 : 0);
  const payload = JSON.stringify({ timestamp: new Date().toISOString(), cpu: 35, rps });
  const result = http.post(`${url}/metrics`, payload, {
    headers: { 'Content-Type': 'application/json', Host: 'telemetry.localhost' },
  });
  const ok = check(result, { 'HTTP 202': (response) => response.status === 202 });
  if (ok) accepted.add(1);
}
