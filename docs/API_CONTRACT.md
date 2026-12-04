# API contract v1 (shared by services/core and apps/web)

Base URL: `http://localhost:8080` (nginx → api-1 :8001, api-2 :8002). JSON, snake_case. Times RFC3339 UTC; UI displays +06:00.
Role header (demo identity, statement §8): `X-Actor: <name>` + `X-Role: viewer|operator|approver|admin`.
Mutations require `Idempotency-Key` header (also accepted in body as `idempotency_key`).

## Error body (all non-2xx)
```json
{ "error": "APPROVAL_MISSING", "message": "human readable", "detail": "what caller can do", "current_status": "AWAITING_APPROVAL" }
```
Codes: `VALIDATION_FAILED`(400/422, `fields`), `NOT_FOUND`(404), `FORBIDDEN`(403, `required_role`), `APPROVAL_MISSING`(409), `INVALID_TRANSITION`(409), `RECENT_HUMAN_CHANGE`(409, `human`, `changed_at`), `VERIFICATION_MISSING`(409), `IDEMPOTENCY_MISMATCH`(422), `DEPENDENCY_UNAVAILABLE`(503, `manual_review: true`).
Replay of applied idempotent action → 200 with original body + `"replayed": true`.
Validation order: fields → id resolution → idempotency → role/approval → state.

## Types
```ts
type Status = "DETECTED"|"ATTRIBUTING"|"ATTRIBUTED"|"NEEDS_REVIEW"|"PLANNING"|"AWAITING_APPROVAL"|"EXECUTING"|"VERIFYING"|"RESOLVED"|"ESCALATED";
type Severity = "SEV-1"|"SEV-2"|"SEV-3"|"UNATTRIBUTED";
type Autonomy = "L0"|"L1"|"L2"|"L3";
type EvidenceLabel = "implemented"|"simulated"|"measured"|"proposed";

interface ExclusionResult { id: string; enabled: boolean; removed: number; error_rate_without_rule: number }
interface Indicator {
  service: string; measured_at: string; objective: number; window_start: string; window_end: string;
  raw_requests: number; raw_errors: number; raw_error_rate: number;
  exclusions: ExclusionResult[];
  user_visible: { requests: number; errors: number; error_rate: number };
  burn_rate: number; budget_consumed_fraction: number;
  ladder: { tier: number; factor: number; long: string; short: string; long_burn: number|null; short_burn: number|null; firing: boolean; insufficient_data: boolean;
    action?: string; long_assumed?: boolean; short_assumed?: boolean }[];
  ladder_assumption?: "strict"|"sustained"|"clean_prior"; ladder_assumption_note?: string;   // errata 5, config ladder.long_window_assumption
  budget_period_minutes?: number; budget_total_minutes?: number; budget_consumed_minutes?: number;      // total = period x (1 - objective)
  budget_remaining_fraction?: number; budget_remaining_minutes?: number;                              // rest of period assumed clean
}
interface Evidence { id: string; kind: "metric"|"log"|"trace"|"change"; ref: string; summary: string; label: EvidenceLabel }
interface Attribution {
  object_kind: string; object_name: string; field: string; previous_value: string; current_value: string;
  change_event: string; change_source: "git"|"gitops"|"k8s_audit"|"feature_flag"|"none"; author: string; changed_at: string;
  confidence: "high"|"medium"|"low"|"insufficient_evidence"; evidence: Evidence[];
  ruled_out: { candidate: string; reason: string }[]; narrative: string; reasoning_adapter: "llm"|"rules"|"fault"|"replay";
  injection_flags: { source: string; excerpt: string }[];
  status: "proposed"|"confirmed"|"declined";
  // R10, additive and optional:
  merged_by?: string; author_kind?: ActorKind; merger_kind?: ActorKind;   // author / merger / bot / service account kept separate
  ranked_candidates?: RankedCandidate[]; discriminator?: string;          // all contenders + what separates the winner
  sources_searched?: { source: string; searched: boolean; found: number; summary: string }[]; // git, gitops, k8s_audit, feature_flag
  error_classes?: { service: string; reporter: string; response_flags: string; response_code: string; count: number; class: string; evidence_ids: string[] }[]; // 5xx/429 by response_flags x reporter
  upstream_dependency?: string; mesh_exonerated?: boolean; exonerated?: { candidate: string; reason: string }[]; // cause outside the mesh (change_source "none")
}
type ActorKind = "human"|"bot"|"service_account"|"team"|"unverified"|"unknown";
interface RankedCandidate { rank: number; candidate: string; change_event: string; change_source: string; mechanism?: string; score: number;
  verdict: "candidate"|"ruled_out"; reason?: string; author?: string; author_kind?: ActorKind; merged_by?: string; merger_kind?: ActorKind; changed_at: string }
interface BlastRadius { affected_services: string[]; user_visible: boolean; internal_error_rate: number; user_visible_error_rate: number; retry_amplification: number; affected_pods?: string[];
  affected_routes?: string[]; user_visible_requests: number; user_visible_errors: number;
  retry_counters?: { attempts: number; retries: number; requests: number; amplification: number } }   // attempts = upstream_rq_total; amplification = attempts / requests (D: 1.08)
interface Action { id: string; kind: "retry_backoff"|"refresh"|"circuit_break"|"fall_back"|"roll_back"|"quarantine"|"escalate";
  target: string; idempotent: boolean; reversible: boolean; blast_radius: "low"|"medium"|"high"; requires_approval: boolean;
  state: "proposed"|"approved"|"refused"|"executed"|"failed"|"compensated"; refusal?: { guard: string; reason: string } }
interface Plan { id: string; incident_id: string; actions: Action[]; status: "draft"|"awaiting_approval"|"approved"|"rejected"|"executed"|"escalated"; created_by: string }
interface HistoryEvent { id: string; entity_id: string; type: string; at: string; actor: string; instance_id: string; payload: Record<string, unknown> }
interface Incident {
  id: string; scenario: string; service: string; summary: string; status: Status; processing_state: "idle"|"processing"|"failed";
  severity: Severity; autonomy: Autonomy; indicator: Indicator; attribution: Attribution|null; blast_radius: BlastRadius|null;
  plans: Plan[]; verification: Verification|null;
  slo_eval?: SLOEval;   // Part II scenarios I-R only (72h of 1-minute counters, R8)
  budget_consumed_fraction: number; created_at: string; updated_at: string;
  severity_reason?: string;   // SEV-1 cites the firing ladder tier
  recurrence_of?: string;     // earlier closed incident, same object+field within incidents.recurrence_window
  closure?: { summary: string; closed_by: string; closed_at: string; duration_minutes: number; budget_consumed_fraction: number;
    budget_consumed_minutes: number; budget_remaining_fraction: number; budget_remaining_minutes: number };
  reopens?: { at: string; by: string; reason: string; from: "RESOLVED"|"ESCALATED" }[];
}
interface TierEval { tier: number; action: string; factor: number; long: string; short: string; long_burn: number|null; short_burn: number|null;
  long_events: number; short_events: number; state: "firing"|"ok"|"no_data"|"insufficient_data"|"insufficient_traffic"; firing: boolean }
interface SLIEval { name: string; kind: "availability"|"route"|"merchant"|"latency"; key?: string; objective: number; events: number; errors: number; tiers: TierEval[] }
interface SLOAlert { kind: "burn"|"latency"|"merchant"|"no_data"|"insufficient_traffic"; sli: string; key?: string; tier?: number; action: string; message: string }
interface SLOEval {
  budgeting_method: "occurrences"|"timeslices"; objective: number; points: number; start: string; end: string;
  slis: SLIEval[]; alerts: SLOAlert[];
  gaps: { sli: string; start: string; end: string; points: number }[];          // scrape gaps; never interpolated
  resets: { series: string; at: string; before: number; after: number }[];      // counter resets, treated as restarts
  evidence_gaps?: string[];                                                      // missing traces/logs/changes/scrape gaps
}
```

## R14 correction reuse (additive)
`Attribution.applied_correction?: {source_incident, link, signature, decision:"declined"|"corrected", effect:"lowered"|"raised", from_confidence, to_confidence, corrected_to?, actor, reason?, at}`.
A later proposal whose mechanism signature (object_kind + field + failure_mode, not ids/names) matches the original of a stored correction has its confidence moved one step. Raising requires evidence and no injection flags; evidence, plans and safety checks are never changed.

## Endpoints
| Method | Path | Notes |
|---|---|---|
| GET | `/healthz`, `/readyz` | readyz: `{status, instance_id, dependencies:{postgres,llm,collector: "up"|"down"|"degraded"}}` |
| GET | `/services` | `[{name, owner_team, edge_path}]` |
| GET | `/slo` | live SLO (objective, window_days, ladder, `version`, `updated_by`; version 0 = config file) + exclusions |
| PUT | `/slo` | approver; `Idempotency-Key`; body `{objective?, window_days?, ladder?[{tier,long,short,factor,action}]}`; 400 `VALIDATION_FAILED` with `fields`; stores a new version in Postgres (`slo_settings`, migration 0007), recomputes every open incident's indicator/budget/ladder, history `slo_changed {old,new,actor}` on entity `slo`. `config/slo.yaml` mtime is polled every 5 s and applied the same way. |
| GET | `/observations?scenario=A` | Indicator for scenario window |
| GET | `/slo/export?format=openslo\|prometheus` | OpenSLO v1 YAML or Prometheus recording + multi-window alert rules from config (default `openslo`) |
| GET | `/slo/services?scenario=ID` | Per-service edge SLI, burn, budget remaining and `user_path`. Routes map to services via `slo.yaml` `service_slis.route_services`. Off-path services (`edge_path:false`) are `internal_only`: never charged to the user budget. A service with no edge data is `no_data`, never healthy (R6). Scenario variants `<id>-down` (100% 5xx) and `<id>-dark` (no data) demo a fully-down monitored service: the platform stays up (`/readyz` ready), `POST /scenarios/A-down/run` raises SEV-1 |
| POST | `/scenarios/{id}/run` | `A`-`H` (Part I) or `I`-`R` (Part II, `fixtures/advanced/`); Part II incidents carry `slo_eval`. `R` declares `"reasoning_adapter":"fault"` (honoured for fixture scenarios only): attribution replays the canned faulty model outputs, each rejected by its named guardrail and recorded in `/history` as `guardrail_rejected` `{guard, reason, layer, fault}`; the attribution falls back to rules. `POST /incidents/{id}/agent/run` on R makes the model repeat one plan: the repeat guard rejects (`repeated_output` trajectory steps), then the step budget stops the loop (`budget_exhausted` trajectory step, `agent_budget_exhausted` history, ESCALATED) |
| GET | `/incidents?status=&severity=&service=` | `Incident[]` (summary fields) |
| GET | `/incidents/{id}` | full `Incident` |
| POST | `/incidents/{id}/attribution` | `{decision:"confirm"|"decline"|"correct", correction?: Partial<Attribution>, reason}` |
| GET | `/calibration` | R14 `{count, brier_score|null, buckets:[{confidence,count,confirmed,declined,corrected,accuracy,stated_probability}], note}`; reviewed attributions only (confirmed=1, declined/corrected=0); also gauge `cha_attribution_calibration{bucket}` |
| GET | `/incidents/{id}/review[?format=markdown]` | R14 post-incident review `{complete,label,timezone:"+06:00",timeline,detection,attribution,ruled_out,actions,verification,budget,agent_errors,follow_ups,markdown,narrative?}`; deterministic; unresolved incidents are labelled `PARTIAL` |
| PATCH | `/incidents/{id}` | `{severity?, reason, status?:"NEEDS_REVIEW"}` |
| POST | `/incidents/{id}/plans` | builds plan from recovery ladder |
| POST | `/incidents/{id}/approvals` | `{plan_id, action_id?, decision:"approve"|"reject"|"escalate"|"edit", edits?, reason}` |
| POST | `/incidents/{id}/actions` | `{plan_id, action_id, idempotency_key}`. Validation order: schema, exists, idempotency, authorization, state/guards. With `EXECUTION_MODE=outbox` (default on Postgres) the guards are checked, then ONE transaction records the action as `queued` (incident `EXECUTING`), history `action_queued` and an `action.execute` outbox message; reply is **202 Accepted** with the incident (poll `GET /incidents/{id}` until the action is `executed`/`failed`/`refused` and the incident is `VERIFYING`/`ESCALATED`). The worker re-checks every guard and the kill switch, executes once via the Remediation port, then records `action_executed` (or `action_failed` + escalation, or `action_blocked` if a guard now refuses). Replaying the same `Idempotency-Key` returns 200 `replayed:true` with the stored response (queued snapshot, or the final result once done). A second key on a still-queued action is 409 INVALID_TRANSITION. `EXECUTION_MODE=inline` (default for `STORE=memory`, single process dev/tests) runs the action inside the request and returns 200 with the result |
| POST | `/incidents/{id}/verification` | `{notes?, cause_removed?, symptom_resolved?}`: the platform MEASURES both flags (post-action telemetry, R8 evaluator over `verification.window`); body flags are optional overrides, recorded with `source:"override"`. 409 unless VERIFYING. Cause removed + symptom persists (scenario M): stays VERIFYING, proposes a held `shed_load` plan (`hold:true`, approval required, reversible); closure stays 409 until `symptom_resolved` is measured true |
| POST | `/incidents/{id}/closure` | `{summary}` → 409 VERIFICATION_MISSING if none |
| PATCH | `/incidents/{id}/autonomy` | approver+; `{autonomy:"L0"|"L1"|"L2"|"L3", reason}`. 400 if above `agent.yaml autonomy.max` or the kill switch is engaged (only L0 allowed). History `autonomy_changed`. The agent can never call it |
| POST | `/incidents/{id}/agent/run` | operator+; runs one bounded agent loop. `Idempotency-Key` is the loop id (replay returns the stored outcome). Returns `{loop_id, outcome, reason, steps, tool_calls, tokens}`; 409 `INVALID_TRANSITION` if another loop owns the incident |
| GET | `/incidents/{id}/trajectory` | `TrajectoryStep[]`: every loop step `{id, incident_id, loop_id, seq, tool, args_hash, result_summary, tokens, latency_ms, guard, status(ok|error|rejected|reserved), at}`. `reserved` rows are `max_actions_per_hour` slots |
| POST | `/incidents/{id}/reopen` | `{reason}` (required), role operator+; only from RESOLVED/ESCALATED else 409 INVALID_TRANSITION; idempotent (same key replays); returns to ATTRIBUTING, original closure preserved, history `incident_reopened` |
| POST | `/incidents/{id}/takeover` | human takes over; autonomy → L0 for this incident. The agent then cannot execute (loop halts, `Execute` refuses it); humans still can with approval |
| POST | `/control/kill-switch` | `{engaged: bool, reason}` → all incidents L0 in one step |
| GET | `/control` | `{kill_switch, default_autonomy}` |
| GET | `/revisions?path=` | config revisions |
| GET | `/history/{entity_id}` | `HistoryEvent[]` |
| POST | `/scenarios/{id}/run` | dev/demo: ingest scenario fixture → creates incident |

## Agent loop (R15/R16, #51)

Typed tools, strict-schema args (unknown fields, wrong types, unknown tools are rejected and recorded, never run): `query_indicator`, `list_changes{limit?}`, `get_evidence{id?}`, `propose_plan`, `request_approval{plan_id,action_id,reason?}`, `execute_action{plan_id,action_id}`, `verify{cause_removed,symptom_resolved,notes?}`. With the rules/fault adapter (or an unavailable model) a deterministic policy picks the tools.

Budgets from `agent.yaml` (0 = none allowed): `max_tool_calls`, `max_tokens`, `max_wall_clock_seconds`, `max_agent_steps` per loop; `max_actions_per_hour` per incident and platform-wide. Exhaustion writes history `agent_budget_exhausted {kind, limit, used, loop_id}` and escalates the incident (`incident_escalated`). Kill switch or L0 halts the loop (`agent_halted`). Each loop ends with an `agent_run` event.

Autonomy: L0 observe, L1 suggest (loop plans, never executes), L2 act with named human approval, L3 auto-executes only actions that are low blast radius, reversible and idempotent and pass the whole safety chain; all other actions wait for approval (`l3_scope`). Metrics: `cha_agent_steps_total{tool,outcome}`, `cha_agent_budget_exhausted_total{kind}`, stage spans `pipeline.agent_<tool>`. History types added: `agent_budget_exhausted`, `agent_halted`, `agent_run`, `autonomy_changed`.

## Ladder assumption, budget remaining, recurrence (#50)

- Burn ladder: a tier fires only when long AND short burn reach the factor. For windows longer than the data (errata 5) the assumption in `config/slo.yaml` `ladder.long_window_assumption` applies: `sustained` (default; observed rate held for the window, tiers marked `long_assumed`), `clean_prior` (unobserved part clean at observed rate; A 1h burn 11.8x, no page), `strict` (`insufficient_data`). It is echoed in `indicator.ladder_assumption(_note)`.
- Severity: SEV-1 only when a `page` tier fires on both windows (`severity_reason` names it). Subset (canary/pod/route) with no page tier is SEV-2.
- Budget: `budget_total_minutes = period x (1 - objective)` (99.9%/30d = 43.2). `budget_remaining_*` assume the rest of the period was clean. Closure records consumption by incident duration (`max(window, onset to close)` x burn / period) in `closure` and the `incident_resolved` event.
- Recurrence: when attribution names the same object kind/name/field as a RESOLVED incident closed within `incidents.recurrence_window` (default 24h), the new incident gets `recurrence_of` and a `recurrence_linked` event. Reopens of the same incident are never recurrences.

## Measured verification (R12, additive)

```ts
interface Verification {
  cause_removed: boolean; symptom_resolved: boolean; at: string;
  source?: "measured" | "override"; overrides?: ("cause_removed"|"symptom_resolved")[];
  measured?: { evaluator: "observations"|"counters"; window_start: string; window_end: string; window: string;
    requests: number; errors: number; user_visible_error_rate: number; objective: number; allowed_error_rate: number;
    burn_rate: number; no_data: boolean; upstream_errors: number; breached_slis?: string[];
    cause_evidence: string; symptom_evidence: string };
  metastable?: boolean; held_plan_id?: string;
}
```
`Plan.hold?: boolean` and `Action.hold_minutes?: number` mark the held load-shedding step; `Action.kind` gains `shed_load`.
Approvals and actions on a hold plan work while the incident stays VERIFYING. An empty verification window leaves the
incident VERIFYING with `measured.no_data:true` and no plan. Window, hold, tolerated upstream errors and the simulator
baseline come from `config/slo.yaml` `verification:`.

## Live SLO, errata 9/10, review question (#84)

- `indicator.canary_health {requests,errors,error_rate}` and `indicator.shed {requests,rejected,rate}` are reported beside the edge SLI (errata 9); the SLI itself still applies the configured exclusions.
- Change evidence summaries carry `committed`, `merged` and `synced` times separately (errata 10); a time absent from the fixture is shown as `not recorded`, never assumed equal to the commit time.
- A NEEDS_REVIEW incident carries `review_question`: one question naming the latest change, e.g. `Was CFG-014's maxConnections 200 -> 20 intentional?`. Changes attribution ruled out are skipped; if none remain it asks e.g. `No recorded change explains no_healthy_upstream: which deploy, node or dependency incident should be checked first?`.

## Git remediation Saga (R11, #62, additive)
`REMEDIATION_ADAPTER=sim|gitpr` (default `sim`), `GITOPS_REPO_DIR` (local bare repo, default `data/gitops.git`). Sync windows,
verification window and the controller interval live in `config/saga.yaml`. Without `gitpr` the saga endpoints answer 400
`VALIDATION_FAILED` (`fields.remediation_adapter`); `/actions` roll_back works with either adapter (gitpr lands it as a merged PR).

`POST /incidents/{id}/remediation/git` body `{ "op": "open|approve|reject|advance|abort", "reason"?: string }`, `Idempotency-Key` required.
`open` (operator+, 201) runs the safety chain and opens a field-level revert PR: the incident goes AWAITING_APPROVAL and the saga
`awaiting_approval` (autonomy L1: a human approves every Git remediation). `approve`/`reject` need `approver` (reason required, never an
agent). `advance` (operator+) without approval is 409 `APPROVAL_MISSING`; with it, merges, syncs and verifies (incident VERIFYING when
`completed`). `abort` (operator+) compensates. A closed deny sync window holds the sync step (200, `status:"held"`, `hold.guard:"sync_window"`,
PR already merged); `advance` again after the window closes. Any failure, conflict or regression compensates executed steps in reverse
(close PR / delete branch, field-level unmerge, restore cluster state) and escalates (`outcome` says why); all of these are 200.

`GET /incidents/{id}/saga` returns the latest saga (404 when none):
```ts
interface Saga {
  id: string; incident_id: string; status: "awaiting_approval"|"running"|"held"|"completed"|"compensated";
  outcome?: "completed"|"noop"|"conflict"|"regression"|"failed"|"rejected"|"aborted"|"refused";
  autonomy: Autonomy; object_kind: string; object_name: string; field: string; attributed_value: string; revert_to: string;
  steps: { step: "safety_chain"|"open_pr"|"approval"|"merge_pr"|"sync"|"verify";
           status: "pending"|"done"|"failed"|"held"|"compensated"|"compensation_failed"; detail?: string; at: string }[];
  pr?: { id: string; branch: string; path: string; field: string; from: string; to: string; diff: string;
         status: "open"|"merged"|"closed"|"noop"; base_sha?: string; merged_sha?: string };
  approval?: { approver: string; reason: string; at: string };
  conflict?: { field: string; base: string; ours: string; theirs: string };  // field changed again after the attributed commit
  hold?: { guard: string; reason: string }; prediction?: string; regression?: string; notes?: string[];
  incident_status?: Status; created_at: string; updated_at: string;
}
```
History gains `saga_step {saga_id, step, status, detail, idempotency_key}` (one per step transition, compensations included) and
`saga_state` (full snapshot, the persisted source of `GET .../saga`). Revert conflict: the value written by the attributed commit
(`base`), at head now (`ours`) and wanted (`theirs`) are compared per field; head==base reverts, head==theirs is a `noop`, otherwise
`conflict` escalates with the three values. Edits to other fields survive. If the controller interval exceeds the verification window
(Flux-style), `prediction` says so and verification covers the full interval; a symptom return inside it is a `regression`.
