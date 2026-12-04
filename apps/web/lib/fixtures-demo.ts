import type { HistoryEvent, Incident, ServiceSLIs, SloState } from "./types";

export const DEMO_INCIDENT: Incident = {
  id: "inc-demo-1", scenario: "A", service: "payments-api",
  summary: "payments-api: 14.20% user-visible errors (raw 14.20%), burn 142.0x, scenario A",
  status: "AWAITING_APPROVAL", processing_state: "idle", severity: "SEV-1", autonomy: "L1",
  indicator: {
    service: "payments-api", measured_at: "gateway-edge", objective: 0.999,
    window_start: "2026-12-02T20:00:00Z", window_end: "2026-12-02T20:05:00Z",
    raw_requests: 30000, raw_errors: 4260, raw_error_rate: 0.142,
    exclusions: [
      { id: "canary-route", enabled: true, removed: 0, error_rate_without_rule: 0.142 },
      { id: "mesh-local-rate-limit", enabled: true, removed: 0, error_rate_without_rule: 0.142 },
      { id: "retried-attempt", enabled: true, removed: 0, error_rate_without_rule: 0.142 },
    ],
    user_visible: { requests: 30000, errors: 4260, error_rate: 0.142 },
    burn_rate: 142, budget_consumed_fraction: 0.0164,
    ladder: [
      { tier: 1, factor: 14.4, long: "1h", short: "5m", long_burn: 142, short_burn: 142, firing: true, insufficient_data: false },
      { tier: 2, factor: 6, long: "6h", short: "30m", long_burn: 142, short_burn: 142, firing: true, insufficient_data: false },
    ],
  },
  attribution: {
    object_kind: "DestinationRule", object_name: "ledger-service", field: "trafficPolicy.connectionPool.tcp.maxConnections",
    previous_value: "200", current_value: "20",
    change_event: "a41f9c2", change_source: "git", author: "farhana.akter@kolapata.example", changed_at: "2026-12-02T19:55:00Z",
    confidence: "high",
    evidence: [
      { id: "CFG-014", kind: "change", ref: "infra/mesh/destinationrules/ledger-service.yaml@a41f9c2", summary: "DestinationRule/ledger-service maxConnections 200 -> 20 (commit a41f9c2, synced 19:56:00Z)", label: "measured" },
      { id: "MET-A3", kind: "metric", ref: "envoy_cluster_upstream_cx_overflow", summary: "upstream_cx_overflow 4688 on outbound|8080||ledger-service (distinguishing metric)", label: "measured" },
      { id: "MET-A4", kind: "metric", ref: "envoy_cluster_upstream_rq_pending_overflow", summary: "upstream_rq_pending_overflow 4260 (leading indicator)", label: "measured" },
      { id: "LOG-A1", kind: "log", ref: "LOG-A1", summary: "payments-api flags=UO: reset reason: overflow (demo data, simulated)", label: "simulated" },
    ],
    ruled_out: [{ candidate: "CFG-009 DestinationRule/ledger-service maxConnections", reason: "raises the limit 100 -> 200; a higher limit cannot cause overflow" }],
    narrative: "Reducing maxConnections from 200 to 20 caused connection pool exhaustion (UO flags, upstream_cx_overflow). Demo fallback data: API unreachable.",
    reasoning_adapter: "rules", injection_flags: [], status: "proposed",
  },
  blast_radius: { affected_services: ["payments-api", "ledger-service"], user_visible: true, internal_error_rate: 0.142, user_visible_error_rate: 0.142, retry_amplification: 1, affected_pods: [] },
  plans: [{
    id: "plan-demo-1", incident_id: "inc-demo-1", status: "awaiting_approval", created_by: "system",
    actions: [
      { id: "act-1", kind: "roll_back", target: "DestinationRule/ledger-service (revert a41f9c2)", idempotent: true, reversible: true, blast_radius: "low", requires_approval: true, state: "proposed" },
      { id: "act-2", kind: "quarantine", target: "ledger-service", idempotent: false, reversible: false, blast_radius: "high", requires_approval: true, state: "refused", refusal: { guard: "autonomy_level", reason: "quarantine exceeds autonomy L1; roll_back is the least invasive sufficient rung" } },
    ],
  }],
  verification: null, budget_consumed_fraction: 0.0164,
  created_at: "2026-12-02T20:05:00Z", updated_at: "2026-12-02T20:06:00Z",
};

export const DEMO_HISTORY: HistoryEvent[] = [
  { id: "h1", entity_id: "inc-demo-1", type: "incident.detected", at: "2026-12-02T20:05:00Z", actor: "system", instance_id: "api-1", payload: {} },
  { id: "h2", entity_id: "inc-demo-1", type: "plan.created", at: "2026-12-02T20:06:00Z", actor: "system", instance_id: "api-2", payload: { plan_id: "plan-demo-1" } },
];

export const DEMO_SLO: SloState = {
  version: 0, objective: 0.999, window_days: 30,
  burn_rate_ladder: [{ tier: 1, factor: 14.4, long: "1h", short: "5m", action: "page" }, { tier: 2, factor: 6, long: "6h", short: "30m", action: "ticket" }],
};

export const DEMO_SERVICES: ServiceSLIs = {
  scenario: "A", note: "demo data",
  services: [
    { service: "payments-api", user_path: true, status: "page", objective: 0.999, requests: 30000, errors: 4260, sli: 0.858, error_rate: 0.142, burn_rate: 142, budget_remaining_fraction: 0.984, note: "measured at the edge from user-visible requests" },
    { service: "ledger-service", user_path: true, status: "no_data", requests: 0, errors: 0, sli: null, error_rate: null, burn_rate: null, budget_remaining_fraction: null, note: "no data is not healthy: no edge observations for this service in the window, so nothing can be claimed about it" },
    { service: "kyc-service", user_path: true, status: "no_data", requests: 0, errors: 0, sli: null, error_rate: null, burn_rate: null, budget_remaining_fraction: null, note: "no data is not healthy: no edge observations for this service in the window, so nothing can be claimed about it" },
    { service: "fx-rates-service", user_path: true, status: "no_data", requests: 0, errors: 0, sli: null, error_rate: null, burn_rate: null, budget_remaining_fraction: null, note: "no data is not healthy: no edge observations for this service in the window, so nothing can be claimed about it" },
    { service: "gateway-edge", user_path: true, status: "no_data", requests: 0, errors: 0, sli: null, error_rate: null, burn_rate: null, budget_remaining_fraction: null, note: "no data is not healthy: no edge observations for this service in the window, so nothing can be claimed about it" },
    { service: "fx-rates-cache", user_path: false, status: "internal_only", requests: 0, errors: 0, sli: null, error_rate: null, burn_rate: null, budget_remaining_fraction: null, note: "off the user path: internal metrics only, never charged to the user error budget" },
    { service: "settlement-service", user_path: false, status: "internal_only", requests: 0, errors: 0, sli: null, error_rate: null, burn_rate: null, budget_remaining_fraction: null, note: "off the user path: internal metrics only, never charged to the user error budget" },
    { service: "notification-service", user_path: false, status: "internal_only", requests: 0, errors: 0, sli: null, error_rate: null, burn_rate: null, budget_remaining_fraction: null, note: "off the user path: internal metrics only, never charged to the user error budget" },
  ],
};
