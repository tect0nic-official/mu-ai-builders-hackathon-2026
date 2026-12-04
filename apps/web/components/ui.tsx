"use client";
import Link from "next/link";
import type { ReactNode } from "react";
import { ApiError, remedy } from "@/lib/api";
import { useI18n } from "@/lib/i18n";

const TONES: Record<string, string> = {
  red: "border-red-200 bg-red-50 text-red-700 dark:border-red-800 dark:bg-red-950/60 dark:text-red-300",
  orange: "border-orange-200 bg-orange-50 text-orange-700 dark:border-orange-800 dark:bg-orange-950/60 dark:text-orange-300",
  amber: "border-amber-200 bg-amber-50 text-amber-700 dark:border-amber-800 dark:bg-amber-950/60 dark:text-amber-300",
  green: "border-green-200 bg-green-50 text-green-700 dark:border-green-800 dark:bg-green-950/60 dark:text-green-300",
  blue: "border-blue-200 bg-blue-50 text-blue-700 dark:border-blue-800 dark:bg-blue-950/60 dark:text-blue-300",
  gray: "border-slate-300 bg-slate-100 text-slate-700 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-300",
  purple: "border-violet-200 bg-violet-50 text-violet-700 dark:border-violet-800 dark:bg-violet-950/60 dark:text-violet-300",
};
export type Tone = keyof typeof TONES;
export function Badge({ tone = "gray", children, title }: { tone?: Tone; children: ReactNode; title?: string }) {
  return <span title={title} className={`inline-block whitespace-nowrap rounded-full border px-2 py-0.5 text-xs font-medium ${TONES[tone]}`}>{children}</span>;
}

export function Card({ title, children, right, className = "" }: { title: string; children: ReactNode; right?: ReactNode; className?: string }) {
  return (
    <section className={`rounded-lg border border-slate-200 bg-white p-4 shadow-sm dark:border-slate-800 dark:bg-slate-900 ${className}`}>
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2"><h2 className="text-sm font-semibold text-slate-700 dark:text-slate-300">{title}</h2>{right}</div>
      {children}
    </section>
  );
}

export function PageHeader({ title, subtitle, right }: { title: ReactNode; subtitle?: string; right?: ReactNode }) {
  return (
    <div className="flex flex-wrap items-start justify-between gap-3">
      <div className="min-w-0"><h1 className="text-xl font-semibold tracking-tight">{title}</h1>{subtitle && <p className={`mt-0.5 text-sm ${dim}`}>{subtitle}</p>}</div>
      {right}
    </div>
  );
}

export function Breadcrumbs({ items }: { items: { label: ReactNode; href?: string }[] }) {
  return (
    <nav aria-label="Breadcrumb" className={`text-sm ${dim}`}>
      <ol className="flex flex-wrap items-center gap-1.5">
        {items.map((it, i) => (
          <li key={i} className="flex items-center gap-1.5" aria-current={it.href ? undefined : "page"}>
            {i > 0 && <span aria-hidden>›</span>}
            {it.href ? <Link className={linkCls} href={it.href}>{it.label}</Link> : <span className="font-medium text-slate-900 dark:text-slate-100">{it.label}</span>}
          </li>
        ))}
      </ol>
    </nav>
  );
}

/** Compact status tile; fixed min-height so polling refreshes do not shift the layout. */
export function Kpi({ label, value, tone = "gray", hint }: { label: string; value: ReactNode; tone?: Tone; hint?: ReactNode }) {
  return (
    <div className={`min-h-[5.5rem] rounded-lg border p-3 ${TONES[tone]}`}>
      <div className="text-xs font-medium opacity-80">{label}</div>
      <div className="mt-1 text-2xl font-semibold leading-tight tabular-nums">{value}</div>
      <div className="mt-0.5 min-h-4 truncate text-xs opacity-80">{hint}</div>
    </div>
  );
}

export function Empty({ children }: { children: ReactNode }) {
  return <p className={`rounded-md border border-dashed border-slate-300 p-4 text-center text-sm dark:border-slate-700 ${dim}`}>{children}</p>;
}

export function Btn({ pending, tone = "gray", ...p }: React.ButtonHTMLAttributes<HTMLButtonElement> & { pending?: boolean; tone?: "gray" | "red" | "green" | "blue" }) {
  const c = {
    gray: "bg-slate-200 text-slate-900 hover:bg-slate-300 dark:bg-slate-700 dark:text-white dark:hover:bg-slate-600",
    red: "bg-red-700 text-white hover:bg-red-800",
    green: "bg-green-700 text-white hover:bg-green-800",
    blue: "bg-blue-700 text-white hover:bg-blue-800",
  }[tone];
  return <button {...p} disabled={p.disabled || pending} aria-busy={pending} className={`rounded-md px-3 py-1.5 text-sm font-medium disabled:cursor-not-allowed disabled:opacity-50 ${c}`}>{pending ? "…" : p.children}</button>;
}

const KIND_TONE: Record<string, keyof typeof TONES> = { APPROVAL_MISSING: "amber", INVALID_TRANSITION: "purple", RECENT_HUMAN_CHANGE: "blue", VERIFICATION_MISSING: "red", FORBIDDEN: "orange", VALIDATION_FAILED: "amber", IDEMPOTENCY_MISMATCH: "purple" };

/** Error banner; always rendered container so aria-live announces new errors. */
export function ErrorBox({ error }: { error: ApiError | null }) {
  const { t } = useI18n();
  return (
    <div role="alert" aria-live="assertive">
      {error && (
        <div className="mt-2 rounded-md border border-red-200 bg-red-50 p-2 text-sm text-slate-900 dark:border-red-800 dark:bg-red-950/60 dark:text-slate-100">
          <Badge tone={KIND_TONE[error.code] ?? "red"}>{error.code}{error.status ? ` · ${error.status}` : ""}</Badge>{" "}
          <span className="font-medium">{error.body.message}</span>
          {remedy(error) && <p className="mt-1 text-slate-600 dark:text-slate-300"><b>{t("common.remedy")}:</b> {remedy(error)}</p>}
          {error.body.current_status && <p className="text-slate-600 dark:text-slate-400">{t("common.currentStatus")}: {error.body.current_status}</p>}
          {error.body.required_role && <p className="text-slate-600 dark:text-slate-400">{t("common.requiredRole")}: {error.body.required_role}</p>}
          {error.body.human && <p className="text-slate-600 dark:text-slate-400">{t("common.changedBy")} {error.body.human}{error.body.changed_at ? ` ${t("common.at")} ${fmt(error.body.changed_at)}` : ""}</p>}
          {error.body.manual_review && <p className="text-amber-700 dark:text-amber-300">{t("common.manualReview")}</p>}
          {error.body.fields && <pre className="text-xs text-slate-600 dark:text-slate-400">{JSON.stringify(error.body.fields)}</pre>}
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
export const num = (x: number | null | undefined, d = 2) => (x == null ? "n/a" : x.toFixed(d));
export const linkCls = "text-blue-700 underline-offset-2 hover:underline dark:text-sky-400";
export const dim = "text-slate-600 dark:text-slate-400";
/** Long id/hash shortened with the full value in a tooltip. */
export function Hash({ v, n = 12 }: { v: string; n?: number }) {
  return <code title={v} className="break-all">{v.length > n ? `${v.slice(0, n)}…` : v}</code>;
}
/** Table container that scrolls inside the card instead of overflowing the page. */
export function Scroll({ children }: { children: ReactNode }) {
  return <div className="overflow-x-auto [&:not(:first-child)]:mt-3">{children}</div>;
}
export const pct = (x: number | null | undefined, d = 2) => (x == null ? "n/a" : (x * 100).toFixed(d) + "%");

export const sevTone = (s: string): keyof typeof TONES => (s === "SEV-1" ? "red" : s === "SEV-2" ? "orange" : s === "SEV-3" ? "amber" : "gray");
export const statusTone = (s: string): keyof typeof TONES => (s === "RESOLVED" ? "green" : s === "ESCALATED" || s === "NEEDS_REVIEW" ? "red" : s === "AWAITING_APPROVAL" ? "amber" : "blue");

export const inputCls = "w-full rounded-md border border-slate-300 bg-white px-2 py-1 text-sm text-slate-900 placeholder:text-slate-400 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100";
