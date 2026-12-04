import type { Tone } from "../theme";

export function fmtTime(iso?: string | null): string {
  if (!iso) return "n/a";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  const shifted = new Date(date.getTime() + 6 * 60 * 60 * 1000);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${pad(shifted.getUTCMonth() + 1)}-${pad(shifted.getUTCDate())} ${pad(shifted.getUTCHours())}:${pad(shifted.getUTCMinutes())}:${pad(shifted.getUTCSeconds())} +06`;
}

export function pct(value?: number | null, digits = 2): string {
  return value == null ? "n/a" : `${(value * 100).toFixed(digits)}%`;
}

export function num(value?: number | null, digits = 2): string {
  return value == null ? "n/a" : value.toFixed(digits);
}

export function sevTone(severity: string): Tone {
  if (severity === "SEV-1") return "red";
  if (severity === "SEV-2") return "amber";
  if (severity === "SEV-3") return "blue";
  return "gray";
}

export function statusTone(status: string): Tone {
  if (status === "RESOLVED") return "green";
  if (status === "ESCALATED" || status === "NEEDS_REVIEW") return "red";
  if (status === "AWAITING_APPROVAL") return "amber";
  if (status === "VERIFYING" || status === "EXECUTING") return "violet";
  return "blue";
}

export function depTone(value: string): Tone {
  if (value === "up") return "green";
  if (value === "down") return "red";
  return "amber";
}

export function actionStateTone(state: string): Tone {
  if (state === "executed") return "green";
  if (state === "refused" || state === "failed" || state === "compensated") return "red";
  if (state === "approved") return "blue";
  if (state === "queued") return "amber";
  return "gray";
}

export function blastTone(blast: string): Tone {
  if (blast === "high") return "red";
  if (blast === "medium") return "amber";
  return "gray";
}

export function roleTone(role: string): Tone {
  if (role === "admin") return "violet";
  if (role === "approver") return "blue";
  if (role === "operator") return "green";
  return "gray";
}

export function hostLabel(baseUrl: string): string {
  const match = /^https?:\/\/([^/]+)/i.exec(baseUrl);
  return match?.[1] ?? baseUrl;
}

export function shortJson(value: unknown): string {
  try {
    const text = JSON.stringify(value);
    if (!text || text === "{}") return "";
    return text.length > 320 ? `${text.slice(0, 317)}...` : text;
  } catch {
    return "";
  }
}
