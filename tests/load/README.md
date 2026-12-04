# Load tests

| Script | What | Run |
|---|---|---|
| `load10k.js` | k6, 8 VUs, 10,000 iterations: run A-Q 30%, replay 10%, incident GET 25%, SLO 13%, observations 12%, readyz 9%, list 1%. Thresholds: failed < 1%, p99 < 1 s | `docker run --rm -i -e B=http://160.25.5.64:8080 grafana/k6 run - < tests/load/load10k.js` |
| `run1000.sh` | 1,000 scenario runs (A-H), 4 in parallel; prints status codes and p50/p95/p99 | `B=http://160.25.5.64:8080 tests/load/run1000.sh` |

Results (2026-12-04, prod VPS 1 vCPU / 2 GB) are in `docs/RULES-OF-EVIDENCE.md`.
