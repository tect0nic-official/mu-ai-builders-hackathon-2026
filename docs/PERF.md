# Performance: read-path load test

Load test for the read path of CHA-BAGAN OPS AI using [k6](https://k6.io).
Read-only: it never calls `POST /scenarios` (expensive and rate-limited) or any other mutating endpoint.

## How to run

```bash
# install k6: https://grafana.com/docs/k6/latest/set-up/install-k6/
BASE=http://160.25.5.64:8080 scripts/loadtest/run.sh            # full profile
SHORT=1 BASE=http://160.25.5.64:8080 scripts/loadtest/run.sh    # gentle: 20s, max 10 VUs
```

`run.sh` runs `k6 run` with `--summary-export scripts/loadtest/summary.json` (git-ignored; override with `OUT=`) and prints p50/p95/p99 `http_req_duration` overall and per endpoint (needs `jq`).
`BASE` defaults to `http://160.25.5.64:8080`.

## What it measures

RED metrics on the read path, through the nginx load balancer fronting 2 platform instances:

- **Rate**: `http_reqs` throughput.
- **Errors**: `http_req_failed` and the per-endpoint 200 checks.
- **Duration**: `http_req_duration` p50/p95/p99, overall and tagged per endpoint (`endpoint:readyz|health|slo|services|incidents`).

Each iteration GETs `/readyz`, `/health`, `/slo`, `/services`, `/incidents` with `X-Role: operator`, each in its own k6 `group`, then sleeps 0.5s. Because requests go through the LB, results aggregate across both pods; per-pod breakdown is not visible from the client.

## Scenario

`ramping-vus`, full profile: 1 to 20 VUs over 30s, hold 20 VUs for 60s, ramp down over 15s.
`SHORT=1` profile: 5s up to 10 VUs, hold 10s, 5s down. The target VPS is 1 vCPU / 2 GB, so keep VUs low.

## Thresholds and rationale

| Threshold | Why |
|---|---|
| `http_req_failed < 1%` | Reads are cheap and non-mutating; more than 1% failures signals saturation or a bad pod behind the LB. |
| `http_req_duration p(95) < 800ms` | Example SLO for an operator dashboard read; generous for a small VPS and WAN round trip. Tune to the real SLO. |
| `http_req_duration{endpoint:*} p(95) < 800ms` | Same bound per endpoint; also makes k6 print a latency line per endpoint in the summary. |

## Results

Not yet populated: k6 was not installed on the authoring machine, so no numbers were recorded (none are fabricated).
Run `SHORT=1 scripts/loadtest/run.sh` and paste the output here:

| Endpoint | p50 (ms) | p95 (ms) | p99 (ms) |
|---|---|---|---|
| all | _TBD_ | _TBD_ | _TBD_ |
| readyz | _TBD_ | _TBD_ | _TBD_ |
| health | _TBD_ | _TBD_ | _TBD_ |
| slo | _TBD_ | _TBD_ | _TBD_ |
| services | _TBD_ | _TBD_ | _TBD_ |
| incidents | _TBD_ | _TBD_ | _TBD_ |

Record date, git SHA, profile (full/short) and any threshold failures alongside the table.
