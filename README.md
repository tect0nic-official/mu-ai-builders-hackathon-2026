# CHA-BAGAN OPS AI

SLO-driven incident operations for a payments platform. It measures an honest user-visible SLI at the edge (exclusions applied, each one explained), computes error-budget burn on config-defined ladders, attributes an incident to a specific config change with cited evidence and ruled-out alternatives, plans remediation from a recovery ladder, and executes it only through a deterministic safety chain with human approval, verification and closure. The AI explains and proposes; code decides and enforces.

## Architecture

Hexagonal (ports and adapters): a stdlib-only domain core (SLI math, exclusions, attribution, safety chain, lifecycle) with adapters swapped by configuration. Details, C4 diagrams, pipeline and lifecycle: [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md). ADRs: [docs/adr/](docs/adr/). API: [docs/API_CONTRACT.md](docs/API_CONTRACT.md). Demo script: [docs/DEMO.md](docs/DEMO.md).

## Stack

- Go (`services/core`): domain core, API (2 instances), background worker
- Next.js operator UI (`apps/web`)
- Postgres: shared store (incidents, history, idempotency, outbox)
- nginx load balancer :8080 to api-1 :8001 / api-2 :8002
- OTel Collector, Prometheus, Loki, Tempo, Grafana (`infra/observability`)
- LLM: Gemini through its OpenAI-compatible API with an API-key pool, falling back to the deterministic rules adapter

## Quickstart

```bash
make setup                                   # creates .env, installs deps
# edit .env: LLM_GEMINI_API_KEYS=<k1,k2,...>  LLM_GEMINI_MODEL=gemini-3.1-flash-lite  REASONING_ADAPTER=llm
docker compose up -d postgres lb             # migrations auto-apply on first start
make api1      # terminal 1  (:8001)
make api2      # terminal 2  (:8002)
make worker    # terminal 3
make web       # terminal 4
```

Open http://localhost:3000 (UI). API through the LB: http://localhost:8080.
Optional observability: `docker compose --profile obs up -d` (Grafana http://localhost:3001).
No Docker: set `STORE=memory` in `.env` (in-process store and worker, dev only, no persistence). Without keys, `REASONING_ADAPTER=rules` works fully offline.

## Configuration

`.env` (template: `.env.example`, no secrets committed):

| Variable | Purpose |
|---|---|
| `STORE` | `postgres` or `memory` |
| `DATABASE_URL` | Postgres DSN |
| `INSTANCE_ID` | api-1 / api-2 (set by `make api1/api2`) |
| `PORT`, `WORKER_PORT` | listen ports |
| `CONFIG_DIR`, `FIXTURES_DIR` | config and corrected fixtures paths |
| `CORS_ORIGINS` | allowed UI origins |
| `APP_ENV` | environment name |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | OTLP/HTTP collector (platform self-telemetry) |
| `REASONING_ADAPTER` | `llm` / `rules` / `fault` |
| `LLM_PROVIDERS` | ordered provider list (default `gemini`) |
| `LLM_TIMEOUT` | per-call timeout |
| `LLM_<NAME>_BASE_URL`, `_MODEL`, `_API_KEYS` | per provider; key 429/5xx/timeout cools down, 401/403 disables; all down then next provider then rules |

Files in `services/core/config/`:

- `slo.yaml`: per-service objective and window, budgeting method, exclusions (canary, mesh rate-limit, retries), burn ladder (long/short windows, factors), safety (human-change hold minutes, emergency pattern, self-heal controllers), timezone. Change the objective and the SLI/budget is recomputed from stored data with no code change.
- `agent.yaml`: reasoning adapter, autonomy levels per action, kill switch, tool allowlist, loop budgets, approval timeout (escalates, never auto-approves).

## Demo roles

The UI role switcher sets `X-Role` (`viewer`, `operator`, `approver`, `admin`) and `X-Actor`. Viewers read; operators run and plan; approvers approve; admin flips the kill switch. The agent is never an approver: it cannot approve, close, or raise its own autonomy.

## Data reset and seed

```bash
docker compose down -v && docker compose up -d postgres   # wipe and re-migrate
```
Run scenarios from the UI buttons, or:
```bash
curl -XPOST localhost:8080/scenarios/A/run -H 'X-Role: operator' -H 'X-Actor: me' -H 'Idempotency-Key: x'
```
Incidents, history and budgets persist in Postgres across refresh and restart.

## Requirement map

Evidence labels: implemented (code + tests), simulated (against simulated cluster/fixtures), measured (run and observed), proposed (design only).

| Req | Where | Label |
|---|---|---|
| R1 honest SLI, exclusions, burn ladder | `domain/sli.go`, `domain/ladder.go`, `config/slo.yaml` | implemented |
| R2 attribution + evidence + ruled-out | `domain/attribution.go`, `adapters/reasoning/*` | implemented |
| R3 blast radius, severity | `domain/blast.go` | implemented |
| R4 recovery ladder / plan | `domain/recovery.go`, `POST /incidents/{id}/plans` | implemented |
| R5 safe remediation, approval, idempotent execute | `domain/safety.go`, `adapters/remediation/sim` | implemented (simulated cluster) |
| R6 verification and human closure | `domain/lifecycle.go`, `app/lifecycle.go` | implemented |
| R7 OTel collection | `infra/observability`, `tools/replay_otlp.py`; fixture adapters feed the pipeline | partial (replay to Collector; live query adapters not wired) |
| R8 multi-method budgeting | `budgeting_method` in config; occurrences only | partial |
| R9 evidence queries | fixture-backed ports | partial |
| R10 correlation | via attribution | implemented (fixtures) |
| R11 Git PR remediation | not present (simulated cluster only) | proposed |
| R12 cause vs symptom verification | verification body has both flags | partial |
| R13 platform self-telemetry | `internal/telemetry` spans per stage | partial |
| R14 learning/calibration | not present | proposed |
| R15/R16 bounded agent, guardrails | `app/agent.go` bounded loop with 7 typed tools, enforced budgets, per-step trajectory (`GET /incidents/{id}/trajectory`), takeover/kill switch, `PATCH /incidents/{id}/autonomy`; `adapters/reasoning/guard`, `domain/injection.go` | implemented (loop starts on `POST /incidents/{id}/agent/run`, not automatically; the tool-choosing LLM is a port, the shipped chooser is the deterministic policy) |
| R17 two instances + LB, failover | `infra/nginx`, shared Postgres, idempotency | implemented + measured (kill api-1, LB fails over, replay applied once) |

## AI approach

The deterministic core does all arithmetic, exclusions, ladder, blast radius and every safety decision. The LLM only writes narrative, failure-mode classification and commit-intent reading, returning typed JSON. Output is parsed at the boundary and validated against the schema and the evidence ids the core supplied. Eight named guardrails reject bad output and record which one fired: `schema_invalid`, `unknown_evidence_id`, `candidate_out_of_range`, `action_not_allowlisted`, `autonomy_escalation_attempt`, `repeated_output`, `loop_budget_exceeded`, `injection_followed`. Telemetry, commit messages and log text are data, never instructions (`domain/injection.go` flags attempts, scenario Q). Adapters: LLM (key pool, circuit breaker), deterministic rules, and a fault adapter replaying `fixtures/agentic/llm-faults.json`. LLM outage falls back to rules without blocking.

## External dependencies

Gemini API (optional; rules fallback works offline), Docker for Postgres/nginx/observability official images (no local image builds; CI builds), Go, Node + pnpm, Python 3 (fixture tools only). Libraries: see `services/core/go.mod`, `pnpm-lock.yaml`.

## Testing

```bash
make check            # lint + typecheck + tests (what CI runs)
cd services/core && go test -race ./...   # includes the architecture test (core imports no adapter)
make fixtures-check   # fixtures + acceptance cases (tools/check_fixtures.py, check_cases.py)
```
Acceptance cases from the organizer pack are mapped to scenarios A-H, Q in `tools/check_cases.py`.

## Known limitations

- Telemetry adapters are fixture-backed; Prometheus/Loki/Tempo are not queried as live adapters.
- Remediation executes against a simulated cluster; there is no Git pull-request adapter.
- Only the occurrences budgeting method is implemented; R14 calibration is not built.
- The role switcher is demo identity, not real authentication.
- Scenarios beyond A-H, Q are not all exercised; kill-switch and agent budgets are covered by tests, not a chaos harness.
- The agent loop is started by an operator call and chooses tools with the deterministic policy; an LLM tool-chooser plugs in through `ports.AgentModel` but no live-LLM chooser is shipped. The agent's `verify` is an assertion from the simulated remediation result; closing stays human.
- Gemini free-tier rate limits are handled by the key pool but can still degrade to rules.

## Attribution

Fixtures, replay/check tools and baseline stack come from the organizers' pack (LotifurShabbir/pset_final); see `resources/pset/`. Open-source libraries per `go.mod` and `package.json`. Architecture and code written by the team.

## Team

Team: _TBD_. Frozen commit hash: `_TBD at freeze (Sat 2026-12-05 08:00 BST)_`.
