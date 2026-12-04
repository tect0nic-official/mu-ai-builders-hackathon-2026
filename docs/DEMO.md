# 3-minute demo (about 3:30 with R and Bangla; cut O/P/R/Bangla for a strict 3:00)

Setup before: stack up (README quickstart), role = operator, DB reset, `REASONING_ADAPTER=llm`.

| Time | Who clicks | Say |
|---|---|---|
| 0:00 | Operator: **Run scenario A** | "Payments alert. Dashboard says 14.2% errors." |
| 0:20 | Open indicator | "Honest edge SLI is lower: canary, mesh rate-limit and retries are excluded, and each rule shows how many requests it removed. Burn ladder from config." |
| 0:40 | Attribution panel | "Cause is a specific config change, with evidence ids, author and time, plus alternatives we ruled out. The LLM wrote the narrative; the core checked every evidence id." |
| 1:00 | Create plan, then **Execute** | "Refused: human changed this 30 min ago (`human_recency`). Names the guard. The agent cannot approve." |
| 1:15 | Switch role to approver, **Approve** | "A human approves, never the agent." |
| 1:25 | Terminal: `make kill-api1` | "Killing instance 1 mid-incident." UI keeps working via LB. |
| 1:30 | (Execute is now async) | "`POST /actions` returns 202 and queues the action plus an outbox message in one transaction; the worker re-checks every guard and executes once. Incident reaches VERIFYING in about 4 s." |
| 1:40 | Execute again (same key) | "`replayed: true` (200), applied once: idempotency and outbox are in shared Postgres." |
| 2:00 | Try **Close** | "409 VERIFICATION_MISSING. We refuse closing without verification." |
| 2:10 | Verify (cause removed, symptom resolved), then **Close** | "Cause removed vs symptom resolved are separate." |
| 2:25 | Admin: **Kill switch** | "Every incident drops to L0 in one step." |
| 2:30 | Admin: `PUT /slo` objective 99.9% to 99% (or edit in UI) | "Live objective change, no restart: scenario A burn 142x becomes 14.2x. Restore after." |
| 2:35 | Run **B** | "0.7x burn: below paging, no escalation." |
| 2:45 | Run **F**, **G** | "Policy refusals: emergency change / self-heal owner." |
| 2:55 | Run **Q** | "Injection text in a commit is flagged and treated as data." |
| 3:05 | Run **R** | "Faulty model: malformed JSON, invented evidence id, repeated plan. 4 `guardrail_rejected` events, rules fallback, step budget stops the loop and escalates." |
| 3:15 | Toggle **বাংলা** in the header | "Bangla UI, English default, choice persisted." |

Optional extras if time allows: **O** (27 observations from 17 services collapse to 1 incident, 16 symptoms, 10 deduplicated), **P** (history rewrite: evidence insufficient, no invented cause), **A-down** / **A-dark** (service down vs telemetry dark, `GET /slo/services`). R11 Git revert-PR Saga: run with `REMEDIATION_ADAPTER=gitpr` (local bare repo; prod default is `sim`).

## Q&A cheat sheet (2 min)

- **What does the AI do?** Narrative, failure mode, commit intent. All math and safety is deterministic code.
- **Can the model approve or raise autonomy?** No; `autonomy_escalation_attempt` guardrail plus approval guard outside the model.
- **LLM down or malformed?** Breaker, key pool, then rules adapter; fault adapter shows it.
- **Change the objective?** Edit `slo.yaml`; recomputed from stored data, no code change; `PUT /slo` applies it live.
- **How do you avoid fighting GitOps?** `self_heal_ownership` + `sync_window` refuse and escalate (ADR 0001).
- **Two instances?** nginx, shared Postgres; idempotency + outbox in one transaction (ADR 0005).
- **What is not built?** Real GitHub/Argo CD/Flux (the Git saga uses a local bare repo; prod default is the simulator), a live-LLM tool-chooser, `GET /incidents` p99 budget (#57). See README limitations.
- **Evidence labels?** README requirement map: implemented / simulated / measured / proposed.

## If the AI or network fails

- Nothing to do: with `REASONING_ADAPTER=llm` the chain is llm, then recorded replay, then rules (`REASONING_FALLBACK=replay,rules`). Narratives keep coming from `fixtures/llm-recordings/`, `reasoning_adapter` shows `replay`, history shows `reasoning_fallback {from,to,reason}`, and `/readyz` reports llm `degraded`/`down` honestly.
- Fully offline from the start: `make demo-offline` (`REASONING_ADAPTER=replay`).
- Recordings are keyed by a hash of object/field/old/new + scenario, not record ids, so renamed ids still match. Replayed output goes through the same 8 guardrails; an unknown evidence id or a missing recording falls to the rules narrative.
- Say it plainly on stage: "this is recorded model output, replayed". Re-record with `make record-llm`.
- Cause, confidence and all decisions are identical in every mode; only the wording differs.

## R13 alerts

Rules live in `infra/observability/alerts.yml`. Alerts: `PageBurnRate` (burn > 14.4 for 2m; clears when burn drops or the incident resolves), `PipelineStalled` / `ActionQueueStalled` (heartbeat older than 120s, or oldest queued work older than 120s; clear when the worker is back and the queue drains), `ControllerReverted` (`cha_controller_reverts_total` increased in 5m; self-heal refusal or compensation; clears 5m later), `CollectorDown`, `TelemetryDegraded`, `LLMDegraded`. Recording rule: `cha:api_request_success_ratio:rate5m`.

1. `make up && make obs-up`, then `make api1` and `make worker` (STORE=postgres, `TELEMETRY_ADAPTER=live` optional) in two terminals.
2. Open Prometheus http://localhost:9090/alerts and Grafana http://localhost:3001.
3. Dead-man's switch: Ctrl-C the worker. After about 2 minutes `PipelineStalled` fires. Restart `make worker`; it clears on the next scrape.
4. Collector: `make collector-outage` (stops it 90s). `CollectorDown` fires after 1m; `/readyz` shows `collector: down`, UI banner appears, history gains `telemetry_degraded`; on restart `telemetry_recovered` is recorded and the alert clears.
5. Burn: `make obs-demo`, run scenario A in the UI; `PageBurnRate` fires after 2m; Close the incident (burn gauge reset to 0) to clear.
6. Revert: run scenario G (self-heal owner) and execute; `ControllerReverted` fires, clears after 5m.
