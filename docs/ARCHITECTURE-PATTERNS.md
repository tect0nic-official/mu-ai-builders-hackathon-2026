# Architecture patterns (problem statement section 19)

Hexagonal core in `services/core`: `internal/domain` and `internal/ports` import only the standard library
(`internal/archtest`: `TestDomainAndPortsImportOnlyStdlibOrDomain`, `TestDomainImportsNothingFromModule`). Paths below
are relative to `services/core/internal`. Run everything with `go test -race ./...` (Postgres cases need `TEST_DATABASE_URL`).

| Pattern | Where it lives | Tests that prove it |
|---|---|---|
| Pipes and Filters | `domain/stage.go` (`Stage[I,O]`, `Pipe`, `Stop`, `StageNames`); `app/pipeline.go` (`detectStage`, `measureStage`, `ladderStage`, `blastStage`, `observed`). Stages 5-8 (attribute, plan, safety gate, act/verify) are worker/operator use cases in `app/pipeline.go`, `app/lifecycle.go`, `app/verify.go`; they publish the same `StageCompleted` / `StageStopped` events. A stop is recorded as history `stage_stopped {stage, reason}`. | `domain: TestPipeRunsStagesInOrderAndTypesFlow`, `TestPipeStopHaltsChainWithReason`, `TestStageNamesAreTheEightStageChain`; `httpapi: TestSafetyGateStopRecordsStageStopped`; the A-H acceptance suites (`TestAcceptanceCorrected`, `TestAcceptanceOtherSeed`) prove outputs are unchanged |
| Strategy + Specification | `domain/spec.go`: `Specification` (`RuleSpec`, `And`, `Or`, `Not`), `Strategy` (`NewBudgetStrategy`, `NewLadderStrategy`, `NewAutonomyStrategy`), each with `Explain()`. Exclusion rules and ladder assumption come from `config/slo.yaml`, autonomy from `config/agent.yaml`. `Indicator.exclusions[].explanation` is the additive API field. | `domain: TestSpecificationMatchesAndExplains`, `TestSLIExclusionsCarryExplanations`, `TestFormatCount`, `TestStrategiesResolveByConfigName`; `httpapi: TestIndicatorExclusionExplanations` |
| Chain of Responsibility | `domain/safety.go` (`NewSafetyChain`; every guard is an independent link, refusals name the guard) | `domain: TestEveryGuardRefusesAndPasses`; `httpapi: TestScenarioFHumanHoldProposesUntilApproved`, `TestScenarioGSelfHealOwnedPathRefusesRollBack` |
| State | `domain/lifecycle.go` (`Transition`, `CanTransition`) | `domain: TestEveryIllegalTransitionRefused`, `TestUnknownStatusInvalid` |
| Command + Saga | Actions with idempotency key and `Compensate` exist in `adapters/remediation/sim` and `app/lifecycle.go` (`Execute`). Multi-step Git remediation saga with reverse compensation in `app/saga.go` (+ `domain/saga.go`, ADR 0007) and the Git pull-request adapter `adapters/remediation/gitpr`; saga steps surface on the event bus as `stage_completed` / `action_executed`. | `httpapi: TestSagaHappyPath`, `TestSagaCompensationInReverse`, `TestSagaReplayIdempotent`, `TestScenarioHFailedRemediationEscalates`, `TestConcurrentSameKeyAppliesOnce`; `contract: TestRemediationContract` |
| Transactional Outbox | `ports.Tx.Enqueue`, `app/pipeline.go` (`ProcessOutbox`), `adapters/postgres`, `adapters/memstore`. Now also covers remediation (#83): `POST /actions` commits `queued` action + `action_queued` history + `action.execute` message in one tx and returns 202; `app/execute.go` (`executeQueued`) re-runs the guard chain in the worker, executes once (the action must still be `queued` inside the tx; the Remediation port dedupes on the idempotency key for a crash before commit) and stores the final idempotent response. Delivery is at-least-once, the handler idempotent, claim lease = 2x `ActionTimeout`. `EXECUTION_MODE=inline` is a single-process dev/test fallback (default for `STORE=memory`, whose store cannot be shared with a separate worker); it is not exactly-once across processes. | `postgres: TestOutboxSkipLockedAndBackoff`; `contract: TestStoreContract`; `httpapi: TestOutboxExecutionQueuedReplayExecutedExactlyOnce`, `TestOutboxWorkerRechecksKillSwitch`; `chaos: TestChaosWorkerCollectorLLMKilledMidIncident` |
| Event Sourcing + CQRS | `domain/rebuild.go` (`Rebuild`, `Project`, `Diff`, `EvStateChanged`); `app/events.go` (`Service.Rebuild`, `evStore` appends `state_changed` in the same transaction as every status/severity change); read-only `GET /incidents/{id}/rebuild` in `httpapi/httpapi.go` returns rebuilt vs stored plus `consistent` | `httpapi: TestRebuildMatchesStoredStateAcrossAllScenarios` (A-H, after every lifecycle step), `TestRebuildUnknownIncident404`; `domain: TestRebuildFoldsEventsAndDiffFindsDrift` |
| Anti-Corruption Layer | `adapters/telemetrylive` (vendor JSON to ports types), `adapters/reasoning/guard` (raw model text validated), `adapters/fixture` | `telemetrylive: TestMalformedResponses`; `llm: TestGuardrailFallbacks`; `fault: TestScenarioR` |
| Circuit Breaker, Bulkhead, Retry Budget | `adapters/resilience` (`Bulkhead`, `RetryBudget`, `Breaker`, `Guard`); applied in `adapters/reasoning/llm`, `adapters/telemetrylive/client.go`, `adapters/notify/log`. Metrics `cha_bulkhead_rejected_total{adapter}` and `cha_retry_budget_exhausted_total{adapter}` in `telemetry/resilience.go`. Config: `BULKHEAD_MAX`, `RETRY_BUDGET_PERCENT`, `LLM_MAX_CONCURRENCY`. | `resilience: TestBulkheadFailsFastWhenFull`, `TestRetryBudgetCapsRetriesAtRatio`, `TestBreakerOpensAndHalfOpens`, `TestLLMOutageDoesNotBlockOtherAdapters`; `telemetrylive: TestBulkheadFailsFastWhenBackendHangs`, `TestRetryIsBudgetedNotUnbounded`; `notifylog: TestWebhookPostsAndBreakerOpens` |
| Observer / Domain Events | `domain/event.go` (`StageCompleted`, `StageStopped`, `StateChanged`, `HumanDecision`, `ActionExecutedEvent`, `EventBus`); `app/events.go` publishes after commit and wires three subscribers: audit store, notifier (`ports.Notification`), metrics (`cha_domain_events_total`). Adapter `adapters/notify/log`, selected by `NOTIFY_ADAPTER` (`log`\|`none`), optional `NOTIFY_WEBHOOK_URL`. | `domain: TestEventBusFanOutAndPanicContainment`; `httpapi: TestDomainEventsReachSubscribers`; `notifylog: TestLogOnlyWritesStructuredLine`, `TestWebhookTimeout`, `TestWebhookSuccess` |

## Contract tests per port

One shared suite per port in `adapters/contract/contract.go`, run against every adapter in `adapters/contract/contract_test.go`.

| Port | Suite | Adapters |
|---|---|---|
| MetricsQuery, LogQuery, TraceQuery | `TestMetricsQueryContract`, `TestLogQueryContract`, `TestTraceQueryContract` | fixture, live Prometheus/Loki/Tempo against an `httptest` fake |
| ChangeEvents | `TestChangeEventsContract` | fixture (`fixture.Queries.Changes`) |
| Remediation | `TestRemediationContract` | sim, gitpr |
| Reasoning | `TestReasoningContract` | rules, llm (fake server and dead server), fault, replay |
| Notification | `TestNotificationContract` | notify/log, notify/log with webhook |
| Store | `TestStoreContract` | memstore; postgres when `TEST_DATABASE_URL` is set |

## Not in this change

- Chaos test (kill worker, Collector and LLM adapter mid-incident, no action lost or duplicated): #61.
