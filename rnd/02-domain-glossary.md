# 02 - Domain glossary

Plain-English definitions, each tied to where it matters in this challenge.

## SLO vocabulary

| Term | Meaning here |
|---|---|
| **SLI** (service level indicator) | Fraction of *user-visible* requests that succeeded, measured at the **edge** (`gateway-edge` / edge request path). Not a dashboard widget: we read raw series and apply exclusions ourselves. |
| **SLO** | Target for the SLI. 99.9% -> at most 1 in 1000 user requests may fail. Config, not code (`config/slo.yaml`). |
| **Error budget** | Failures the SLO allows in the window: 0.1% of requests over 30 days. At 100 req/s: 259,200,000 requests, 259,200 allowed failures. |
| **Burn rate** | observed error rate / (1 - objective). 0.142 / 0.001 = **142x**. 1x means spending the budget exactly over the window. 14.4x means the 30-day budget is gone in about 2 days. |
| **Multi-window ladder** | A tier fires only when the long AND short window both exceed the factor. Long gives significance; short makes the alert reset quickly. Single short windows fire on noise. |

The four fixed tiers (config `burn_rate_ladder`):

| Tier | Long | Short | Factor (config) | Budget gone in |
|---|---|---|---|---|
| 1 | 1 h | 5 min | 14.4 | ~2 days |
| 2 | 6 h | 30 min | 6 | ~5 days |
| 3 | 1 d | 2 h | 3 | ~10 days |
| 4 | 3 d | 6 h | 1 | ~30 days |

Our `EvaluateLadder` returns "insufficient data" (burn = nil) when a window is not fully covered by data - it never invents burn values (errata 5: a 5-minute fixture has no 1 h window; with a clean prior 55 min the 1 h burn would be 11.8x, below 14.4x).

Other SLO terms (R8): *Occurrences* vs *Timeslices* budgeting; *low-traffic guard* (fewer than N events -> "insufficient traffic", never a page); *no-data alert* during scrape gaps; *counter reset* (a restart, not negative traffic); *per-merchant SLI* (merchant M-1007 can be 100% failing inside a healthy aggregate); *latency SLI* (good = bucket le threshold); *OpenSLO / Prometheus-rule export*.

## The three exclusions (what is *not* a user-visible failure of the app)

| Exclusion id | Rule | Why |
|---|---|---|
| `canary-route` | `is_canary: true` | A failing canary is a rollout problem; stable users are unaffected. Still **report canary health** (errata 9: canary users are real users). |
| `mesh-local-rate-limit` | `mesh_rejected: true` (HTTP **429** + `x-envoy-ratelimited`, flag **RL**) | A fast local rejection never reached the app; counting it inflates errors and pollutes latency. Still report shed rate. |
| `retried-attempt` | `attempt_number > 1` | A retry after a failed original is the same user-visible failure; not an extra request. |

For each we show: requests removed, and the indicator *without* that exclusion, so a reviewer can disagree and see the consequence.

## Mesh vocabulary

| Term | Meaning |
|---|---|
| **DestinationRule** | Istio mesh object for how callers talk to a service: connection pool, outlier detection, subsets. `DestinationRule/ledger-service` holds the pool limits for ledger-service. |
| **connectionPool** | `trafficPolicy.connectionPool` - `tcp.maxConnections` and `http.http1MaxPendingRequests` etc. The incident field is `trafficPolicy.connectionPool.tcp.maxConnections` 200 -> 20. |
| **maxConnections** | Max concurrent TCP connections a caller proxy may open to the upstream cluster. |
| **http1MaxPendingRequests** | Max requests allowed to queue waiting for a connection. Errata 3: the same commit also lowered this; `maxConnections` alone gives queueing, not fast 503s. |
| **Upstream** | The service being called. `ledger-service` is upstream of `payments-api`. |
| **Reporter** | Which side's proxy emitted the metric/log: `source` (caller sidecar) or `destination`. A pool overflow is reported at the **source**; the ledger-service SERVER span is missing - that absence is evidence. |
| **Envoy response flags** | **UO** upstream overflow (circuit breaker / pool): fast 503. **URX** retry limit or max attempts exceeded. **RL** local rate limited (429). **UH** no healthy upstream / ejected host (503). **UT** upstream timeout (504, deadline exceeded). **UC** upstream connection termination. |
| `upstream_cx_overflow` | Connection-level overflow counter - fires first and only *queues* (errata 2). Part I called it the distinguishing metric; we cite it as the leading signal. |
| `upstream_rq_pending_overflow` | Pending-request overflow counter - this is what **counts the 503s** (flag UO). Errata 2. |
| `upstream_cx_pool_overflow` | A different breaker; do not confuse. |
| `upstream_rq_retry` / `upstream_rq_total` | Retry and total attempts: used for load amplification = total / (total - retry). |
| Outlier detection / ejection | Caller removes a bad host; yields 503 UH, owned by the caller's config. |
| Pool limit enforcement | Client-side in `payments-api`'s sidecar, **per caller pod** - scaling 6 -> 12 should reduce errors unless the limit lives at a shared ambient waypoint (errata 7). Restarting does nothing because the config, not the process, is wrong. |

## Change and control concepts

| Term | Meaning |
|---|---|
| **GitOps** | Config lives in Git (`infra/mesh`); a controller (Argo CD / Flux) syncs it to the cluster. Every change has history. |
| **Self-heal** | Controller mode that reverts any out-of-band (non-Git) cluster change to match Git. Our direct fix would be undone within ~30 s (Argo CD; not Flux), producing a flap. Since Git holds the bad value, the flap is ~0.7% <-> 14% with growing back-off (errata 9). Hence the guard `self_heal_ownership` and the R11 approach: fix **through Git** (revert PR). |
| **Sync window** | Period when the controller may/may not sync; `sync_window` guard. |
| **Emergency pattern** | Commit message regex (`^EMERGENCY-`) marking a deliberate, human-owned change. |
| **Human recency hold** | A change by an identified human principal within 30 min is proposed, never auto-reverted. |
| **Blast radius** | Services, routes and journeys actually affected - not everything sharing a namespace. |
| **Retry amplification** | Extra internal load from retries. Part I: 12% internal / 4% user-visible = 3. Corrected: load amplification 32400 / 30000 = 1.08; failed-attempt rate 3600/32400 = 11.1%; 3 attempts per failed request. |
| **Metastable failure** | Retries sustain overload after the cause is removed (scenario M): "cause removed, symptom persists" - hold a load-shedding step, do not loop. |
| **Gray failure** | Partial/slow degradation with green probes (scenario N): only the latency SLI fires. |
| **Autonomy L0-L3** | L0 observe, L1 suggest, L2 act with named approval, L3 act within guardrails (idempotent, reversible, allowlisted). Kill switch drops everything to L0. |
| **Recovery ladder** | Ordered least to most invasive: retry with backoff, refresh, circuit-break, fall back, roll back, quarantine, escalate. |

## Engineering patterns (and where we use them)

| Pattern | Meaning | Where |
|---|---|---|
| **Idempotency** | Replaying the same request has the same effect as running it once. We key by `Idempotency-Key` + request hash in Postgres (`request_idempotency`, `action_executions`); replay returns the stored body with `replayed: true` and logs `action_replayed`; same key + different body -> 422 `IDEMPOTENCY_MISMATCH`. | `app.mutate` in `app/service.go` |
| **Transactional outbox** | Write state change and the "work to do" message in one DB transaction; a relay delivers later. Never lost, never done without state. Claim uses `FOR UPDATE SKIP LOCKED`, attempts, backoff. | `outbox` table; `worker` |
| **Leader lease** | Worker acquires a row in `leases` so only one relays at a time. | `leases` |
| **Optimistic locking** | `incidents.version`, retry once on conflict. | `withRetry` |
| **RLS** (row-level security) | Postgres enforces per-user row visibility via `app.user_id`. Present from the scaffold migration on `users`, `refresh_tokens`, `idempotency_keys`; incident tables are *not* RLS-scoped (shared operations data). Be precise if asked. | migrations 0001 |
| **Hexagonal (ports and adapters)** | Domain core owns interfaces (ports); adapters outside implement them; swapping by config. An architecture test fails the build if core imports an adapter. | `domain`, `ports`, `adapters/*`, `archtest` |
| **Chain of Responsibility** | Safety gate as ordered guards; each refusal names the guard; adding a guard changes no existing one. | `domain/safety.go` |
| **Saga** | Multi-step remediation with compensations in reverse on failure (revert PR -> approval/CI -> sync -> verify). Our `Remediation` port has `Apply` and `Compensate`; the Git PR adapter itself is **not built** (simulated cluster only). | `ports.Remediation` |
| **State pattern** | Lifecycle transitions allowed only along declared edges; invalid transitions impossible by construction. | `domain/lifecycle.go` |
| **Circuit breaker** | After N consecutive failures stop calling a provider for a cool-down; fall back. | `adapters/reasoning/llm` |
| **Anti-corruption layer** | Vendor formats / raw model text translated and validated at the boundary only. | `guard.Validate`, fixture adapter |
| **Strategy + Specification** | Exclusion rules and ladder policy chosen/composed by config. | `config/policy.go`, `domain/sli.go` |
| **CQRS / event history** | Append-only `history_events` (UPDATE/DELETE revoked from the app role); dashboards read projections. | migration 0002 |
| **OTel / OTLP** | OpenTelemetry vendor-neutral signals; Collector fans out to Prometheus (metrics), Loki (logs), Tempo (traces). | `infra/observability` |
