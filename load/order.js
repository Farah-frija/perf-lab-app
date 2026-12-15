// k6 load test: POST /order on order-api at a fixed arrival rate (open model).
//
// Usage (from the repo root, so the summary lands in report/):
//   k6 run load/order.js                                   # 50 req/s, 3 min, "baseline"
//   SCENARIO=errors10 k6 run load/order.js                 # same load, other name
//   RATE=100 DURATION=5m SCENARIO=cpu100m k6 run load/order.js
//
// Env vars:
//   RATE      requests per second              (default 50)
//   DURATION  test length                      (default 3m)
//   SCENARIO  name of the run, used in tags and report/<SCENARIO>.json (default baseline)
//   TARGET    base URL of order-api            (default http://localhost:30080, the kind NodePort)

import http from 'k6/http';
import { check } from 'k6';

const RATE = Number(__ENV.RATE || 50);
const DURATION = __ENV.DURATION || '3m';
const SCENARIO = __ENV.SCENARIO || 'baseline';
const TARGET = __ENV.TARGET || 'http://localhost:30080';

const ITEMS = ['keyboard', 'mouse', 'screen', 'laptop', 'cable'];

export const options = {
  scenarios: {
    orders: {
      // Open model: k6 starts RATE requests per second however slow the server is,
      // so a slow server can't hide its slowness by receiving less traffic.
      executor: 'constant-arrival-rate',
      rate: RATE,
      timeUnit: '1s',
      duration: DURATION,
      // VUs busy at once = rate x answer time (Little's law).
      // 50/s x 0.03 s = 1.5 normally; 50/s x 0.6 s = 30 if the server slows down.
      // All VUs are created before the test (init phase), none during it:
      // creating a VU mid-test takes time, and requests due meanwhile are
      // dropped. The baseline had 29 drops that way (peak 48 VUs in use).
      // With pre = max, a drop now means all 100 were busy: the server is too slow.
      preAllocatedVUs: 100,
      maxVUs: 100,
    },
  },
  // Every k6 metric is tagged with the run name, to tell runs apart afterwards.
  tags: { testid: SCENARIO },
  summaryTrendStats: ['avg', 'min', 'med', 'p(90)', 'p(95)', 'p(99)', 'max'],
  // No thresholds on purpose: the error scenario expects failures,
  // and a threshold would mark that expected result as a failed run.
};

export default function () {
  const body = JSON.stringify({
    item: ITEMS[Math.floor(Math.random() * ITEMS.length)],
    qty: 1 + Math.floor(Math.random() * 10),
  });
  const res = http.post(`${TARGET}/order`, body, {
    headers: { 'Content-Type': 'application/json' },
  });
  check(res, { 'status is 200': (r) => r.status === 200 });
}

// Writes the full results to report/<SCENARIO>.json and prints a short summary.
export function handleSummary(data) {
  const m = data.metrics;
  const d = m.http_req_duration ? m.http_req_duration.values : {};
  const ms = (v) => (v === undefined ? 'n/a' : `${v.toFixed(1)} ms`);
  const dropped = m.dropped_iterations ? m.dropped_iterations.values.count : 0;
  const failed = m.http_req_failed ? m.http_req_failed.values.rate * 100 : 0;
  const rate = m.http_reqs ? m.http_reqs.values.rate : 0;

  const lines = [
    '',
    `scenario            ${SCENARIO}  (target ${RATE} req/s for ${DURATION})`,
    `achieved rate       ${rate.toFixed(1)} req/s`,
    `dropped_iterations  ${dropped}${dropped > 0 ? '  <-- all VUs busy (server too slow): real load was lower than the target' : ''}`,
    `failed requests     ${failed.toFixed(2)} %`,
    `duration avg        ${ms(d.avg)}`,
    `duration p50        ${ms(d.med)}`,
    `duration p95        ${ms(d['p(95)'])}`,
    `duration p99        ${ms(d['p(99)'])}`,
    `duration max        ${ms(d.max)}`,
    `full results        report/${SCENARIO}.json`,
    '',
  ];

  return {
    [`report/${SCENARIO}.json`]: JSON.stringify(data, null, 2),
    stdout: lines.join('\n'),
  };
}
