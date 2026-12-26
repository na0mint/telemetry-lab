import http from 'k6/http';
import { check } from 'k6';
import { Trend } from 'k6/metrics';

const url = __ENV.BASE_URL || 'http://127.0.0.1:18080';
const headers = { Host: 'telemetry.localhost' };
const cached = new Trend('cached_ms', true);
const raw = new Trend('raw_ms', true);

export const options = {
  scenarios: {
    compare: {
      executor: 'constant-arrival-rate', rate: 100, timeUnit: '1s',
      duration: '30s', preAllocatedVUs: 12, maxVUs: 40,
    },
  },
  summaryTimeUnit: 'ms',
  summaryTrendStats: ['avg', 'med', 'p(95)', 'p(99)', 'max'],
  thresholds: { checks: ['rate==1'], dropped_iterations: ['count==0'] },
};

export function setup() {
  const a = http.get(`${url}/analyze?mode=cached`, { headers });
  const b = http.get(`${url}/analyze?mode=raw`, { headers });
  if (a.status !== 200 || b.status !== 200 || a.body !== b.body) {
    throw new Error('need one published snapshot and identical response bodies');
  }
  if (!a.json('baseline_ready')) throw new Error('need a fully warmed snapshot');
}

export default function () {
  const modes = __ITER % 2 ? ['cached', 'raw'] : ['raw', 'cached'];
  for (const mode of modes) {
    const response = http.get(`${url}/analyze?mode=${mode}`, { headers, responseType: 'none' });
    check(response, { 'HTTP 200': (r) => r.status === 200 });
    (mode === 'cached' ? cached : raw).add(response.timings.duration);
  }
}
