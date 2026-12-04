import { useI18n } from "@/lib/i18n";
import type { Status } from "@/lib/types";

const STEPS: Status[] = ["DETECTED", "ATTRIBUTING", "ATTRIBUTED", "PLANNING", "AWAITING_APPROVAL", "EXECUTING", "VERIFYING", "RESOLVED"];

export function Stepper({ status }: { status: Status }) {
  const { te } = useI18n();
  const idx = STEPS.indexOf(status);
  const off = status === "NEEDS_REVIEW" || status === "ESCALATED";
  return (
    <nav aria-label="Lifecycle">
      <ol className="flex flex-wrap gap-1 text-xs">
        {STEPS.map((s, i) => {
          const cur = s === status;
          const cls = cur ? "border-blue-700 bg-blue-700 text-white" : i < idx ? "border-green-300 bg-green-50 text-green-700 dark:border-green-800 dark:bg-green-950 dark:text-green-300" : "border-slate-300 text-slate-500 dark:border-slate-700 dark:text-slate-400";
          return <li key={s} aria-current={cur ? "step" : undefined} className={`rounded-full border px-2.5 py-0.5 ${cls}`}>{te("status", s)}</li>;
        })}
        {off && <li aria-current="step" className="rounded-full border border-red-700 bg-red-700 px-2.5 py-0.5 text-white">{te("status", status)}</li>}
      </ol>
    </nav>
  );
}
