import type { SloPut, SloState, AgentRun, Calibration, Control, PostIncidentReview, TrajectoryStep, ErrorBody, HistoryEvent, Health, Incident, Readyz, Replayable, Role, ServiceSLIs, ServiceInfo } from "./types";

const CONFIGURED_API = process.env.NEXT_PUBLIC_API_URL;
// Same-origin /api in the browser (works over http and https via Cloudflare, no CORS/mixed-content);
// an explicit NEXT_PUBLIC_API_URL still wins; SSR never fetches data so the last fallback is unused.
export const BASE_URL =
  CONFIGURED_API && CONFIGURED_API.trim() !== ""
    ? CONFIGURED_API
    : typeof window !== "undefined"
      ? window.location.origin + "/api"
      : "http://localhost:8080";
export const ROLES: Role[] = ["viewer", "operator", "approver", "admin"];
const ROLE_KEY = "mu.role";
const ACTOR_KEY = "mu.actor";

export function getRole(): Role {
  if (typeof window === "undefined") return "approver";
  const r = window.localStorage.getItem(ROLE_KEY) as Role | null;
  return r && ROLES.includes(r) ? r : "approver";
}
export function setRole(r: Role) { window.localStorage.setItem(ROLE_KEY, r); }
export function getActor(): string {
  if (typeof window === "undefined") return "Rahim";
  return window.localStorage.getItem(ACTOR_KEY) ?? "Rahim";
}
export function setActor(a: string) { window.localStorage.setItem(ACTOR_KEY, a); }

export class ApiError extends Error {
  constructor(public status: number, public body: ErrorBody) {
    super(body.message);
  }
  get code() { return this.body.error; }
}

const REMEDY: Record<string, string> = {
  APPROVAL_MISSING: "An approver must approve the plan/action before it can run. Ask an approver (switch role) to approve.",
  INVALID_TRANSITION: "The incident is not in a state that allows this step. Check the lifecycle stepper and do the prior step first.",
  RECENT_HUMAN_CHANGE: "A human changed this recently; the automation refused to overwrite it. Review their change, then decide manually.",
  VERIFICATION_MISSING: "Record verification (cause removed AND symptom resolved) before closing.",
  IDEMPOTENCY_MISMATCH: "Same idempotency key was used with a different body. Reload and retry.",
  FORBIDDEN: "Your role cannot do this. Switch role in the header (needs operator/approver as required).",
  VALIDATION_FAILED: "A field is missing or invalid. Fix the listed fields and resubmit.",
  DEPENDENCY_UNAVAILABLE: "A dependency is down; manual review required.",
};
export function remedy(e: ApiError): string {
  return e.body.detail || REMEDY[e.code] || "";
}

async function request<T>(method: string, path: string, body?: unknown, idemKey?: string): Promise<T> {
  const headers: Record<string, string> = { "X-Actor": getActor(), "X-Role": getRole() };
  if (body !== undefined) headers["Content-Type"] = "application/json";
  if (idemKey) headers["Idempotency-Key"] = idemKey;
  let res: Response;
  try {
    res = await fetch(BASE_URL + path, { method, headers, body: body === undefined ? undefined : JSON.stringify(body), cache: "no-store" });
  } catch {
    throw new ApiError(0, { error: "UNREACHABLE", message: "API unreachable", detail: `Cannot reach ${BASE_URL}` });
  }
  const text = await res.text();
  let data: unknown = null;
  try { data = text ? JSON.parse(text) : null; } catch { /* non-json */ }
  if (!res.ok) {
    const b = (data ?? {}) as Partial<ErrorBody>;
    throw new ApiError(res.status, { error: b.error ?? `HTTP_${res.status}`, message: b.message ?? res.statusText, ...b });
  }
  return data as T;
}

const enc = encodeURIComponent;
export const api = {
  readyz: () => request<Readyz>("GET", "/readyz"),
  health: () => request<Health>("GET", "/health"),
  services: () => request<ServiceInfo[]>("GET", "/services"),
  control: () => request<Control>("GET", "/control"),
  serviceSLIs: (scenario: string) => request<ServiceSLIs>("GET", `/slo/services?scenario=${enc(scenario)}`),
  incidents: () => request<Incident[]>("GET", "/incidents"),
  incident: (id: string) => request<Incident>("GET", `/incidents/${enc(id)}`),
  history: (id: string) => request<HistoryEvent[]>("GET", `/history/${enc(id)}`),
  trajectory: (id: string) => request<TrajectoryStep[]>("GET", `/incidents/${enc(id)}/trajectory`),
  review: (id: string) => request<PostIncidentReview>("GET", `/incidents/${enc(id)}/review`),
  slo: () => request<SloState>("GET", "/slo"),
  putSlo: (body: SloPut, key: string) => request<Record<string, unknown>>("PUT", "/slo", body, key),
  calibration: () => request<Calibration>("GET", "/calibration"),
  runAgent: (id: string, key: string) => request<AgentRun>("POST", `/incidents/${enc(id)}/agent/run`, {}, key),
  post: <T = Incident>(path: string, body: unknown, key: string) => request<Replayable<T>>("POST", path, body, key),
  patch: <T = Incident>(path: string, body: unknown, key: string) => request<Replayable<T>>("PATCH", path, body, key),
};
export const paths = {
  attribution: (id: string) => `/incidents/${enc(id)}/attribution`,
  plans: (id: string) => `/incidents/${enc(id)}/plans`,
  approvals: (id: string) => `/incidents/${enc(id)}/approvals`,
  actions: (id: string) => `/incidents/${enc(id)}/actions`,
  verification: (id: string) => `/incidents/${enc(id)}/verification`,
  closure: (id: string) => `/incidents/${enc(id)}/closure`,
  takeover: (id: string) => `/incidents/${enc(id)}/takeover`,
  reopen: (id: string) => `/incidents/${enc(id)}/reopen`,
  autonomy: (id: string) => `/incidents/${enc(id)}/autonomy`,
  killSwitch: "/control/kill-switch",
  scenario: (s: string) => `/scenarios/${enc(s)}/run`,
};
