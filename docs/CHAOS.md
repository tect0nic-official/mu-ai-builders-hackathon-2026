# Chaos test (Statement section 19, issue #61)

Claim: killing the worker, the Collector and the LLM mid-incident loses no action and duplicates none.

## 1. In-process Go test (CI-safe, throwaway Postgres)

`services/core/internal/chaos/chaos_test.go` starts 2 API instances and 1 worker in-process against Postgres,
a fake OTLP collector and a fake LLM (hangs, then 500s). It first runs scenario A with no chaos (baseline), then again with:

1. worker dead and Collector down before attribution (readyz must go `degraded`, outbox stays undelivered),
2. worker restarted while the LLM hangs (reasoning falls back replay/rules),
3. after approval: worker killed, LLM flips to 500, Collector returns, readyz must recover, worker restarts,
4. 20 parallel `POST /actions` with one Idempotency-Key spread over both APIs (must be 1 execution + 19 replays),
5. worker killed again right after the action, then verify + close.

Asserts: one `action_executions` row, one `action_executed` and one `approval_granted` history event, no duplicate event ids,
all outbox rows delivered, attribution and final state equal to the baseline, `reasoning_fallback` recorded.

```
docker run -d --rm --name mu-chaos-pg -e POSTGRES_PASSWORD=t -p 55433:5432 postgres:18
cd services/core && DATABASE_MIGRATE_URL='postgres://postgres:t@localhost:55433/postgres?sslmode=disable' \
  MIGRATIONS_DIR=../../db/postgres/migrations go run ./cmd/migrate
TEST_DATABASE_URL='postgres://postgres:t@localhost:55433/postgres?sslmode=disable' make -C ../.. chaos
docker stop mu-chaos-pg
```

Without `TEST_DATABASE_URL` the test skips.

## 2. Prod / k3s script

`scripts/chaos-k8s.sh` (`make chaos-k8s`) drives the public API (`BASE`, default `http://160.25.5.64:8080`) and uses
`ssh mu-vps kubectl -n mu` only to **delete pods** (worker, otel-collector, one api); no config is changed.
It checks: attribution survives a worker kill, exactly one `action_executed`, one approval, no duplicate history ids,
incident state `VERIFYING`, readyz `ready` within 120 s, all pods Running, then closes the incident. Prints PASS/FAIL, exit 1 on failure.
Run it manually; it creates one real incident on the target.

## Latest results

- Go chaos test (Postgres 18, 2026-12-04): PASS (about 17 s). 1 execution, 19 replays, outbox fully delivered, fallback recorded, final state RESOLVED equal to baseline.
- `chaos-k8s.sh`: not yet run against prod.
