# CHA-BAGAN OPS AI

SLO-driven incident operations for a payments platform. It measures an honest user-visible SLI at the edge (exclusions applied, each one explained), computes error-budget burn on config-defined ladders, attributes an incident to a specific config change with cited evidence and ruled-out alternatives, plans remediation from a recovery ladder, and executes it only through a deterministic safety chain with human approval, verification and closure. The AI explains and proposes; code decides and enforces.

## Architecture

![Architecture](docs/diagrams/architecture.png)

![Request flow](docs/diagrams/request-flow.png)

**Numbered flow** (architecture diagram badges): 1 operator opens Web or Mobile, HTTPS to the edge; 2 nginx routes UI to web and API to the 2 API pods; 3 fixtures and change events read by adapters; 4 telemetry replayed as OTLP to the collector; 5 domain pipeline (SLI, ladder, blast radius, attribute, plan, safety gate); 6 Gemini explains and proposes, falling back to recorded replay then rules; 7 incident, history and idempotency written synchronously to Postgres; 8 approved action queued in the outbox in the same transaction; 9 worker claims it (SKIP LOCKED), executes and verifies; 10 OTLP lands in Prometheus/Loki/Tempo and Grafana queries them. Source: `docs/diagrams/gen_architecture.py`.

Hexagonal (ports and adapters): a stdlib-only domain core (SLI math, exclusions, attribution, safety chain, lifecycle) with adapters swapped by configuration. Details, C4 diagrams, pipeline and lifecycle: [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md). Section 19 patterns with code and test pointers: [docs/ARCHITECTURE-PATTERNS.md](docs/ARCHITECTURE-PATTERNS.md). ADRs: [docs/adr/](docs/adr/). API: [docs/API_CONTRACT.md](docs/API_CONTRACT.md). Demo script: [docs/DEMO.md](docs/DEMO.md).

## Stack

- Go (`services/core`): domain core, API (2 instances), background worker
- Next.js operator UI (`apps/web`)
- EN/বাংলা language toggle in web and mobile (English default, Bangla optional, persisted; ids, numbers and BST timestamps stay untranslated)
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
| `EXECUTION_MODE` | `outbox` (POST /actions returns 202, the worker executes exactly once) or `inline` (executes in the request, single-process dev only). Default: `outbox` for postgres, `inline` for memory |
| `DATABASE_URL` | Postgres DSN |
| `INSTANCE_ID` | api-1 / api-2 (set by `make api1/api2`) |
| `PORT`, `WORKER_PORT` | listen ports |
| `CONFIG_DIR`, `FIXTURES_DIR` | config and corrected fixtures paths |
| `CORS_ORIGINS` | allowed UI origins |
| `APP_ENV` | environment name |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | OTLP/HTTP collector (platform self-telemetry) |
| `TELEMETRY_ADAPTER` | `fixture` (default) or `live` for all three telemetry ports |
| `METRICS_ADAPTER`, `LOGS_ADAPTER`, `TRACES_ADAPTER` | per-port override (`fixture`/`live`), default `TELEMETRY_ADAPTER` |
| `PROMETHEUS_URL`, `LOKI_URL`, `TEMPO_URL`, `GRAFANA_URL` | live backends and the Grafana base for Explore links |
| `TELEMETRY_LIVE_WINDOW` | `now` (default, replayed data lands now) or `scenario` (query the fixture's own window) |
| `REASONING_ADAPTER` | `llm` / `rules` / `fault` |
| `LLM_PROVIDERS` | ordered provider list (default `gemini`) |
| `LLM_TIMEOUT` | per-call timeout |
| `LLM_<NAME>_BASE_URL`, `_MODEL`, `_API_KEYS` | per provider; key 429/5xx/timeout cools down, 401/403 disables; all down then next provider then rules |

Files in `services/core/config/`:

- `slo.yaml`: per-service objective and window, budgeting method, exclusions (canary, mesh rate-limit, retries), burn ladder (long/short windows, factors), safety (human-change hold minutes, emergency pattern, self-heal controllers), timezone. Change the objective and the SLI/budget is recomputed from stored data with no code change.
- `agent.yaml`: reasoning adapter, autonomy levels per action, kill switch, tool allowlist, loop budgets, approval timeout (escalates, never auto-approves).

### Swap a port live

Each telemetry port (metrics, logs, traces) has a fixture adapter and a live adapter (Prometheus, Loki, Tempo; free, local). Swapping is configuration only; the same incident runs either way.

```bash
make obs-up                                   # Collector, Prometheus, Loki, Tempo, Grafana (local)
make replay-live SCENARIO=A                   # replay A into the Collector, then run A with TELEMETRY_ADAPTER=live
# swap ONE port, keep the others on fixtures:
METRICS_ADAPTER=live LOGS_ADAPTER=fixture TRACES_ADAPTER=fixture GRAFANA_URL=http://localhost:3000 make api1
```

- Metrics: PromQL `sum by (route, service, outcome, attempt_number, is_canary, mesh_rejected) (http_requests_total)`. The three exclusions stay labels, so the core applies the configured rules and still reports what each removed. Result for A matches the fixture (14.2% user-visible errors, burn 142). Scenarios with 1-minute counters (I..Q) keep their fixture counters.
- Logs: LogQL on the scenario's services; traces: Tempo trace-by-id for trace ids found in those logs. Evidence refs from live adapters are Grafana Explore URLs.
- Failover: live error, timeout, 5xx, malformed body, open breaker or an empty window serves that port from the fixture, appends history event `telemetry_fallback` `{port, reason}` and makes `/readyz` degraded until the live port answers again. Data is never invented.
- Limits: `replay-live` is local-only. The Collector OTLP port is bound to 127.0.0.1 in compose and is not exposed on the VPS; to replay against the k8s obs overlay use `kubectl -n mu port-forward svc/otel-collector 4318:4318` and `SCRAPE_WAIT=35` (Prometheus scrapes every 30s there). Replay posts counters as `0` then the totals, so original per-minute offsets are not preserved (sustained windows still match). Fixture trace ids such as `tr-a01` are not valid OTLP ids, so Part I traces are not replayed and live trace evidence appears only for real ids; Part II scenarios replay traces and logs with `make replay`.

## Demo roles

Page-by-page UI explanation for presenters: [docs/UI-GUIDE.md](docs/UI-GUIDE.md).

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

| Scenario | What it shows |
|---|---|
| A-H | Part I (corrected) incidents |
| A-down, A-dark | Monitored service down vs telemetry dark (R6): per-service SLIs at `GET /slo/services` |
| I-Q | Part II advanced: two changes, delayed effect, non-Git change, outside-mesh cause, metastable, gray failure, alert storm, blind spot, prompt injection |
| O, P | O: 27 observations across 17 services collapse to one incident (16 symptoms, 10 deduplicated). P: history rewrite gives `insufficient evidence`, no invented cause |
| R | Faulty model: reasoning forced to the fault adapter. Attribution rejects malformed JSON, invented evidence ids, out-of-schema output (`guardrail_rejected` in `/history`) and falls back to rules; `POST /incidents/{id}/agent/run` repeats one plan, the repeat guard rejects it and the step budget stops the loop (`/trajectory`) |

## Requirement map

Full evidence (environment, workload, proof, limitations, measured numbers, errata readings): [docs/RULES-OF-EVIDENCE.md](docs/RULES-OF-EVIDENCE.md).

Evidence labels: implemented (code + tests), simulated (against simulated cluster/fixtures), measured (run and observed), proposed (design only; open PR/issue shown as `proposed (#N)`).

| Req | Where | Label |
|---|---|---|
| R1 honest SLI, exclusions, burn ladder (live `PUT /slo` + 5 s file hot reload, versioned in Postgres) | `domain/sli.go`, `domain/ladder.go`, `config/slo.yaml` | implemented |
| Per-service edge SLIs + monitored-service-down demo (statement §5 R1, §6 R6) | `domain/service_sli.go`, `GET /slo/services`, scenarios `A-down` / `A-dark` | implemented |
| R2 attribution + evidence + ruled-out | `domain/attribution.go`, `domain/attribution_r10.go`, `adapters/reasoning/*` | implemented |
| R3 blast radius, severity | `domain/blast.go` | implemented |
| R4 recovery ladder / plan | `domain/recovery.go`, `POST /incidents/{id}/plans` | implemented |
| R5 safe remediation, approval, idempotent execute | `domain/safety.go`, `adapters/remediation/sim`, `app/execute.go` | implemented (simulated cluster by default; `POST /actions` returns 202, worker executes via transactional outbox; `TestOutboxExecutionQueuedReplayExecutedExactlyOnce`; prod: execute 202 to VERIFYING in about 4 s) |
| R6 verification and human closure | `domain/lifecycle.go`, `app/lifecycle.go` | implemented |
| R7 OTel collection | `infra/observability/otel-collector.yaml`, `adapters/telemetrylive`, `make collector-outage` | implemented (Collector prometheus receiver, `telemetry.DiagnoseFaults`: `TestDiagnoseFaults`; `docs/ALERTS.md`) |
| R8 multi-method budgeting, 72 h counters | `domain/slo_counters.go`, `domain/slo_export.go` | implemented |
| R9 evidence queries and joins | `adapters/telemetrylive/` (Prometheus/Loki/Tempo, `TELEMETRY_ADAPTER=live`) | implemented (exemplar join missing) |
| R10 change sources, ranking, discriminator | `domain/attribution_r10.go`, `adapters/reasoning/rules/r10_test.go` | implemented (variants, scenarios O/P: `TestR10_AllVariantFiles`, `TestScenarioO_OneSharedCause`, `TestScenarioP_EvidenceInsufficient`) |
| R11 Git revert-PR Saga with reverse compensation | `app/saga.go`, `domain/saga.go`, `adapters/remediation/gitpr`, ADR 0007 | implemented against a local bare Git repo (`TestSagaHappyPath`, `TestSagaCompensationInReverse`, `TestSagaReplayIdempotent`); no real GitHub/Argo CD/Flux; prod default `REMEDIATION_ADAPTER=sim` |
| R12 cause vs symptom verification, hold | `app/verify.go`, `httpapi/verify_test.go` | implemented |
| R13 platform self-telemetry, alerts | `internal/telemetry`, `infra/observability/alerts.yml` | implemented (alerts incl. `PlatformApiDown`, `PlatformSLOLatency`; `llm.call` span; CollectorDown fire+clear measured; PageBurnRate/ControllerReverted recorded runs not yet committed) |
| R14 learning, calibration, review | `domain/learn.go`, `app/learn.go`, `GET /calibration`, `GET /incidents/{id}/review` | implemented |
| R15/R16 bounded agent, guardrails | `app/agent.go`, `app/autonomy.go`, `adapters/reasoning/guard`, `domain/injection.go` | implemented (deterministic tool-chooser; live-LLM chooser not shipped) |
| R17 two instances + LB, failover | `infra/nginx`, shared Postgres, idempotency | implemented + measured (kill api-1 demo) |
| Chaos: worker/Collector/LLM killed mid-incident (#61) | `internal/chaos/chaos_test.go`, `docs/CHAOS.md` | measured (1 execution / 19 replays of 20, 2026-12-04) |
| Web judge UI (#64) | `apps/web` | implemented |
| Bangla toggle (#101) | `apps/web/components/LangToggle.tsx`, `apps/web/lib/i18n-dict.ts`, `apps/mobile/src/i18n/dict.ts` | implemented |
| Observation dedup, alert storm (§8) | `domain/observation_dedup.go`, `app/dedup.go`; scenario O: 27 observations, 17 services, 1 incident, 16 symptoms, 10 deduplicated | implemented (`TestCollapseStorm_FifteenServicesOneIncident`, `TestAdvancedAlertStormOneIncident`) |
| Architecture patterns (§19) | [docs/ARCHITECTURE-PATTERNS.md](docs/ARCHITECTURE-PATTERNS.md), [rnd/09-architecture-patterns.md](rnd/09-architecture-patterns.md) | implemented |
| 10K load test | `tests/load/load10k.js` | measured (0% failed, p99 462 ms; `GET /incidents` p99 2.05 s tracked in #57) |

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

- Telemetry defaults to fixtures; live Prometheus/Loki/Tempo adapters exist (`TELEMETRY_ADAPTER=live`) but the demo and acceptance tests run on fixtures.
- Remediation executes against a simulated cluster by default (`REMEDIATION_ADAPTER=sim`, also in production). The Git revert-PR Saga (`gitpr`) works against a local bare repo only: no real GitHub, Argo CD or Flux. `EXECUTION_MODE=inline` is a single-process fallback, not exactly-once across processes.
- Occurrences is the default budgeting method (timeslices is supported in the SLO calculation).
- `GET /incidents` p99 2.05 s on prod is above budget (#57). Fail-closed execute when the store is lost is not tested.
- The role switcher is demo identity, not real authentication.
- Kill-switch and agent budgets are covered by tests; chaos is covered for worker, Collector and LLM killed mid-incident (`make chaos`), not for the k3s prod (`scripts/chaos-k8s.sh` not yet run).
- The agent loop is started by an operator call and chooses tools with the deterministic policy; an LLM tool-chooser plugs in through `ports.AgentModel` but no live-LLM chooser is shipped. The agent's `verify` is an assertion from the simulated remediation result; closing stays human.
- Gemini free-tier rate limits are handled by the key pool but can still degrade to rules.

## Attribution

Fixtures, replay/check tools and baseline stack come from the organizers' pack (LotifurShabbir/pset_final); see `resources/pset/`. Open-source libraries per `go.mod` and `package.json`. Architecture and code written by the team.

## Diagrams

Each diagram is explained (what it shows, how to read it, a 30-second script, judge Q&A, code path) in [rnd/08-diagrams-explained.md](rnd/08-diagrams-explained.md). Sources: [rnd/diagrams/](rnd/diagrams/).

### Problem & scope

![Use case: who (viewer, operator, approver, admin, agent) can do what.](rnd/png/a-usecase.png)

*Use case: who (viewer, operator, approver, admin, agent) can do what. Look at: Actors on the left, use cases in the middle; note the agent never approves or closes.*

![Organizer figure: the five stages of the incident loop.](docs/figures/five-stages.png)

*Organizer figure: the five stages of the incident loop. Look at: Follow the stages left to right and map them to our pipeline.*

![Telemetry path (organizer fig 8)](docs/figures/fig8.png)

*Telemetry path. Look at: load generator to OTel Collector to Prometheus/Loki/Tempo, query ports, then correlation in the domain core; join failure is a reported gap.*

![Ports and adapters (organizer fig 9)](docs/figures/fig9.png)

*Ports and adapters. Look at: the domain core in the centre, driven ports on the right, swappable adapters beyond them.*

![Remediation safety chain (organizer fig 10)](docs/figures/fig10.png)

*Remediation safety chain. Look at: the guard chain on top, then revert, approval, sync check, verification; red boxes are refusal and compensation paths.*

![Bounded agent (organizer fig 11)](docs/figures/fig11.png)

*Bounded agent. Look at: untrusted input, observe-plan-act loop, input/tool/output/budget guardrails, human checkpoint; budget breach escalates, never auto-approves.*

### Architecture

![C4 context.](rnd/png/i1-c4-context.png)

*C4 context. Look at: Our system in the middle, operators and external systems around it.*

![C4 container.](rnd/png/i2-c4-container.png)

*C4 container. Look at: Web, two API instances, worker, Postgres, nginx, observability and LLM.*

![Hexagonal layout.](rnd/png/l-hexagonal.png)

*Hexagonal layout. Look at: The stdlib-only domain core in the centre; adapters on the outside, arrows point inward.*

![8-stage pipeline.](rnd/png/h-pipeline.png)

*8-stage pipeline. Look at: Collect to Learn with R-numbers per stage and where the chain can stop.*

### Flows

![Scenario A sequence.](rnd/png/c-seq-scenario-a.png)

*Scenario A sequence. Look at: Detect (14.2%, 142x burn), attribute commit a41f9c2, plan, approve, execute, verify.*

![Replay and failover.](rnd/png/d-seq-replay-failover.png)

*Replay and failover. Look at: Kill api-1; the LB serves from api-2 and the replayed request is applied once.*

![LLM sequence.](rnd/png/e-seq-llm.png)

*LLM sequence. Look at: LLM output is validated; any failure falls back to rules.*

![Safety chain.](rnd/png/g-safety-chain.png)

*Safety chain. Look at: Each guard in order; the first refusal stops execution and is recorded.*

![SLI data flow.](rnd/png/k-sli-dataflow.png)

*SLI data flow. Look at: Raw requests, exclusions removed, user-visible SLI, burn.*

### Data & state

![Postgres ER diagram.](rnd/png/b-er.png)

*Postgres ER diagram. Look at: Incidents, plans, history, outbox, idempotency, leases.*

![Incident lifecycle.](rnd/png/f-state-lifecycle.png)

*Incident lifecycle. Look at: States and allowed transitions; only a human resolves.*

### Delivery

![Deployment.](rnd/png/j-deployment.png)

*Deployment. Look at: Merge, CI, GHCR SHA images, deploy job, k3s namespace mu, auto-undo on failed rollout.*

## Deployment

Merge to `main` runs CI, then builds images tagged with the commit SHA and pushes them to GHCR. The deploy job renders the kustomize manifests with that SHA, applies them to the VPS k3s cluster (namespace `mu`) and waits for rollout (180 s). A failed rollout triggers `kubectl rollout undo` and fails the job; a successful one prunes old pods and images. Details and one-time setup: [docs/DEPLOY.md](docs/DEPLOY.md).

## Team

Team: **tect0nic**

Frozen commit hash: recorded at code freeze, Sat 2026-12-05 08:00 BST (see Releases/tag `freeze`)
