import axios, { type AxiosError } from "axios";
import type {
  Control,
  ErrorBody,
  HistoryEvent,
  Incident,
  Readyz,
  Replayable
} from "../types";
import { useAppStore } from "../store/use-app-store";
import { DEFAULT_ACTOR } from "../utils/config";

export class ApiError extends Error {
  status: number;
  body: ErrorBody;

  constructor(status: number, body: ErrorBody) {
    super(body.message);
    this.name = "ApiError";
    this.status = status;
    this.body = body;
  }

  get code(): string {
    return this.body.error;
  }
}

export const REMEDY: Record<string, string> = {
  APPROVAL_MISSING: "An approver must approve the plan or action before it can run. Ask an approver to approve it, then execute.",
  INVALID_TRANSITION: "The incident is not in a state that allows this step. Check the lifecycle stepper and complete the previous step first.",
  RECENT_HUMAN_CHANGE: "A human changed this recently; automation refused to overwrite it. Review the human change, then decide manually.",
  VERIFICATION_MISSING: "Record verification (cause removed AND symptom resolved) before closing.",
  IDEMPOTENCY_MISMATCH: "This idempotency key was already used with a different body. Reload the incident and retry.",
  FORBIDDEN: "Your role cannot perform this action. Switch role in Settings.",
  DEPENDENCY_UNAVAILABLE: "A dependency is down; manual review is required.",
  VALIDATION_FAILED: "Check the highlighted fields and retry.",
  NOT_FOUND: "The incident no longer exists. Go back and refresh the list."
};

export function remedy(error: ApiError): string {
  return error.body.detail || REMEDY[error.code] || "";
}

export function asApiError(value: unknown): ApiError {
  if (value instanceof ApiError) return value;
  if (value instanceof Error) {
    return new ApiError(0, { error: "UNREACHABLE", message: value.message });
  }
  return new ApiError(0, { error: "UNREACHABLE", message: String(value) });
}

function currentBaseUrl(): string {
  return useAppStore.getState().apiBaseUrl;
}

function actorHeaders(idempotencyKey?: string): Record<string, string> {
  const { actor, role } = useAppStore.getState();
  const headers: Record<string, string> = {
    "X-Actor": actor.trim() || DEFAULT_ACTOR,
    "X-Role": role
  };
  if (idempotencyKey) headers["Idempotency-Key"] = idempotencyKey;
  return headers;
}

function normalizeErrorBody(data: unknown, fallback: string): ErrorBody {
  if (data && typeof data === "object") {
    const body = data as Partial<ErrorBody>;
    return {
      ...body,
      error: typeof body.error === "string" ? body.error : "HTTP_ERROR",
      message: typeof body.message === "string" ? body.message : fallback
    };
  }
  if (typeof data === "string" && data.length > 0) {
    return { error: "HTTP_ERROR", message: data };
  }
  return { error: "HTTP_ERROR", message: fallback };
}

export async function request<T>(
  method: "GET" | "POST" | "PATCH",
  path: string,
  body?: unknown,
  idempotencyKey?: string,
  baseUrl = currentBaseUrl()
): Promise<T> {
  const headers = actorHeaders(idempotencyKey);
  if (body !== undefined) headers["Content-Type"] = "application/json";

  try {
    const response = await axios.request<T>({
      baseURL: baseUrl,
      url: path,
      method,
      data: body,
      headers,
      timeout: 12000,
      validateStatus: () => true
    });
    if (response.status < 200 || response.status >= 300) {
      throw new ApiError(response.status, normalizeErrorBody(response.data, `HTTP ${response.status}`));
    }
    return response.data;
  } catch (error) {
    if (error instanceof ApiError) throw error;
    const axiosError = error as AxiosError<unknown>;
    if (axiosError.response) {
      throw new ApiError(
        axiosError.response.status,
        normalizeErrorBody(axiosError.response.data, axiosError.message)
      );
    }
    throw new ApiError(0, {
      error: "UNREACHABLE",
      message: "API unreachable",
      detail: `Cannot reach ${baseUrl}. Check Settings and that the API is running.`
    });
  }
}

const enc = encodeURIComponent;

export const api = {
  readyz: () => request<Readyz>("GET", "/readyz"),
  ping: (baseUrl: string) => request<Readyz>("GET", "/readyz", undefined, undefined, baseUrl),
  control: () => request<Control>("GET", "/control"),
  incidents: () => request<Incident[]>("GET", "/incidents"),
  incident: (id: string) => request<Incident>("GET", `/incidents/${enc(id)}`),
  history: (id: string) => request<HistoryEvent[]>("GET", `/history/${enc(id)}`),
  post: <T = Incident>(path: string, body: unknown, key: string) =>
    request<Replayable<T>>("POST", path, body, key),
  patch: <T = Incident>(path: string, body: unknown, key: string) =>
    request<Replayable<T>>("PATCH", path, body, key)
};

export const paths = {
  attribution: (id: string) => `/incidents/${enc(id)}/attribution`,
  incident: (id: string) => `/incidents/${enc(id)}`,
  plans: (id: string) => `/incidents/${enc(id)}/plans`,
  approvals: (id: string) => `/incidents/${enc(id)}/approvals`,
  actions: (id: string) => `/incidents/${enc(id)}/actions`,
  verification: (id: string) => `/incidents/${enc(id)}/verification`,
  closure: (id: string) => `/incidents/${enc(id)}/closure`,
  takeover: (id: string) => `/incidents/${enc(id)}/takeover`,
  killSwitch: "/control/kill-switch",
  scenario: (scenario: string) => `/scenarios/${enc(scenario)}/run`
};
