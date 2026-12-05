export type Status = "DETECTED" | "ATTRIBUTING" | "ATTRIBUTED" | "NEEDS_REVIEW" | "PLANNING" | "AWAITING_APPROVAL" | "EXECUTING" | "VERIFYING" | "RESOLVED" | "ESCALATED";
export type Severity = "SEV-1" | "SEV-2" | "SEV-3" | "UNATTRIBUTED";
export type Autonomy = "L0" | "L1" | "L2" | "L3";
export type EvidenceLabel = "implemented" | "simulated" | "measured" | "proposed";
export type Role = "viewer" | "operator" | "approver" | "admin";

export interface ExclusionResult { id: string; enabled: boolean; removed: number; error_rate_without_rule: number }
export interface LadderTier { tier: number; factor: number; long: string; short: string; long_burn: number | null; short_burn: number | null; firing: boolean; insufficient_data: boolean; action?: string; long_assumed?: boolean; short_assumed?: boolean }
export interface Indicator {
  service: string; measured_at: string; objective: number; window_start: string; window_end: string;
  raw_requests: number; raw_errors: number; raw_error_rate: number;
  exclusions: ExclusionResult[];
  user_visible: { requests: number; errors: number; error_rate: number };
  burn_rate: number; budget_consumed_fraction: number;
  flap?: { low: number; high: number; low_source: string; cycles: number; revert_intervals_s: number[]; interval_source: string; backoff_growing: boolean; controller?: string; contenders?: string[]; note: string };
  ladder: LadderTier[];
  ladder_assumption?: "strict" | "sustained" | "clean_prior"; ladder_assumption_note?: string;
  budget_period_minutes?: number; budget_total_minutes?: number; budget_consumed_minutes?: number;
  budget_remaining_fraction?: number; budget_remaining_minutes?: number;
  canary_health?: { requests: number; errors: number; error_rate: number };
  shed?: { requests: number; rejected: number; rate: number };
}
export interface Evidence { id: string; kind: "metric" | "log" | "trace" | "change"; ref: string; summary: string; label: EvidenceLabel }
export interface EvidenceGap { kind: string; detail: string; blocks_attribution: boolean }
export interface Attribution {
  history_rewritten?: boolean; missing_evidence?: EvidenceGap[];
  object_kind: string; object_name: string; field: string; previous_value: string; current_value: string;
  change_event: string; change_source: "git" | "gitops" | "k8s_audit" | "feature_flag" | "none"; author: string; changed_at: string;
  confidence: "high" | "medium" | "low" | "insufficient_evidence"; evidence: Evidence[];
  ruled_out: { candidate: string; reason: string }[]; narrative: string; admin_summary?: string; reasoning_adapter: "llm" | "rules" | "fault" | "replay";
  injection_flags: { source: string; excerpt: string }[];
  status: "proposed" | "confirmed" | "declined";
  // R10 additive, optional
  merged_by?: string; author_kind?: ActorKind; merger_kind?: ActorKind;
  ranked_candidates?: RankedCandidate[]; discriminator?: string;
  sources_searched?: { source: string; searched: boolean; found: number; summary: string }[];
  error_classes?: { service: string; reporter: string; response_flags: string; response_code: string; count: number; class: string; evidence_ids: string[] }[];
  upstream_dependency?: string; mesh_exonerated?: boolean; exonerated?: { candidate: string; reason: string }[];
  applied_correction?: AppliedCorrection;
}
export interface AppliedCorrection {
  source_incident: string; link: string; signature: string; decision: "declined" | "corrected"; effect: "lowered" | "raised";
  from_confidence: string; to_confidence: string; corrected_to?: string; actor: string; reason?: string; at: string;
}
export interface CalibrationBucket { confidence: string; count: number; confirmed: number; declined: number; corrected: number; accuracy: number; stated_probability: number }
export interface Calibration { count: number; brier_score: number | null; buckets: CalibrationBucket[]; note: string }
export interface PostIncidentReview {
  incident_id: string; complete: boolean; status: string; label: string; timezone: string;
  timeline: { at: string; type: string; actor: string; summary: string }[];
  detection: Record<string, unknown>; attribution: Record<string, unknown>; ruled_out: { candidate: string; reason: string }[];
  actions: { at: string; kind: string; target: string; outcome: string; approved_by?: string; executed_by: string }[];
  verification: Record<string, unknown>[]; budget: { consumed_fraction: number; remaining_fraction: number; basis: string };
  agent_errors: string[]; follow_ups: string[]; markdown: string; narrative?: string;
}
export type ActorKind = "human" | "bot" | "service_account" | "team" | "unverified" | "unknown";
export interface RankedCandidate {
  rank: number; candidate: string; change_event: string; change_source: string; mechanism?: string; score: number;
  verdict: "candidate" | "ruled_out"; reason?: string; author?: string; author_kind?: ActorKind;
  merged_by?: string; merger_kind?: ActorKind; changed_at: string;
}
export interface BlastRadius { affected_services: string[]; user_visible: boolean; internal_error_rate: number; user_visible_error_rate: number; retry_amplification: number; affected_pods?: string[];
  affected_routes?: string[]; user_visible_requests?: number; user_visible_errors?: number; retry_counters?: RetryCounters }
export interface Action {
  id: string; kind: "retry_backoff" | "refresh" | "circuit_break" | "fall_back" | "roll_back" | "quarantine" | "escalate" | "shed_load";
  target: string; idempotent: boolean; reversible: boolean; blast_radius: "low" | "medium" | "high"; requires_approval: boolean; hold_minutes?: number;
  state: "proposed" | "approved" | "queued" | "refused" | "executed" | "failed" | "compensated"; refusal?: { guard: string; reason: string };
}
export interface Plan { id: string; incident_id: string; actions: Action[]; status: "draft" | "awaiting_approval" | "approved" | "rejected" | "executed" | "escalated"; created_by: string; hold?: boolean }
export interface VerificationMeasure {
  evaluator: "observations" | "counters"; window_start: string; window_end: string; window: string; requests: number; errors: number;
  user_visible_error_rate: number; objective: number; allowed_error_rate: number; burn_rate: number; no_data: boolean; upstream_errors: number;
  breached_slis?: string[]; cause_evidence: string; symptom_evidence: string;
}
export interface Verification {
  cause_removed: boolean; symptom_resolved: boolean; at: string;
  source?: "measured" | "override"; overrides?: ("cause_removed" | "symptom_resolved")[]; measured?: VerificationMeasure;
  metastable?: boolean; held_plan_id?: string;
}
export interface HistoryEvent { id: string; entity_id: string; type: string; at: string; actor: string; instance_id: string; payload: Record<string, unknown> }
export interface Incident {
  id: string; scenario: string; service: string; summary: string; status: Status; processing_state: "idle" | "processing" | "failed";
  severity: Severity; autonomy: Autonomy; indicator: Indicator; attribution: Attribution | null; blast_radius: BlastRadius | null;
  plans: Plan[]; verification: Verification | null;
  slo_eval?: SLOEval;
  budget_consumed_fraction: number; created_at: string; updated_at: string;
  severity_reason?: string; recurrence_of?: string; review_question?: string;
  closure?: Closure; reopens?: Reopening[];
  observations_total?: number; deduplicated?: number; symptoms?: Symptom[];
}
export interface Symptom { service: string; kind: string; count: number; ids: string[]; primary: boolean }
export interface Closure { summary: string; closed_by: string; closed_at: string; duration_minutes: number; budget_consumed_fraction: number; budget_consumed_minutes: number; budget_remaining_fraction: number; budget_remaining_minutes: number }
export interface Reopening { at: string; by: string; reason: string; from: "RESOLVED" | "ESCALATED" }
export interface RetryCounters { attempts: number; retries: number; requests: number; amplification: number; failed_attempt_rate?: number }

export interface TierEval {
  tier: number; action: string; factor: number; long: string; short: string; long_burn: number | null; short_burn: number | null;
  long_events: number; short_events: number; state: "firing" | "ok" | "no_data" | "insufficient_data" | "insufficient_traffic"; firing: boolean;
}
export interface SLIEval { name: string; kind: "availability" | "route" | "merchant" | "latency"; key?: string; objective: number; events: number; errors: number; tiers: TierEval[] }
export interface SLOAlert { kind: "burn" | "latency" | "merchant" | "no_data" | "insufficient_traffic"; sli: string; key?: string; tier?: number; action: string; message: string }
export interface SLOEval {
  budgeting_method: "occurrences" | "timeslices"; objective: number; points: number; start: string; end: string;
  slis: SLIEval[]; alerts: SLOAlert[];
  gaps: { sli: string; start: string; end: string; points: number }[];
  resets: { series: string; at: string; before: number; after: number }[];
  evidence_gaps?: string[];
}
export interface Readyz { status: string; instance_id: string; dependencies: Record<string, "up" | "down" | "degraded"> }
export interface Control { kill_switch: boolean; default_autonomy: Autonomy }
export type Replayable<T> = T & { replayed?: boolean };
export type AgentTool = "query_indicator" | "list_changes" | "get_evidence" | "propose_plan" | "request_approval" | "execute_action" | "verify";
export type TrajectoryStatus = "ok" | "error" | "rejected" | "reserved";
export interface TrajectoryStep {
  id: number; incident_id: string; loop_id: string; seq: number; tool: AgentTool | string; args_hash: string;
  result_summary: string; tokens: number; latency_ms: number; guard: string; status: TrajectoryStatus; at: string;
}
export interface AgentRun {
  loop_id: string; outcome: "done" | "awaiting_approval" | "suggest_only" | "escalated" | "halted" | "nothing_to_do";
  reason: string; steps: number; tool_calls: number; tokens: number;
}
export interface AutonomyPatch { autonomy: Autonomy; reason: string }


export type ErrorCode = "VALIDATION_FAILED" | "NOT_FOUND" | "FORBIDDEN" | "APPROVAL_MISSING" | "INVALID_TRANSITION" | "RECENT_HUMAN_CHANGE" | "VERIFICATION_MISSING" | "IDEMPOTENCY_MISMATCH" | "DEPENDENCY_UNAVAILABLE";
export interface ErrorBody {
  error: ErrorCode | string; message: string; detail?: string; current_status?: string;
  fields?: Record<string, string> | string[]; required_role?: string; human?: string; changed_at?: string; manual_review?: boolean;
}

export interface SloTier { tier: number; long: string; short: string; factor: number; action: "page" | "ticket" }
export interface SloState {
  version: number; objective: number; window_days: number; updated_by?: string; updated_at?: string;
  burn_rate_ladder: SloTier[];
}
export interface SloPut { objective?: number; window_days?: number; ladder?: SloTier[] }
export type SagaStepName = "safety_chain" | "open_pr" | "approval" | "merge_pr" | "sync" | "verify";
export type SagaStepStatus = "pending" | "done" | "failed" | "held" | "compensated" | "compensation_failed";
export interface SagaStep { step: SagaStepName; status: SagaStepStatus; detail?: string; at: string }
export interface PullRequest {
  id: string; branch: string; path: string; field: string; from: string; to: string; diff: string;
  status: "open" | "merged" | "closed" | "noop"; base_sha?: string; merged_sha?: string;
}
export interface Saga {
  id: string; incident_id: string; status: "awaiting_approval" | "running" | "held" | "completed" | "compensated";
  outcome?: "completed" | "noop" | "conflict" | "regression" | "failed" | "rejected" | "aborted" | "refused";
  autonomy: Autonomy; object_kind: string; object_name: string; field: string; attributed_value: string; revert_to: string;
  steps: SagaStep[]; pr?: PullRequest; approval?: { approver: string; reason: string; at: string };
  conflict?: { field: string; base: string; ours: string; theirs: string };
  hold?: { guard: string; reason: string }; prediction?: string; regression?: string; notes?: string[];
  incident_status?: Status; created_at: string; updated_at: string;
}
export interface SagaReq { op: "open" | "approve" | "reject" | "advance" | "abort"; reason?: string }
export interface ServiceSLI {
  service: string; user_path: boolean; status: "ok" | "burning" | "page" | "no_data" | "internal_only";
  objective?: number; requests: number; errors: number; sli: number | null; error_rate: number | null;
  burn_rate: number | null; budget_remaining_fraction: number | null; note: string;
  source?: "edge" | "counter";
}
export interface ServiceSLIs { scenario: string; services: ServiceSLI[]; note: string }

export type HealthStatus = "up" | "down" | "unknown";
export interface HealthCheck { status: HealthStatus; latency_ms: number; detail: string }
export interface ServiceInfo { name: string; owner_team: string; edge_path: string }
export interface Health { status: "ok" | "degraded" | "down"; time: string; checks: Record<string, HealthCheck> }
