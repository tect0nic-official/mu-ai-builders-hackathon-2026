"use client";
import type { ReactNode } from "react";
import { ApiError, remedy } from "@/lib/api";

const TONES: Record<string, string> = {
  red: "bg-red-900/60 text-red-200 border-red-700",
  amber: "bg-amber-900/50 text-amber-200 border-amber-700",
  green: "bg-emerald-900/50 text-emerald-200 border-emerald-700",
  blue: "bg-sky-900/50 text-sky-200 border-sky-700",
  gray: "bg-zinc-800 text-zinc-300 border-zinc-600",
  purple: "bg-violet-900/50 text-violet-200 border-violet-700",
};
export function Badge({ tone = "gray", children, title }: { tone?: keyof typeof TONES; children: ReactNode; title?: string }) {
  return <span title={title} className={`inline-block rounded border px-1.5 py-0.5 text-xs font-medium ${TONES[tone]}`}>{children}</span>;
}

export function Card({ title, children, right }: { title: string; children: ReactNode; right?: ReactNode }) {
  return (
    <section className="rounded border border-zinc-800 bg-zinc-900 p-3">
      <div className="mb-2 flex items-center justify-between"><h2 className="text-sm font-semibold uppercase tracking-wide text-zinc-400">{title}</h2>{right}</div>
      {children}
    </section>
  );
}

export function Btn({ pending, tone = "gray", ...p }: React.ButtonHTMLAttributes<HTMLButtonElement> & { pending?: boolean; tone?: "gray" | "red" | "green" | "blue" }) {
  const c = { gray: "bg-zinc-700 hover:bg-zinc-600", red: "bg-red-700 hover:bg-red-600", green: "bg-emerald-700 hover:bg-emerald-600", blue: "bg-sky-700 hover:bg-sky-600" }[tone];
  return <button {...p} disabled={p.disabled || pending} aria-busy={pending} className={`rounded px-2.5 py-1 text-sm text-white disabled:cursor-not-allowed disabled:opacity-50 ${c}`}>{pending ? "…" : p.children}</button>;
}

const KIND_TONE: Record<string, keyof typeof TONES> = { APPROVAL_MISSING: "amber", INVALID_TRANSITION: "purple", RECENT_HUMAN_CHANGE: "blue", VERIFICATION_MISSING: "red" };

/** Error banner; always rendered container so aria-live announces new errors. */
export function ErrorBox({ error }: { error: ApiError | null }) {
  return (
    <div role="alert" aria-live="assertive">
      {error && (
        <div className="mt-2 rounded border border-red-800 bg-red-950/60 p-2 text-sm">
          <Badge tone={KIND_TONE[error.code] ?? "red"}>{error.code}{error.status ? ` · ${error.status}` : ""}</Badge>{" "}
          <span className="font-medium">{error.body.message}</span>
          {remedy(error) && <p className="mt-1 text-zinc-300"><b>Remedy:</b> {remedy(error)}</p>}
          {error.body.current_status && <p className="text-zinc-400">current status: {error.body.current_status}</p>}
          {error.body.required_role && <p className="text-zinc-400">required role: {error.body.required_role}</p>}
          {error.body.human && <p className="text-zinc-400">changed by {error.body.human}{error.body.changed_at ? ` at ${fmt(error.body.changed_at)}` : ""}</p>}
          {error.body.manual_review && <p className="text-amber-300">Manual review required.</p>}
          {error.body.fields && <pre className="text-xs text-zinc-400">{JSON.stringify(error.body.fields)}</pre>}
        </div>
      )}
    </div>
  );
}

const df = new Intl.DateTimeFormat("en-GB", { timeZone: "Asia/Dhaka", dateStyle: "short", timeStyle: "medium", hour12: false });
export function fmt(iso: string): string {
  const d = new Date(iso);
  return isNaN(d.getTime()) ? iso : df.format(d) + " +06";
}
export const pct = (x: number | null | undefined, d = 2) => (x == null ? "n/a" : (x * 100).toFixed(d) + "%");

export const sevTone = (s: string): keyof typeof TONES => (s === "SEV-1" ? "red" : s === "SEV-2" ? "amber" : s === "SEV-3" ? "blue" : "gray");
export const statusTone = (s: string): keyof typeof TONES => (s === "RESOLVED" ? "green" : s === "ESCALATED" || s === "NEEDS_REVIEW" ? "red" : s === "AWAITING_APPROVAL" ? "amber" : "blue");

export const inputCls = "w-full rounded border border-zinc-700 bg-zinc-950 px-2 py-1 text-sm text-zinc-100";
