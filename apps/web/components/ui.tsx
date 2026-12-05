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
const DOTS: Record<string, string> = { red: "bg-red-500", orange: "bg-orange-500", amber: "bg-amber-500", green: "bg-emerald-500", blue: "bg-blue-500", gray: "bg-slate-400", purple: "bg-violet-500" };
export function Badge({ tone = "gray", children, title }: { tone?: Tone; children: ReactNode; title?: string }) {
  return <span title={title} className={`inline-flex items-center gap-1.5 whitespace-nowrap rounded-full border px-2 py-0.5 text-xs font-medium leading-4 ${TONES[tone]}`}><span aria-hidden className={`h-1.5 w-1.5 rounded-full ${DOTS[tone]}`} />{children}</span>;
}

export function Card({ title, children, right, className = "" }: { title: string; children: ReactNode; right?: ReactNode; className?: string }) {
  return (
    <section className={`rounded-xl border border-slate-200/80 bg-white p-4 shadow-[var(--shadow-card)] dark:border-slate-800 dark:bg-slate-900 ${className}`}>
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2"><h2 className="text-[13px] font-semibold tracking-tight text-slate-900 dark:text-slate-100">{title}</h2>{right}</div>
      {children}
    </section>
  );
}

export function PageHeader({ title, subtitle, right }: { title: ReactNode; subtitle?: string; right?: ReactNode }) {
  return (
    <div className="flex flex-wrap items-start justify-between gap-3">
      <div className="min-w-0"><h1 className="text-2xl font-semibold tracking-tight text-slate-900 dark:text-slate-50">{title}</h1>{subtitle && <p className={`mt-1 text-[13px] ${dim}`}>{subtitle}</p>}</div>
      {right}
    </div>
  );
}

export type StatItem = { label: string; value: ReactNode; icon?: ReactNode; tone?: Tone };
/** Label-over-value metrics row used under every page title. */
export function Stats({ items }: { items: StatItem[] }) {
  return (
    <dl className="flex flex-wrap gap-x-6 gap-y-3 sm:gap-x-10">
      {items.map((it) => (
        <div key={it.label} className="min-w-0">
          <dt className="text-[11px] font-semibold uppercase tracking-wider text-slate-500 dark:text-slate-400">{it.label}</dt>
          <dd className="mt-1 flex items-center gap-1.5 text-sm font-medium tabular-nums">{it.icon}{it.value}</dd>
        </div>
      ))}
    </dl>
  );
}

export type TabItem = { id: string; label: string; icon?: ReactNode };
/** Underline tabs; arrow/Home/End keys move focus and selection (roving tabindex). */
export function Tabs({ tabs, active, onChange, label }: { tabs: TabItem[]; active: string; onChange: (id: string) => void; label: string }) {
  const onKey = (e: React.KeyboardEvent<HTMLDivElement>) => {
    const idx = tabs.findIndex((x) => x.id === active);
    const next = e.key === "ArrowRight" ? (idx + 1) % tabs.length : e.key === "ArrowLeft" ? (idx - 1 + tabs.length) % tabs.length : e.key === "Home" ? 0 : e.key === "End" ? tabs.length - 1 : -1;
    if (next < 0) return;
    e.preventDefault();
    onChange(tabs[next]!.id);
    document.getElementById(`tab-${tabs[next]!.id}`)?.focus();
  };
  return (
    <div role="tablist" aria-label={label} onKeyDown={onKey} className="-mb-px flex gap-1 overflow-x-auto [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
      {tabs.map((x) => {
        const on = x.id === active;
        return (
          <button key={x.id} id={`tab-${x.id}`} type="button" role="tab" aria-selected={on} aria-controls={`panel-${x.id}`} tabIndex={on ? 0 : -1} onClick={() => onChange(x.id)}
            className={`flex items-center gap-1.5 shrink-0 whitespace-nowrap border-b-2 px-3 py-2.5 text-[13px] font-medium transition-colors ${on ? "border-blue-600 text-slate-900 dark:border-sky-400 dark:text-white" : "border-transparent text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-slate-200"}`}>
            {x.icon}{x.label}
          </button>
        );
      })}
    </div>
  );
}
export function TabPanel({ id, active, children }: { id: string; active: string; children: ReactNode }) {
  if (id !== active) return null;
  return <div role="tabpanel" id={`panel-${id}`} aria-labelledby={`tab-${id}`} className="space-y-4">{children}</div>;
}
/** Header block: title, stats row, tabs sitting on a bottom rule. */
export function ConsoleHeader({ children, tabs }: { children: ReactNode; tabs?: ReactNode }) {
  return (
    <header className="border-b border-slate-200 bg-white px-4 pt-6 shadow-[0_1px_0_rgb(15_23_42/0.02)] dark:border-slate-800 dark:bg-slate-950 sm:px-8">
      <div className="mx-auto max-w-[1200px] space-y-4">{children}<div className={tabs ? "pt-1" : "pb-4"}>{tabs}</div></div>
    </header>
  );
}
export function Body({ children }: { children: ReactNode }) {
  return <div className="px-4 py-6 sm:px-8"><div className="mx-auto max-w-[1200px] space-y-4">{children}</div></div>;
}
export const pillBtn = "inline-flex items-center gap-1.5 rounded-md border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 shadow-[var(--shadow-card)] hover:border-slate-300 hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200 dark:hover:bg-slate-800";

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
    <div className={`min-h-[5.5rem] rounded-xl border p-3 shadow-[var(--shadow-card)] ${TONES[tone]}`}>
      <div className="text-[11px] font-semibold uppercase tracking-wider opacity-80">{label}</div>
      <div className="mt-1 text-2xl font-semibold leading-tight tabular-nums">{value}</div>
      <div className="mt-0.5 min-h-4 truncate text-xs opacity-80">{hint}</div>
    </div>
  );
}

export function Empty({ children }: { children: ReactNode }) {
  return <p className={`rounded-xl border border-dashed border-slate-300 bg-slate-50/60 p-6 text-center text-sm dark:border-slate-700 dark:bg-slate-900/40 ${dim}`}>{children}</p>;
}

export function Btn({ pending, tone = "gray", ...p }: React.ButtonHTMLAttributes<HTMLButtonElement> & { pending?: boolean; tone?: "gray" | "red" | "green" | "blue" }) {
  const c = {
    gray: "bg-slate-200 text-slate-900 hover:bg-slate-300 dark:bg-slate-700 dark:text-white dark:hover:bg-slate-600",
    red: "bg-red-600 text-white shadow-sm hover:bg-red-700 dark:bg-red-700 dark:hover:bg-red-600",
    green: "bg-green-600 text-white shadow-sm hover:bg-green-700 dark:bg-green-700 dark:hover:bg-green-600",
    blue: "bg-blue-600 text-white shadow-sm hover:bg-blue-700 dark:bg-blue-600 dark:hover:bg-blue-500",
  }[tone];
  return <button {...p} disabled={p.disabled || pending} aria-busy={pending} className={`min-h-9 rounded-md px-3 py-1.5 text-sm font-medium transition-colors sm:min-h-0 active:translate-y-px disabled:cursor-not-allowed disabled:opacity-50 ${c}`}>{pending ? "…" : p.children}</button>;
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

export const inputCls = "min-h-9 w-full rounded-md border border-slate-300 bg-white px-2 py-1 sm:min-h-0 text-sm text-slate-900 transition-colors placeholder:text-slate-400 hover:border-slate-400 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100";

/** Animated shimmer placeholder; size it with className (e.g. "h-4 w-32"). */
export function Skeleton({ className = "" }: { className?: string }) {
  return <div aria-hidden className={`skeleton ${className}`} />;
}
/** Small uppercase section label with an optional right-aligned slot. */
export function SectionTitle({ children, right }: { children: ReactNode; right?: ReactNode }) {
  return (
    <div className="flex items-center justify-between gap-2 border-b border-slate-200 pb-2 dark:border-slate-800">
      <h3 className="text-[11px] font-semibold uppercase tracking-wider text-slate-500 dark:text-slate-400">{children}</h3>
      {right}
    </div>
  );
}
