import { useI18n } from "@/lib/i18n";
import type { Status } from "@/lib/types";

const STEPS: Status[] = ["DETECTED", "ATTRIBUTING", "ATTRIBUTED", "PLANNING", "AWAITING_APPROVAL", "EXECUTING", "VERIFYING", "RESOLVED"];

/** Lifecycle progress: completed stages green with a check, current stage solid and enlarged, upcoming muted. */
export function Stepper({ status }: { status: Status }) {
  const { te } = useI18n();
  const idx = STEPS.indexOf(status);
  const off = status === "NEEDS_REVIEW" || status === "ESCALATED";
  return (
    <nav aria-label="Lifecycle" className="overflow-x-auto pb-1">
      <ol className="flex min-w-max items-center gap-1 text-xs">
        {STEPS.map((s, i) => {
          const cur = s === status;
          const done = i < idx;
          const dot = cur ? "border-blue-700 bg-blue-700 text-white ring-4 ring-blue-200 dark:ring-blue-900" : done ? "border-green-600 bg-green-600 text-white" : "border-slate-300 text-slate-500 dark:border-slate-600 dark:text-slate-400";
          const txt = cur ? "font-semibold text-slate-900 dark:text-white" : done ? "text-green-700 dark:text-green-400" : "text-slate-500 dark:text-slate-400";
          return (
            <li key={s} aria-current={cur ? "step" : undefined} className="flex items-center gap-1">
              {i > 0 && <span aria-hidden className={`h-0.5 w-4 sm:w-6 ${i <= idx ? "bg-green-500" : "bg-slate-300 dark:bg-slate-700"}`} />}
              <span className={`flex h-5 w-5 items-center justify-center rounded-full border text-[10px] font-semibold ${dot}`}>{done ? "✓" : i + 1}</span>
              <span className={txt}>{te("status", s)}</span>
            </li>
          );
        })}
        {off && (
          <li aria-current="step" className="ml-2 flex items-center gap-1">
            <span aria-hidden className="h-0.5 w-4 bg-red-500" />
            <span className="rounded-full border border-red-700 bg-red-700 px-2.5 py-0.5 font-semibold text-white">{te("status", status)}</span>
          </li>
        )}
      </ol>
    </nav>
  );
}
