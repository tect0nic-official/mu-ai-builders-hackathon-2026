import type { Status } from "@/lib/types";

const STEPS: Status[] = ["DETECTED", "ATTRIBUTING", "ATTRIBUTED", "PLANNING", "AWAITING_APPROVAL", "EXECUTING", "VERIFYING", "RESOLVED"];

export function Stepper({ status }: { status: Status }) {
  const idx = STEPS.indexOf(status);
  const off = status === "NEEDS_REVIEW" || status === "ESCALATED";
  return (
    <nav aria-label="Lifecycle">
      <ol className="flex flex-wrap gap-1 text-xs">
        {STEPS.map((s, i) => {
          const cur = s === status;
          const cls = cur ? "border-sky-400 bg-sky-800 text-white" : i < idx ? "border-emerald-800 bg-emerald-950 text-emerald-300" : "border-zinc-700 text-zinc-500";
          return <li key={s} aria-current={cur ? "step" : undefined} className={`rounded border px-2 py-0.5 ${cls}`}>{s}</li>;
        })}
        {off && <li aria-current="step" className="rounded border border-red-400 bg-red-800 px-2 py-0.5 text-white">{status}</li>}
      </ol>
    </nav>
  );
}
