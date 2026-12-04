"use client";
import Link from "next/link";
import { api } from "@/lib/api";
import { usePoll } from "@/lib/hooks";
import { RoleSwitcher } from "@/components/RoleSwitcher";
import { ThemeToggle } from "@/components/ThemeToggle";
import { Card, ErrorBox, Scroll, pct } from "@/components/ui";

export default function CalibrationPage() {
  const c = usePoll(api.calibration, null, 10000);
  const d = c.data;
  return (
    <main className="mx-auto max-w-4xl space-y-3 p-3">
      <div className="flex items-center justify-between gap-2"><Link href="/" className="text-sm text-blue-700 dark:text-sky-400">← Dashboard</Link><div className="flex items-center gap-2"><RoleSwitcher /><ThemeToggle /></div></div>
      <h1 className="text-lg font-semibold">Attribution calibration</h1>
      <ErrorBox error={c.error} />
      {!d && <p className="text-slate-600 dark:text-slate-400">{c.loaded ? "Not available." : "Loading…"}</p>}
      {d && (
        <Card title="Reviewed attributions" right={<span className="text-sm">n={d.count} · Brier {d.brier_score == null ? "n/a (no reviews yet)" : d.brier_score.toFixed(3)}</span>}>
          <Scroll><table className="w-full text-sm">
            <caption className="sr-only">Calibration buckets</caption>
            <thead><tr className="text-left text-slate-600 dark:text-slate-400"><th scope="col">Confidence</th><th scope="col">Count</th><th scope="col">Confirmed</th><th scope="col">Declined</th><th scope="col">Corrected</th><th scope="col">Accuracy</th><th scope="col">Stated p (nominal)</th></tr></thead>
            <tbody>{(d.buckets ?? []).map((b) => <tr key={b.confidence} className="border-t border-slate-200 dark:border-slate-800"><th scope="row" className="text-left font-normal">{b.confidence}</th><td>{b.count}</td><td>{b.confirmed}</td><td>{b.declined}</td><td>{b.corrected}</td><td>{pct(b.accuracy, 0)}</td><td>{pct(b.stated_probability, 0)}</td></tr>)}</tbody>
          </table></Scroll>
          <p className="mt-2 text-sm text-slate-700 dark:text-slate-300"><b>Note:</b> {d.note || "Stated probabilities are nominal bucket values, not learned estimates."}</p>
        </Card>
      )}
    </main>
  );
}
