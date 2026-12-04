"use client";
import type { Incident } from "@/lib/types";
import { useI18n } from "@/lib/i18n";

/** Dashed-track progress ring; `value` is 0..1. */
export function Ring({ value, size = 18, tone = "#10b981", label }: { value: number | null; size?: number; tone?: string; label?: string }) {
  const r = size / 2 - 2;
  const c = 2 * Math.PI * r;
  const v = value == null ? 0 : Math.max(0, Math.min(1, value));
  return (
    <svg width={size} height={size} viewBox={`0 0 ${size} ${size}`} role={label ? "img" : undefined} aria-label={label} aria-hidden={label ? undefined : true} className="shrink-0">
      <circle cx={size / 2} cy={size / 2} r={r} fill="none" strokeWidth="2" strokeDasharray="2 2" className="stroke-slate-300 dark:stroke-slate-600" />
      {v > 0 && <circle cx={size / 2} cy={size / 2} r={r} fill="none" stroke={tone} strokeWidth="2" strokeDasharray={`${c * v} ${c}`} strokeLinecap="round" transform={`rotate(-90 ${size / 2} ${size / 2})`} />}
    </svg>
  );
}
export const ringTone = (v: number | null) => (v == null ? "#94a3b8" : v >= 0.5 ? "#10b981" : v >= 0.2 ? "#f59e0b" : "#ef4444");

/** Stacked bars (budget consumed vs remaining) for the most recent incidents. */
export function BudgetBars({ incidents }: { incidents: Incident[] }) {
  const { t } = useI18n();
  const items = [...incidents].sort((a, b) => a.created_at.localeCompare(b.created_at)).slice(-8);
  const W = 360, H = 130, L = 30, B = 18, T = 6;
  const ph = H - B - T;
  const slot = (W - L) / Math.max(items.length, 1);
  const bw = Math.min(26, slot * 0.6);
  return (
    <svg viewBox={`0 0 ${W} ${H}`} className="h-[130px] w-full" role="img" aria-label={`${t("ov.budgetChart")}: ${items.map((i) => `${i.id} ${Math.round(Math.min(1, i.budget_consumed_fraction) * 100)}%`).join(", ")}`}>
      {[0, 0.5, 1].map((g) => {
        const y = T + ph * (1 - g);
        return <g key={g}><line x1={L} x2={W} y1={y} y2={y} className="stroke-slate-200 dark:stroke-slate-800" strokeDasharray={g === 0 ? undefined : "2 3"} /><text x={L - 4} y={y + 3} textAnchor="end" className="fill-slate-500 text-[9px] dark:fill-slate-400">{g * 100}%</text></g>;
      })}
      {items.map((i, k) => {
        const c = Math.max(0, Math.min(1, i.budget_consumed_fraction));
        const x = L + slot * k + (slot - bw) / 2;
        const hc = Math.max(c * ph, c > 0 ? 2 : 0);
        const lbl = i.id.length > 8 ? i.id.slice(-6) : i.id;
        return (
          <g key={i.id}>
            <title>{`${i.id}: ${Math.round(c * 100)}%`}</title>
            <rect x={x} y={T} width={bw} height={ph - hc} rx="1" className="fill-indigo-100 dark:fill-indigo-950" />
            <rect x={x} y={T + ph - hc} width={bw} height={hc} rx="1" className="fill-indigo-600 dark:fill-indigo-400" />
            <text x={x + bw / 2} y={H - 4} textAnchor="middle" className="fill-slate-500 text-[8px] dark:fill-slate-400">{lbl}</text>
          </g>
        );
      })}
    </svg>
  );
}

export const STATUS_GROUPS: { key: string; label: string; statuses: string[]; color: string }[] = [
  { key: "resolved", label: "RESOLVED", statuses: ["RESOLVED"], color: "#10b981" },
  { key: "escalated", label: "ESCALATED", statuses: ["ESCALATED"], color: "#ef4444" },
  { key: "review", label: "NEEDS_REVIEW", statuses: ["NEEDS_REVIEW"], color: "#f97316" },
  { key: "approval", label: "AWAITING_APPROVAL", statuses: ["AWAITING_APPROVAL", "EXECUTING"], color: "#3b82f6" },
  { key: "verifying", label: "VERIFYING", statuses: ["VERIFYING"], color: "#f59e0b" },
  { key: "detected", label: "DETECTED", statuses: ["DETECTED", "ATTRIBUTING", "ATTRIBUTED", "PLANNING"], color: "#94a3b8" },
];

/** Donut of incidents grouped by status; total in the centre. */
export function StatusDonut({ incidents, labelOf }: { incidents: Incident[]; labelOf: (s: string) => string }) {
  const { t } = useI18n();
  const rows = STATUS_GROUPS.map((g) => ({ ...g, n: incidents.filter((i) => g.statuses.includes(i.status)).length }));
  const total = incidents.length;
  const R = 40, C = 2 * Math.PI * R;
  let acc = 0;
  return (
    <div className="flex items-center justify-between gap-4">
      <ul className="min-w-0 flex-1 space-y-1 text-xs">
        {rows.map((r) => (
          <li key={r.key} className="flex items-center gap-2"><span aria-hidden className="h-2 w-2 shrink-0 rounded-sm" style={{ background: r.color }} /><span className={`min-w-0 flex-1 truncate ${r.n === 0 ? "text-slate-400 dark:text-slate-500" : ""}`}>{labelOf(r.label)}</span><span className={`tabular-nums ${r.n ? "font-semibold" : "text-slate-500 dark:text-slate-400"}`}>{r.n}</span></li>
        ))}
      </ul>
      <svg viewBox="0 0 100 100" className="h-[104px] w-[104px] shrink-0" role="img" aria-label={`${total} ${t("ov.incidentsWord")}: ${rows.filter((r) => r.n).map((r) => `${labelOf(r.label)} ${r.n}`).join(", ")}`}>
        <circle cx="50" cy="50" r={R} fill="none" strokeWidth="12" className="stroke-slate-100 dark:stroke-slate-800" />
        {total > 0 && rows.filter((r) => r.n > 0).map((r) => {
          const len = (r.n / total) * C;
          const el = <circle key={r.key} cx="50" cy="50" r={R} fill="none" stroke={r.color} strokeWidth="12" strokeDasharray={`${Math.max(len - 1, 0.5)} ${C}`} strokeDashoffset={-acc} transform="rotate(-90 50 50)" />;
          acc += len;
          return el;
        })}
        <text x="50" y="52" textAnchor="middle" className="fill-slate-900 text-[20px] font-semibold dark:fill-slate-100">{total}</text>
        <text x="50" y="64" textAnchor="middle" className="fill-slate-500 text-[7px] dark:fill-slate-400">{t("ov.incidentsWord")}</text>
      </svg>
    </div>
  );
}
