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
  ladder: { tier: number; factor: number; long: string; short: string; long_burn: number|null; short_burn: number|null; firing: boolean; insufficient_data: boolean }[];
}
interface Evidence { id: string; kind: "metric"|"log"|"trace"|"change"; ref: string; summary: string; label: EvidenceLabel }
interface Attribution {
  object_kind: string; object_name: string; field: string; previous_value: string; current_value: string;
  change_event: string; change_source: "git"|"gitops"|"k8s_audit"|"feature_flag"|"none"; author: string; changed_at: string;
  confidence: "high"|"medium"|"low"|"insufficient_evidence"; evidence: Evidence[];
  ruled_out: { candidate: string; reason: string }[]; narrative: string; reasoning_adapter: "llm"|"rules"|"fault";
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
interface BlastRadius { affected_services: string[]; user_visible: boolean; internal_error_rate: number; user_visible_error_rate: number; retry_amplification: number; affected_pods?: string[] }
interface Action { id: string; kind: "retry_backoff"|"refresh"|"circuit_break"|"fall_back"|"roll_back"|"quarantine"|"escalate";
  target: string; idempotent: boolean; reversible: boolean; blast_radius: "low"|"medium"|"high"; requires_approval: boolean;
  state: "proposed"|"approved"|"refused"|"executed"|"failed"|"compensated"; refusal?: { guard: string; reason: string } }
interface Plan { id: string; incident_id: string; actions: Action[]; status: "draft"|"awaiting_approval"|"approved"|"rejected"|"executed"|"escalated"; created_by: string }
interface HistoryEvent { id: string; entity_id: string; type: string; at: string; actor: string; instance_id: string; payload: Record<string, unknown> }
interface Incident {
  id: string; scenario: string; service: string; summary: string; status: Status; processing_state: "idle"|"processing"|"failed";
  severity: Severity; autonomy: Autonomy; indicator: Indicator; attribution: Attribution|null; blast_radius: BlastRadius|null;
  plans: Plan[]; verification: { cause_removed: boolean; symptom_resolved: boolean; at: string }|null;
  slo_eval?: SLOEval;   // Part II scenarios I-Q only (72h of 1-minute counters, R8)
  budget_consumed_fraction: number; created_at: string; updated_at: string;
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

## Endpoints
| Method | Path | Notes |
|---|---|---|
| GET | `/healthz`, `/readyz` | readyz: `{status, instance_id, dependencies:{postgres,llm,collector: "up"|"down"|"degraded"}}` |
| GET | `/services` | `[{name, owner_team, edge_path}]` |
| GET | `/slo` | config SLOs + exclusions + ladder |
| GET | `/observations?scenario=A` | Indicator for scenario window |
| GET | `/slo/export?format=openslo\|prometheus` | OpenSLO v1 YAML or Prometheus recording + multi-window alert rules from config (default `openslo`) |
| POST | `/scenarios/{id}/run` | `A`-`H` (Part I) or `I`-`Q` (Part II, `fixtures/advanced/`); Part II incidents carry `slo_eval` |
| GET | `/incidents?status=&severity=&service=` | `Incident[]` (summary fields) |
| GET | `/incidents/{id}` | full `Incident` |
| POST | `/incidents/{id}/attribution` | `{decision:"confirm"|"decline"|"correct", correction?: Partial<Attribution>, reason}` |
| PATCH | `/incidents/{id}` | `{severity?, reason, status?:"NEEDS_REVIEW"}` |
| POST | `/incidents/{id}/plans` | builds plan from recovery ladder |
| POST | `/incidents/{id}/approvals` | `{plan_id, action_id?, decision:"approve"|"reject"|"escalate"|"edit", edits?, reason}` |
| POST | `/incidents/{id}/actions` | `{plan_id, action_id, idempotency_key}` |
| POST | `/incidents/{id}/verification` | `{cause_removed, symptom_resolved, notes}` |
| POST | `/incidents/{id}/closure` | `{summary}` → 409 VERIFICATION_MISSING if none |
| PATCH | `/incidents/{id}/autonomy` | approver+; `{autonomy:"L0"|"L1"|"L2"|"L3", reason}`. 400 if above `agent.yaml autonomy.max` or the kill switch is engaged (only L0 allowed). History `autonomy_changed`. The agent can never call it |
| POST | `/incidents/{id}/agent/run` | operator+; runs one bounded agent loop. `Idempotency-Key` is the loop id (replay returns the stored outcome). Returns `{loop_id, outcome, reason, steps, tool_calls, tokens}`; 409 `INVALID_TRANSITION` if another loop owns the incident |
| GET | `/incidents/{id}/trajectory` | `TrajectoryStep[]`: every loop step `{id, incident_id, loop_id, seq, tool, args_hash, result_summary, tokens, latency_ms, guard, status(ok|error|rejected|reserved), at}`. `reserved` rows are `max_actions_per_hour` slots |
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
