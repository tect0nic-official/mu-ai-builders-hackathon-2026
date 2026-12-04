"use client";
import { useState } from "react";
import { api, paths } from "@/lib/api";
import { useMutation } from "@/lib/hooks";
import type { Attribution, EvidenceLabel, Incident } from "@/lib/types";
import { Badge, Btn, Card, ErrorBox, fmt, inputCls } from "./ui";

const LABEL_TONE: Record<EvidenceLabel, "green" | "amber" | "blue" | "gray"> = { implemented: "green", measured: "blue", simulated: "amber", proposed: "gray" };

export function AttributionCard({ id, a, onChange }: { id: string; a: Attribution | null; onChange: () => void }) {
  const [reason, setReason] = useState("");
  const [corr, setCorr] = useState("");
  const [corrErr, setCorrErr] = useState<string | null>(null);
  const m = useMutation((arg: { decision: string; correction?: unknown }, key) => api.post<Incident>(paths.attribution(id), { ...arg, reason }, key), onChange);
  if (!a) return <Card title="Attribution"><p className="text-sm text-slate-600 dark:text-slate-400">No attribution yet.</p></Card>;
  const send = (decision: string) => {
    if (decision === "correct") {
      try { const c = JSON.parse(corr) as unknown; setCorrErr(null); void m.run({ decision, correction: c }); } catch { setCorrErr("Correction must be valid JSON (partial attribution)."); }
    } else void m.run({ decision });
  };
  return (
    <Card title="Attribution" right={<span className="flex gap-1"><Badge tone={a.confidence === "high" ? "green" : a.confidence === "insufficient_evidence" ? "red" : "amber"}>confidence: {a.confidence}</Badge><Badge>{a.status}</Badge><Badge tone="purple">adapter: {a.reasoning_adapter}</Badge></span>}>
      {a.injection_flags.length > 0 && (
        <div role="alert" className="mb-2 rounded border border-red-300 bg-red-50 p-2 text-sm text-red-800 dark:border-red-600 dark:bg-red-950 dark:text-red-200">
          <b>Prompt-injection suspected in untrusted data (ignored):</b>
          <ul className="list-disc pl-5">{a.injection_flags.map((f, i) => <li key={i}><code>{f.source}</code>: “{f.excerpt}”</li>)}</ul>
        </div>
      )}
      <dl className="grid grid-cols-[8rem_1fr] gap-y-0.5 text-sm">
        <dt className="text-slate-600 dark:text-slate-400">Object</dt><dd>{a.object_kind}/{a.object_name}</dd>
        <dt className="text-slate-600 dark:text-slate-400">Field</dt><dd>{a.field}: <code className="text-red-700 dark:text-red-300">{a.previous_value}</code> → <code className="text-green-700 dark:text-green-300">{a.current_value}</code></dd>
        <dt className="text-slate-600 dark:text-slate-400">Change</dt><dd><code>{a.change_event}</code> via {a.change_source}</dd>
        <dt className="text-slate-600 dark:text-slate-400">Author / time</dt><dd>{a.author} · {fmt(a.changed_at)}</dd>
      </dl>
      <p className="mt-2 text-sm">{a.narrative}</p>
      <table className="mt-2 w-full text-sm">
        <caption className="text-left text-xs text-slate-600 dark:text-slate-400">Evidence</caption>
        <thead><tr className="text-left text-slate-600 dark:text-slate-400"><th scope="col">Label</th><th scope="col">Kind</th><th scope="col">Ref</th><th scope="col">Summary</th></tr></thead>
        <tbody>{a.evidence.map((e) => <tr key={e.id}><td><Badge tone={LABEL_TONE[e.label]}>{e.label}</Badge></td><td>{e.kind}</td><td><code>{e.ref}</code></td><td>{e.summary}</td></tr>)}</tbody>
      </table>
      {a.ruled_out.length > 0 && (
        <div className="mt-2 text-sm"><span className="text-xs text-slate-600 dark:text-slate-400">Ruled out</span>
          <ul className="list-disc pl-5">{a.ruled_out.map((r, i) => <li key={i}><b>{r.candidate}</b>: {r.reason}</li>)}</ul></div>
      )}
      <form className="mt-3 space-y-2 border-t border-slate-200 dark:border-slate-800 pt-2" onSubmit={(e) => e.preventDefault()}>
        <label className="block text-xs text-slate-600 dark:text-slate-400">Reason (required)<input className={inputCls} value={reason} onChange={(e) => setReason(e.target.value)} /></label>
        <label className="block text-xs text-slate-600 dark:text-slate-400">Correction JSON (for correct), e.g. {`{"field":"x"}`}<textarea className={inputCls} rows={2} value={corr} onChange={(e) => setCorr(e.target.value)} /></label>
        {corrErr && <p className="text-sm text-red-700 dark:text-red-300">{corrErr}</p>}
        <div className="flex gap-2">
          <Btn tone="green" pending={m.pending} disabled={!reason} onClick={() => send("confirm")}>Confirm</Btn>
          <Btn tone="red" pending={m.pending} disabled={!reason} onClick={() => send("decline")}>Decline</Btn>
          <Btn tone="blue" pending={m.pending} disabled={!reason || !corr} onClick={() => send("correct")}>Correct</Btn>
        </div>
        <ErrorBox error={m.error} />
      </form>
    </Card>
  );
}
