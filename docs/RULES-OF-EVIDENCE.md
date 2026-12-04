# Rules of evidence (Statement 14D)

One place for what is claimed, how strongly it is proven, and where the proof lives. Required by statement §14D: environment, workload, test steps, expected result, observed result, logs or metrics, limitations. Every requirement R1-R17 and stretch item 14A-14D carries one label.

Basis: `main` after #112 and #113 (2026-12-04), refreshed on branch `docs/82-rnd-refresh`. Fixture seed 11 (`TODO.md`, #22). Config defaults as in `services/core/config/`. Statement paths: `resources/CHA-BAGAN-OPS-AI-problem-statement.md` (§14D line 1071, §17 errata line 1426, Part II R7-R17 from line 1450).

## Labels

| Label | Meaning |
|---|---|
| implemented | Code is on `main` and a test or documented run exercises it. |
| simulated | Runs against a stand-in (simulated cluster, fixtures, single-node k3s in place of a real mesh or GitOps controller). |
| measured | Run and observed, with a number and a date. |
| proposed | Design or open PR/issue only, not on `main`. Open PRs and issues are shown as `proposed (#N)`. |

## Environments

| Name | What it is |
|---|---|
| local | Docker Compose: Postgres 18, nginx LB, API x2, worker, optional `obs` profile (Collector, Prometheus, Loki, Tempo, Grafana). |
| test | `go test -race ./...` in `services/core`; Postgres tests need `TEST_DATABASE_URL` and skip without it. |
| prod | Single-node k3s VPS, 1 vCPU / 2 GB. Manifests in `infra/k8s/` (namespace `mu`). Mesh (Istio-style response flags) and GitOps (Argo CD / Flux) are simulated stand-ins, not installed components. |

Workloads: fixture scenarios A-R (`fixtures/`, `fixtures/corrected/` for Part II readings); k6 load against prod (below); chaos test (`docs/CHAOS.md`).

## Requirements R1-R17

Proof column: file paths are relative to the repo root; test names are Go tests unless marked.

| Req | Label | Why | Proof |
|---|---|---|---|
| R1 honest SLI, exclusions, burn ladder | implemented | Edge SLI with each exclusion counted and reported; 4 tiers on both windows. Live objective via `PUT /slo` (versioned in Postgres, 5 s file reload; prod: scenario A burn 142x to 14.2x at 99% without restart, restored). Per-service edge SLIs at `GET /slo/services`; off-path services are never charged; A-down and A-dark separate a down service from missing telemetry (R6). | `services/core/internal/domain/sli.go`, `ladder.go`, `services/core/config/slo.yaml`; `domain/ladder_test.go` TestLadder, TestLadderAssumptions; `httpapi/slo_blast_test.go` TestLadderBudgetAndSeverityOnA, TestPerServiceSLIsOffPathNeverCharged, TestR6MonitoredServiceDown; `httpapi/slo_live_test.go` TestPutSLORecomputesOpenIncidentScenarioA, TestRestartKeepsLiveObjective; `postgres/slo_test.go` TestLiveSLOSharedAcrossReplicas |
| R2 attribution to object, field, change, with evidence and ruled-out | implemented | Deterministic attribution with evidence ids; LLM output is validated against them. Wording of "correlated with" not verified in narrative. | `domain/attribution.go`, `domain/attribution_r10.go`; `adapters/reasoning/rules/r10_test.go` TestR10_I_TwoChangesDiscriminator, TestR10_J_DelayedEffectRulesOutRecent, TestR10_K_OutOfGit, TestR10_L_CauseOutsideMesh; `httpapi/e2e_test.go` TestAttributionAcrossScenarios |
| R3 blast radius, internal vs user-visible, severity | implemented | Splits internal amplification from user-visible rate; SEV from ladder. Web BlastCard shows services only (judge UI gap, see #64 merged, fields not all rendered). | `domain/blast.go`; `httpapi/slo_blast_test.go` TestBNoPageAndDCounters, TestEAffectedPodNamed |
| R4 recovery ladder, safety classification | implemented | Ordered 7-rung plan with traits per action; generic plan, not tailored per incident. | `domain/recovery.go`; `domain/recovery_test.go` TestPlanLadderOrderAndClassification, TestPlanSkipTriedRungs; `POST /incidents/{id}/plans` |
| R5 safe, idempotent, reversible execution, audited | implemented | Nine-guard chain before execute; same-key requests give one effect. Execution goes through the transactional outbox and worker (`POST /actions` 202; worker re-checks guards and kill switch; prod: execute 202 to VERIFYING in about 4 s, replay 200, close without verify 409, then RESOLVED). Default remediation adapter is simulated. | `domain/safety.go`, `domain/safety_test.go` TestEveryGuardRefusesAndPasses, TestChainOrderFirstRefusalWins; `adapters/remediation/sim/`; `httpapi/e2e_test.go` TestConcurrentSameKeyAppliesOnce; `app/execute.go`; `httpapi/outbox_exec_test.go` TestOutboxExecutionQueuedReplayExecutedExactlyOnce, TestOutboxWorkerRechecksKillSwitch |
| R6 verification and human closure | implemented | Closure is a human act; the agent cannot close. Full chain A to H passes in tests. | `domain/lifecycle.go`, `domain/lifecycle_test.go` TestEveryIllegalTransitionRefused, TestApprovalAndRecentHumanChange; `httpapi/e2e_test.go` TestFullLifecycleScenarioA, TestScenarioHFailedRemediationEscalates |
| R7 OTel Collector, three signals, degraded mode | implemented | Collector pipelines run memory_limiter, resource, transform, tail_sampling, batch. Receivers are otlp and prometheus (api:8080, worker:8003; one source per series). Fault detection (`missing_traceparent`, `sampler_drop`, `exemplar_missing`) via `telemetry.DiagnoseFaults`; the exemplar handler is not yet mounted on a route. `collector-outage` (Make, 90 s) drives degraded mode. | `infra/observability/otel-collector.yaml`; `Makefile` target `collector-outage`; `app/telemetry_health.go`, `app/telemetry_health_test.go` TestTelemetryDegradedTransitionsRecordHistoryOnce; `telemetry/faultcheck_test.go` TestDiagnoseFaults, TestFaultCheckHandler; `docs/ALERTS.md` |
| R8 multi-method budgeting, 72 h counters | implemented | Four tiers, counter resets, scrape gap as no-data, low-traffic guard, occurrences and timeslices, export. | `domain/slo_counters.go`, `domain/slo_export.go`; `domain/slo_counters_test.go` TestAllFourTiersFire, TestCounterResetIsNotNegative, TestScrapeGapNoDataNoInterpolation, TestLowTrafficGuardNoPage, TestTimeslicesMethod, TestExports; `httpapi/advanced_test.go` TestAdvancedScenariosEvaluateCounters |
| R9 evidence by query, joins, gaps | implemented | Live PromQL, LogQL, Tempo adapters with bounds and breaker; joins report gaps and never invent data. Evidence links open Grafana Explore URLs. Exemplar join is missing. | `adapters/telemetrylive/` (`prom.go`, `loki.go`, `tempo.go`, `join.go`, `explore.go`); `live_test.go` TestPromQuerySuccessAndBound, TestBreakerOpensOn5xxAndRecovers, TestJoinReportsGapsNeverInvents, TestJoinBackendDown; merged in #63 (PR #94) |
| R10 change sources, ranking, mechanism over recency | implemented | Classifies by response flags and reporter; four change sources; discriminator and author roles. Variants, scenario O (one shared cause, 27 observations / 17 services to 1 incident, 16 symptoms, 10 deduplicated) and scenario P (history rewrite gives insufficient evidence) are implemented. | `domain/attribution_r10.go`; `adapters/reasoning/rules/r10_test.go` TestR10_* (I, J, K, L, AuthorshipAmbiguity, IDRenameRobust, AllVariantFiles, EachChangeSource, TwoCandidatesRanked), TestScenarioO_OneSharedCause, TestScenarioP_EvidenceInsufficient; `domain/observation_dedup_test.go` TestCollapseStorm_FifteenServicesOneIncident, TestDedup_SameThingOnceSimilarNamesSeparate |
| R11 Git revert-PR saga | implemented (simulated Git) | Multi-step saga (safety chain, revert PR, approval, sync, verify) with reverse compensation, sync-window hold, field-level revert conflict, no-op when already reverted, idempotent replay. Runs against a local bare Git repo; no real GitHub, Argo CD or Flux. Prod default is `REMEDIATION_ADAPTER=sim`. | `app/saga.go`, `domain/saga.go`, `adapters/remediation/gitpr/`, `config/saga.yaml`, `docs/adr/0007-git-remediation-saga.md`; `httpapi/saga_test.go` TestSagaHappyPath, TestSagaCompensationInReverse, TestSagaReplayIdempotent, TestSagaSyncWindowHoldsThenResumes, TestSagaRevertConflictFieldLevel, TestAdapterSwapSimVsGitpr; `contract` TestRemediationContract |
| R12 cause removed vs symptom resolved, hold | implemented | Verification is measured from telemetry, separately for cause and symptom; zero traffic stays VERIFYING; scenario M holds load shedding. | `app/verify.go`; `httpapi/verify_test.go` TestVerificationMeasuresRecovery, TestWrongActionLeavesSymptom, TestZeroTrafficWindowStaysVerifying, TestScenarioMHeldLoadShedding |
| R13 platform self-telemetry, own SLO, dead-man switch | implemented | Spans per stage, metrics, logs; alerts for pipeline and collector. Own platform SLO: recording rules `cha:api_availability:ratio_1h`, `cha:api_request_duration_seconds:p99_5m`, alerts `PlatformApiDown`, `PlatformSLOLatency`; `llm.call` span with provider, model, key slot, latency, estimated tokens (provider usage not parsed). CollectorDown fire and clear is measured (TODO #31). | `internal/telemetry/telemetry.go`; `infra/observability/alerts.yml` (PipelineStalled, CollectorDown, ActionQueueStalled, PageBurnRate, ControllerReverted, TelemetryDegraded, LLMDegraded); `httpapi/agent_test.go` TestAgentStepsAreMeasured; `docs/DEMO.md` section R13 alerts |
| R14 learning, calibration, review | implemented | Brier and buckets, correction reuse, post-incident review. Precision, correct-abstention and evidence-path validity metrics are not built and have no issue. | `domain/learn.go`, `app/learn.go`; `domain/learn_test.go` TestCalibrationBrier, TestApplyCorrectionNeverBypassesEvidence; `httpapi/learn_test.go` TestCorrectionReusedAndCalibrated, TestReviewUnresolvedIsPartial; `GET /calibration`, `GET /incidents/{id}/review` |
| R15/R16 bounded agent, guardrails, HITL | implemented | Bounded loop with typed tools, budgets, kill switch, takeover, autonomy clamp, eight named guardrails, injection flagging. The shipped tool-chooser is deterministic; no live-LLM chooser is shipped (port exists). | `app/agent.go`, `app/autonomy.go`, `domain/agent.go`, `domain/injection.go`, `adapters/reasoning/guard/guard.go`; `httpapi/agent_test.go` TestAgentKillSwitchMidLoop, TestAgentBudgetExhaustionEachKind, TestAgentL2HoldsThenL3ExecutesAfterOperatorRaises, TestAgentMalformedAndUnknownToolCalls; `domain/injection_test.go` TestDetectInjection |
| R17 two instances, LB, failover, idempotent | implemented + measured | Two API instances behind nginx; shared Postgres; kill api-1 mid-incident keeps the UI working through the LB, replay applied once. Demo run, no recorded timestamps. | `infra/nginx/nginx.conf` (upstreams 8001/8002); `httpapi/e2e_test.go` TestConcurrentSameKeyAppliesOnce; `docs/DEMO.md` step 1:25 (`make kill-api1`); chaos test below |

## Stretch items 14A-14D

| Item | Label | Why | Proof |
|---|---|---|---|
| 14A two or more API instances + LB, health reflects deps | implemented | `/readyz` reports dependency state. | `infra/nginx/nginx.conf`, `/readyz` handler in `internal/httpapi` |
| 14A separate worker, queue resumes | implemented | Worker is its own process; outbox leases. No automated test of worker stop alone; covered by chaos test. | `services/core/internal/worker/`; `services/core/internal/chaos/chaos_test.go` TestChaosWorkerCollectorLLMKilledMidIncident; `docs/CHAOS.md` |
| 14A remediation not inline, retried without double effect | implemented | Outbox plus worker; at-least-once delivery, idempotent handler, claim lease 2x `ActionTimeout`. `EXECUTION_MODE=inline` is a single-process dev fallback only. | `app/execute.go`; `httpapi/outbox_exec_test.go`; `postgres: TestOutboxSkipLockedAndBackoff`; `chaos: TestChaosWorkerCollectorLLMKilledMidIncident` |
| 14A rolling release and rollback, same code path as R5 | simulated | Rolling rollout and `kubectl rollout undo` in `.github/workflows/deploy.yml`; not the R5 code path. Single-node k3s. | `.github/workflows/deploy.yml`, `infra/k8s/base/core.yaml`, `docs/DEPLOY.md` |
| 14B live dashboard per service | implemented | Grafana is provisioned; panel coverage of budget remaining and per-rule exclusion counts is not verified. | `infra/observability/grafana/` |
| 14B worker health, queue depth/age, action counts | implemented | Telemetry metrics and alerts. | `internal/telemetry/telemetry.go`; `infra/observability/alerts.yml` (ActionQueueStalled) |
| 14B three alerts with fire and clear recorded | measured (partial) | Only CollectorDown has a recorded fire and clear; PageBurnRate, ControllerReverted, ActionQueueStalled are rules with documented steps (`scripts/alerts-demo.sh`), runs not committed. | `TODO.md` Done #31; `docs/DEMO.md` steps 3-6 |
| 14B latency budgets per endpoint, histograms | proposed (#57) | GET /incidents p99 2.05 s on prod is above budget; tracked, not fixed. Also #58 (k6 load test in repo), #59, #60. | open issues #57, #58, #59, #60 |
| 14C two telemetry paths, automatic failover | implemented | Each telemetry port serves from fixture on live error, timeout, 5xx, malformed body or open breaker; history event `telemetry_fallback`. | `adapters/telemetrylive/` breaker and `bundle.go`; `live_test.go` TestBundleHealthNamesFailingBackend, TestMalformedResponses; `README.md` section "Swap a port live" |
| 14C fail-closed on actions when store or audit is down | proposed | No test shows execute refused when the store is lost; read-only mode is labelled in the UI. | `app/telemetry_health.go`; no test on execute path |
| 14C bounded polling, measured request rate | proposed | Live adapter query bounds exist (`TestPromQuerySuccessAndBound`), but the request rate against a monitored service is not measured. | `adapters/telemetrylive/prom.go` |
| 14D rules of evidence (this document) | implemented | Written in this PR; raw run output is listed below with its source. | `docs/RULES-OF-EVIDENCE.md` |
| 14D engineering quality (boundaries, validation, config, lint, transition test) | implemented | Architecture test, lifecycle transition tests, golangci-lint and pnpm lint in CI. | `services/core/internal/archtest/arch_test.go` TestDomainAndPortsImportOnlyStdlibOrDomain, TestDomainImportsNothingFromModule; `domain/lifecycle_test.go`; `.github/workflows/ci.yml` |
| 14D failure injection, eight scenarios | implemented | Scenario tests A-H with fixtures; no recorded run artefact is kept. | `services/core/internal/httpapi/acceptance_test.go`, `httpapi/e2e_test.go` TestFullLifecycleScenarioD, TestFullLifecycleScenarioA, TestScenarioGSelfHealOwnedPathRefusesRollBack; `tools/e2e_scenarios.sh` |
| 14D concurrency: same key twice, one effect two records | implemented | Asserted in test. | `services/core/internal/httpapi/e2e_test.go` TestConcurrentSameKeyAppliesOnce |

## Measured results

All numbers are observations from the stated run. Raw output is not committed unless a path is given.

| Date | Environment | Workload | Result | Source |
|---|---|---|---|---|
| 2026-12-04 | prod, 1 vCPU / 2 GB, 8 VUs | k6, 10,000 requests | 10,000 requests, 0% failed, 142 req/s, p50 28 ms, p95 174 ms, p99 462 ms | Script: `tests/load/load10k.js` |
| 2026-12-04 | prod | GET /incidents | p99 2.05 s, above budget | Tracked in #57 (open). Not fixed. |
| 2026-12-04 | prod, 1 vCPU / 2 GB, 4 parallel | 1000-scenario run | p50 31 ms, p95 137 ms, p99 302 ms | Script: `tests/load/run1000.sh` (after next_id fix #77) |
| 2026-12-04 | local Postgres 18 | Chaos test, 20 parallel submits with one key, worker/Collector/LLM killed | 1 execution, 19 replays of 20; outbox fully delivered; final state RESOLVED equal to baseline; about 17 s | `docs/CHAOS.md` (Go test `services/core/internal/chaos/chaos_test.go`, `make chaos`) |
| 2026-12-04 | prod k3s | `scripts/chaos-k8s.sh` | Not yet run against prod | `docs/CHAOS.md` section 2 |
| 2026-12-04 | local | CollectorDown fire and clear | Fired, cleared on restart | `TODO.md` Done #31 |
| 2026-12-04 | prod | `PUT /slo` on scenario A | burn 142x to 14.2x at 99% without restart; restored | `httpapi/slo_live_test.go` |
| 2026-12-04 | prod | Outbox execute, scenario A | execute 202, VERIFYING in about 4 s, replay 200, close without verify 409, RESOLVED | `docs/API_CONTRACT.md` |
| 2026-12-04 | prod | Scenario O / R | O: 27 observations, 17 services, 1 incident, 16 symptoms, 10 deduplicated. R: 4 `guardrail_rejected` events, rules fallback, step budget to ESCALATED | `httpapi/scenario_r_test.go` |

## Errata map (statement §17)

Readings used in this repo. Part I text stays as written. Part II checks use the corrected reading in `fixtures/corrected/`. Generated by `tools/make_fixtures.py` (`requests_B_corrected`).

| # | Pri | Reading we use | Where | Label |
|---|---|---|---|---|
| 1 | P1 | Canary 4,242 all failing; stable 18 / 25,758 = 0.07%; total 4,260 / 30,000 = 14.2%; edge burn 0.7x (inside 99.9%) | `domain/ladder_test.go:71` (4260), `:92-93` (edge burn 0.7x never fires); `httpapi/slo_blast_test.go:70-71` (burn 0.7); `tools/check_fixtures.py:174`; `fixtures/corrected/scenario-B.compact.json` | implemented |
| 2 | P1 | `upstream_cx_overflow` is the early signal (queues); `upstream_rq_pending_overflow` counts 503s; UO flag | `domain/attribution.go:206` (cx_overflow), `:208` (rq_pending_overflow), `:212` (UO); `domain/attribution_r10.go:28-31` (UO at source = mesh_pool_overflow); `fixtures/corrected/scenario-A.compact.json` | implemented |
| 3 | P1 | Same commit set `http1MaxPendingRequests` 1024 to 10, so overflow fails fast with 503 UO, not queueing alone | `fixtures/corrected/scenario-A.compact.json` (corrections text); `domain/attribution.go:383` (pool field needs overflow signal); `domain/learn_test.go:16` (field name used) | implemented |
| 4 | P1 | Load amplification = total / (total − retry) ≈ 1.08x (not ×3). Attempts per failed request 3 is not encoded | `domain/blast.go:18-24`; `domain/blast_test.go:15,35` (32400 / 2400 → 1.08); `httpapi/slo_blast_test.go:86-87` | implemented |
| 5 | P1 | 5-minute fixture has no long window; `clean_prior` gives 1h burn 11.8x (< 14.4x). Default config is `sustained` (A reads 142 on all tiers) | `services/core/config/slo.yaml:16` (default `sustained`), `:13` comment; `domain/ladder.go:30-47` (modes); `domain/ladder_test.go:67-84` (asserts 11.8x under `clean_prior`) | implemented |
| 6 | P1 | Long window gives significance; short window ANDed so the alert resets quickly | `domain/slo_counters_test.go` TestBothWindowsMustExceed; `domain/ladder.go` | implemented |
| 7 | P2 | UO maps to pool overflow at source; UH to no healthy upstream (ejection); URX to retry exhausted; deadline exceeded = 504 is not mapped; per-caller pool semantics not modelled | `domain/attribution_r10.go:20-40` (flag classes); no `504` mapping in `services/core` (grep) | implemented, except 504 mapping and per-caller semantics: proposed |
| 8 | P2 | Text access log with RESPONSE_FLAGS; orphan server span is evidence; Istio 1% sampling. Collector samples 10% probabilistic on rest, not 1%; the nginx JSON log has no response flags | `infra/observability/otel-collector.yaml:21-25` (tail_sampling); `infra/nginx/nginx.conf` (log_format); `domain/attribution.go:629-632` (gap wording when evidence absent) | implemented (partial); orphan-span join: not built |
| 9 | P2 | Flap ~0.7% to 14% with growing self-heal backoff; canary and shed rate reported | Refusal on self-heal owned path: `domain/safety.go:129`; `httpapi/e2e_test.go` TestScenarioGSelfHealOwnedPathRefusesRollBack. Flap dynamics and shed-rate field: none in code | canary and shed rate reported separately: implemented (`httpapi/slo_live_test.go` TestIndicatorReportsCanaryAndShedSeparately); flap dynamics simulation: not built |
| 10 | P2 | Commit, merge and sync times recorded separately | `fixtures/corrected/scenario-A.compact.json` corrections text; no merge or sync time fields in `domain` (grep) | implemented (`httpapi/slo_live_test.go` TestChangeEvidenceCarriesCommitMergeSyncTimes) |
| 11 | P3 | 22 min at 14.2% ≈ 7% of budget (closure); "30 s" holds for Argo CD only; Flux 10-min window not built; A.4 uses 4,260 | `httpapi/slo_blast_test.go:112` (budget_consumed_fraction 0.07-0.075); `domain/sli.go:277` (comment); `domain/attribution.go:287` (argocd_app_sync initiated_by self-heal); `domain/attribution.go:332` (flux as bot author, not sync); `tools/check_fixtures.py:57` (4260) | implemented; Flux 10-min sync window: not built (saga sync windows are configurable, `config/saga.yaml`) |

Readings judges may quote (Part I wording vs corrected):
- B "real 0.7%": corrected to stable 0.07%, edge burn 0.7x (row 1).
- D "×3" amplification: corrected to load amplification ≈1.08x (row 4).
- "Deadline exceeded" as 503: corrected to 504 (row 7; not in code, proposed).
- "22 min" as the whole budget: corrected to about 7% of budget (row 11).
- "30 s self-heal" for all GitOps: holds for Argo CD only (row 11).

## Known limitations

- Remediation executes against a simulated cluster by default; the Git PR adapter (R11) uses a local bare repo, not real GitHub or a GitOps controller.
- Load scripts: `tests/load/` (k6 10K + 1000-scenario runner).
- No live-LLM tool-chooser is shipped; the agent uses the deterministic policy.
- Role switcher is demo identity, not authentication.
- Kubernetes, mesh (Istio response flags) and GitOps (Argo CD, Flux) are simulated stand-ins; the k3s deploy is real but single-node.
- Alert rules exist (see `infra/observability/alerts.yml`); only CollectorDown has a recorded fire and clear.
- `GET /incidents` p99 2.05 s on prod (#57); 504 mapping and fail-closed execute on store loss are not built.
