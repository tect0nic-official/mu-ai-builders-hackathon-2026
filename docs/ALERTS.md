# Alerts, collector path and platform SLO (R7, R13, 14B)

Rules live in `infra/observability/alerts.yml` (loaded via the `prom-conf` ConfigMap in the obs overlay).

| Alert | Expr | Fires | Clears |
|---|---|---|---|
| PageBurnRate | `max(cha_burn_rate) > 14.4` for 2m | scenario A | incident closed (gauge reset 0) |
| ActionQueueStalled | `max(cha_outbox_oldest_age_seconds) > 120` for 1m | worker scaled to 0 | queue drains |
| ControllerReverted | `increase(cha_controller_reverts_total[5m]) > 0` | scenario G execute | 5m after last revert |

Grafana: "Alert state history" state-timeline panel shows fire and clear.
Run `scripts/alerts-demo.sh` (supports `--dry-run`) to append real timestamps to the table below.

## R7: metrics through the Collector, no double count
The Collector has a `prometheus` receiver scraping `api:8080` and `worker:8003`. Prometheus scrapes platform pods
directly (job `platform-api`, needed for `up{}`/per-pod alerts) and **drops** `cha_*`, `http_server_*`, `go_*`,
`process_*` from the `otel-collector` job via `metric_relabel_configs`. Rule: one source per series.

Telemetry fault detection: `telemetry.DiagnoseFaults` / `FaultCheckHandler` flag `missing_traceparent`,
`sampler_drop` (exported/started below ratio) and `exemplar_missing` (handler not yet mounted on a route).

## R13: LLM spans and platform SLO
Span `llm.call` carries `llm.provider`, `llm.model`, `llm.key_index` (key slot), `llm.latency_ms`,
`llm.tokens_est` (response chars/4; provider usage not parsed) and `llm.fallback` (not first attempt).
Recording rules `cha:api_availability:ratio_1h`, `cha:api_request_duration_seconds:p99_5m` feed a Grafana panel;
`PlatformSLOLatency` alerts at p99 > 1s.

## Recorded runs
| Alert | Trigger | Fired (UTC) | Cleared (UTC) |
|---|---|---|---|
