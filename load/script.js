// Load test: 100 virtual users for 30 s. Each iteration registers a user, logs in,
// creates 10 short links and follows each one.
//
//   k6 run load/script.js
//
// Prints RPS, p50/p95/p99 latency, error rate and a Grafana link for the test window.

import http from 'k6/http';
import { check } from 'k6';

const BASE_URL = __ENV.BASE_URL || 'http://localhost:8080';
const GRAFANA_URL = __ENV.GRAFANA_URL || 'http://localhost:3000';
const LINKS_PER_USER = 10;
const JSON_HEADERS = { 'Content-Type': 'application/json' };

export const options = {
  vus: 100,
  duration: '30s',
  summaryTrendStats: ['med', 'p(95)', 'p(99)'],
  thresholds: {
    http_req_failed: ['rate<0.01'],
  },
};

export default function () {
  const credentials = JSON.stringify({
    email: `load-${__VU}-${__ITER}-${Date.now()}@example.com`,
    password: 'password123',
  });

  const register = http.post(`${BASE_URL}/api/v1/auth/register`, credentials, { headers: JSON_HEADERS });
  if (!check(register, { 'register: 201': (r) => r.status === 201 })) return;

  const login = http.post(`${BASE_URL}/api/v1/auth/login`, credentials, { headers: JSON_HEADERS });
  if (!check(login, { 'login: 200': (r) => r.status === 200 })) return;
  const auth = { ...JSON_HEADERS, Authorization: `Bearer ${login.json('access_token')}` };

  const codes = [];
  for (let i = 0; i < LINKS_PER_USER; i++) {
    const body = JSON.stringify({ original_url: `https://example.com/${__VU}/${__ITER}/${i}` });
    const create = http.post(`${BASE_URL}/api/v1/urls`, body, { headers: auth });
    if (check(create, { 'create: 201': (r) => r.status === 201 })) {
      codes.push(create.json('short_code'));
    }
  }

  for (const code of codes) {
    // redirects: 0: check the 302 itself instead of following it to example.com.
    const redirect = http.get(`${BASE_URL}/${code}`, { redirects: 0, tags: { name: 'redirect' } });
    check(redirect, { 'redirect: 302': (r) => r.status === 302 });
  }
}

export function handleSummary(data) {
  const m = data.metrics;
  const ms = (v) => `${v.toFixed(1)} ms`;
  const end = Date.now();
  const start = Math.round(end - data.state.testRunDurationMs);
  const passed = m.http_req_failed.thresholds['rate<0.01'].ok ? 'passed' : 'FAILED';
  // Pad the Grafana range so the whole run is visible.
  const grafana = `${GRAFANA_URL}/d/url-shortener-observability?from=${start - 60000}&to=${end + 60000}`;

  const report = `
Load test results
  Window       ${new Date(start).toISOString()} - ${new Date(end).toISOString()}
  Requests     ${m.http_reqs.values.count}
  RPS          ${m.http_reqs.values.rate.toFixed(1)}
  Latency p50  ${ms(m.http_req_duration.values.med)}
  Latency p95  ${ms(m.http_req_duration.values['p(95)'])}
  Latency p99  ${ms(m.http_req_duration.values['p(99)'])}
  Error rate   ${(m.http_req_failed.values.rate * 100).toFixed(2)}% (threshold < 1%: ${passed})

Grafana (same window): ${grafana}
`;
  return { stdout: report };
}
