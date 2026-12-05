#!/usr/bin/env bash
# Run the k6 read-path load test and print p50/p95/p99 http_req_duration.
# Usage: BASE=http://host:8080 [SHORT=1] scripts/loadtest/run.sh
set -euo pipefail
cd "$(dirname "$0")/../.."

BASE="${BASE:-http://160.25.5.64:8080}"
OUT="${OUT:-scripts/loadtest/summary.json}"
export BASE

command -v k6 >/dev/null || { echo "k6 not installed: https://grafana.com/docs/k6/latest/set-up/install-k6/" >&2; exit 1; }

k6 run --summary-export "$OUT" --summary-trend-stats "avg,min,med,max,p(50),p(95),p(99)" scripts/loadtest/k6.js

echo
echo "== http_req_duration (ms) from $OUT =="
if command -v jq >/dev/null; then
  jq -r '.metrics | to_entries[]
    | select(.key | startswith("http_req_duration"))
    | "\(.key)  p50=\(.value["p(50)"] // .value.med)  p95=\(.value["p(95)"])  p99=\(.value["p(99)"])"' "$OUT"
else
  echo "(install jq for the p50/p95/p99 table; raw summary at $OUT)"
fi
