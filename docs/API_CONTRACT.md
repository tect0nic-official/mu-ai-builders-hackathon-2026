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
interface BlastRadius { affected_services: string[]; user_visible: boolean; internal_error_rate: number; user_visible_error_rate: number; retry_amplification: number; affected_pods?: string[] }
interface Action { id: string; kind: "retry_backoff"|"refresh"|"circuit_break"|"fall_back"|"roll_back"|"quarantine"|"escalate";
  target: string; idempotent: boolean; reversible: boolean; blast_radius: "low"|"medium"|"high"; requires_approval: boolean;
  state: "proposed"|"approved"|"refused"|"executed"|"failed"|"compensated"; refusal?: { guard: string; reason: string } }
interface Plan { id: string; incident_id: string; actions: Action[]; status: "draft"|"awaiting_approval"|"approved"|"rejected"|"executed"|"escalated"; created_by: string }
interface HistoryEvent { id: string; entity_id: string; type: string; at: string; actor: string; instance_id: string; payload: Record<string, unknown> }
interface Incident {
  id: string; scenario: string; service: string; summary: string; status: Status; processing_state: "idle"|"processing"|"failed";
  severity: Severity; autonomy: Autonomy; indicator: Indicator; attribution: Attribution|null; blast_radius: BlastRadius|null;
  plans: Plan[]; verification: Verification|null;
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

## R14 correction reuse (additive)
`Attribution.applied_correction?: {source_incident, link, signature, decision:"declined"|"corrected", effect:"lowered"|"raised", from_confidence, to_confidence, corrected_to?, actor, reason?, at}`.
A later proposal whose mechanism signature (object_kind + field + failure_mode, not ids/names) matches the original of a stored correction has its confidence moved one step. Raising requires evidence and no injection flags; evidence, plans and safety checks are never changed.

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
| GET | `/calibration` | R14 `{count, brier_score|null, buckets:[{confidence,count,confirmed,declined,corrected,accuracy,stated_probability}], note}`; reviewed attributions only (confirmed=1, declined/corrected=0); also gauge `cha_attribution_calibration{bucket}` |
| GET | `/incidents/{id}/review[?format=markdown]` | R14 post-incident review `{complete,label,timezone:"+06:00",timeline,detection,attribution,ruled_out,actions,verification,budget,agent_errors,follow_ups,markdown,narrative?}`; deterministic; unresolved incidents are labelled `PARTIAL` |
| PATCH | `/incidents/{id}` | `{severity?, reason, status?:"NEEDS_REVIEW"}` |
| POST | `/incidents/{id}/plans` | builds plan from recovery ladder |
| POST | `/incidents/{id}/approvals` | `{plan_id, action_id?, decision:"approve"|"reject"|"escalate"|"edit", edits?, reason}` |
| POST | `/incidents/{id}/actions` | `{plan_id, action_id, idempotency_key}` |
| POST | `/incidents/{id}/verification` | `{notes?, cause_removed?, symptom_resolved?}`: the platform MEASURES both flags (post-action telemetry, R8 evaluator over `verification.window`); body flags are optional overrides, recorded with `source:"override"`. 409 unless VERIFYING. Cause removed + symptom persists (scenario M): stays VERIFYING, proposes a held `shed_load` plan (`hold:true`, approval required, reversible); closure stays 409 until `symptom_resolved` is measured true |
| POST | `/incidents/{id}/closure` | `{summary}` → 409 VERIFICATION_MISSING if none |
| POST | `/incidents/{id}/takeover` | human takes over; autonomy → L0 for this incident |
| POST | `/control/kill-switch` | `{engaged: bool, reason}` → all incidents L0 in one step |
| GET | `/control` | `{kill_switch, default_autonomy}` |
| GET | `/revisions?path=` | config revisions |
| GET | `/history/{entity_id}` | `HistoryEvent[]` |
| POST | `/scenarios/{id}/run` | dev/demo: ingest scenario fixture → creates incident |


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
