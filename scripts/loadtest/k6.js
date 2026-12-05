// k6 read-path load test for CHA-BAGAN OPS AI (non-mutating GETs only).
// Usage: BASE=http://host:8080 k6 run scripts/loadtest/k6.js
// Short profile: SHORT=1 (20s, max 10 VUs).
import http from "k6/http";
import { check, group, sleep } from "k6";

const BASE = __ENV.BASE || "http://160.25.5.64:8080";
const SHORT = __ENV.SHORT === "1";

const ENDPOINTS = [
  { name: "readyz", path: "/readyz" },
  { name: "health", path: "/health" },
  { name: "slo", path: "/slo" },
  { name: "services", path: "/services" },
  { name: "incidents", path: "/incidents" },
];

const stages = SHORT
  ? [
      { duration: "5s", target: 10 },
      { duration: "10s", target: 10 },
      { duration: "5s", target: 0 },
    ]
  : [
      { duration: "30s", target: 20 }, // ramp 1 -> 20
      { duration: "60s", target: 20 }, // hold
      { duration: "15s", target: 0 }, // ramp down
    ];

const thresholds = {
  http_req_failed: ["rate<0.01"],
  http_req_duration: ["p(95)<800"],
};
// Per-endpoint sub-metrics so the summary lists latency for each endpoint.
for (const e of ENDPOINTS) {
  thresholds[`http_req_duration{endpoint:${e.name}}`] = ["p(95)<800"];
}

export const options = {
  scenarios: {
    read_path: {
      executor: "ramping-vus",
      startVUs: 1,
      stages,
      gracefulRampDown: "5s",
    },
  },
  thresholds,
  summaryTrendStats: ["avg", "min", "med", "max", "p(50)", "p(95)", "p(99)"],
};

const params = (name) => ({
  headers: { "X-Role": "operator" },
  tags: { endpoint: name },
});

export default function () {
  for (const e of ENDPOINTS) {
    group(e.name, () => {
      const res = http.get(`${BASE}${e.path}`, params(e.name));
      check(res, { [`${e.name} status 200`]: (r) => r.status === 200 });
    });
  }
  sleep(0.5);
}
