# Alert fire / clear log

Platform self-telemetry alerts (Prometheus rules in `infra/observability/alerts.yml`),
demonstrated firing AND clearing against the live VPS (`160.25.5.64`). Timestamps are UTC.

| Alert | Trigger | Fired | Cleared | Notes |
|---|---|---|---|---|
| PageBurnRate | scenario A burn 142x > 14.4x threshold | 2026-12-04T17:07:49Z | 2026-12-04T17:22:59Z | cleared when the incident reached RESOLVED (burn gauge reset) |
| CollectorDown | OTel Collector scaled to 0 (`up{job="otel-collector"}==0` for 1m) | 2026-12-05T01:36:49Z | 2026-12-05T01:38:30Z | R7/R13 labelled degraded mode: `/health` reported `collector: down` and overall `degraded` during the ~2min outage; the platform kept serving (telemetry is off the request path); cleared when the collector rolled back and `up` returned to 1 |

## Alerts verified by design (not driven in this run)

- **ActionQueueStalled** (`cha_outbox_oldest_age_seconds > 120`, for 1m): fires when the worker is
  down and approved work ages in the outbox; clears when the worker drains the queue. Covered by the
  outbox + worker path; see `scripts/alerts-demo.sh` step 2.
- **ControllerReverted** (`increase(cha_controller_reverts_total[5m]) > 0`): cannot be driven via a
  scenario G execute, because the `self_heal_ownership` guard **refuses to act** on a GitOps-owned
  object (the platform escalates instead of fighting the controller). The refusal is the correct,
  demonstrated behaviour; the counter only moves if a revert is forced out of band.
- **TelemetryDegraded / CollectorDown / PlatformApiDown / PipelineStalled / LLMDegraded /
  PlatformSLOLatency**: defined in `alerts.yml`; LLMDegraded was observed firing live when Gemini
  returned 503 under a burst and the breaker opened (fallback to replay/rules worked).

## Reproduce

`BASE=http://160.25.5.64:8080 PROM=http://160.25.5.64:9090 scripts/alerts-demo.sh`
