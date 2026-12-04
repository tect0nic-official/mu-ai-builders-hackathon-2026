"use client";
import { useState } from "react";
import { api, paths } from "@/lib/api";
import { useMutation } from "@/lib/hooks";
import type { BlastRadius, HistoryEvent, Incident } from "@/lib/types";
import { Badge, Btn, Card, ErrorBox, fmt, inputCls, pct } from "./ui";

export function BlastCard({ b }: { b: BlastRadius | null }) {
  if (!b) return <Card title="Blast radius"><p className="text-sm text-slate-600 dark:text-slate-400">Not computed.</p></Card>;
  return (
    <Card title="Blast radius" right={<Badge tone={b.user_visible ? "red" : "green"}>{b.user_visible ? "user-visible" : "internal only"}</Badge>}>
      <dl className="grid grid-cols-[10rem_1fr] gap-y-0.5 text-sm">
        <dt className="text-slate-600 dark:text-slate-400">Services</dt><dd>{b.affected_services.join(", ")}</dd>
        <dt className="text-slate-600 dark:text-slate-400">Internal err rate</dt><dd>{pct(b.internal_error_rate)}</dd>
        <dt className="text-slate-600 dark:text-slate-400">User-visible rate</dt><dd>{pct(b.user_visible_error_rate)}</dd>
        <dt className="text-slate-600 dark:text-slate-400">Retry amplification</dt><dd>{b.retry_amplification.toFixed(2)}x</dd>
        {b.affected_pods && <><dt className="text-slate-600 dark:text-slate-400">Pods</dt><dd>{b.affected_pods.join(", ")}</dd></>}
      </dl>
    </Card>
  );
}

export function VerificationCard({ id, inc, onChange }: { id: string; inc: Incident; onChange: () => void }) {
  const [cause, setCause] = useState(false);
  const [symptom, setSymptom] = useState(false);
  const [notes, setNotes] = useState("");
  const [summary, setSummary] = useState("");
  const v = useMutation((arg: { cause_removed: boolean; symptom_resolved: boolean; notes: string }, key) => api.post<Incident>(paths.verification(id), arg, key), onChange);
  const c = useMutation((arg: { summary: string }, key) => api.post<Incident>(paths.closure(id), arg, key), onChange);
  const t = useMutation((_: null, key) => api.post<Incident>(paths.takeover(id), {}, key), onChange);
  return (
    <Card title="Verification, closure, takeover">
      {inc.verification && <p className="mb-2 text-sm">Recorded: cause removed <Badge tone={inc.verification.cause_removed ? "green" : "red"}>{String(inc.verification.cause_removed)}</Badge> symptom resolved <Badge tone={inc.verification.symptom_resolved ? "green" : "red"}>{String(inc.verification.symptom_resolved)}</Badge> at {fmt(inc.verification.at)}</p>}
      <form className="space-y-1" onSubmit={(e) => e.preventDefault()}>
        <label className="flex gap-2 text-sm"><input type="checkbox" checked={cause} onChange={(e) => setCause(e.target.checked)} />Cause removed (the bad change is reverted/fixed)</label>
        <label className="flex gap-2 text-sm"><input type="checkbox" checked={symptom} onChange={(e) => setSymptom(e.target.checked)} />Symptom resolved (user-visible error rate back within SLO)</label>
        <input aria-label="Verification notes" placeholder="notes" className={inputCls} value={notes} onChange={(e) => setNotes(e.target.value)} />
        <Btn tone="green" pending={v.pending} onClick={() => void v.run({ cause_removed: cause, symptom_resolved: symptom, notes })}>Record verification</Btn>
        <ErrorBox error={v.error} />
      </form>
      <form className="mt-3 space-y-1 border-t border-slate-200 dark:border-slate-800 pt-2" onSubmit={(e) => e.preventDefault()}>
        <input aria-label="Closure summary" placeholder="closure summary" className={inputCls} value={summary} onChange={(e) => setSummary(e.target.value)} />
        <div className="flex gap-2">
          <Btn tone="blue" pending={c.pending} disabled={!summary} onClick={() => void c.run({ summary })}>Close incident</Btn>
          <Btn tone="red" pending={t.pending} onClick={() => void t.run(null)}>Human takeover (L0)</Btn>
        </div>
        <ErrorBox error={c.error} />
        <ErrorBox error={t.error} />
      </form>
    </Card>
  );
}

export function HistoryCard({ events }: { events: HistoryEvent[] }) {
  return (
    <Card title="History">
      <ol className="space-y-1 text-sm">
        {events.map((e) => (
          <li key={e.id} className="flex flex-wrap gap-x-2 border-l-2 border-slate-300 dark:border-slate-700 pl-2">
            <time dateTime={e.at} className="text-slate-600 dark:text-slate-400">{fmt(e.at)}</time>
            <b>{e.type}</b><span>{e.actor}</span><Badge tone="gray" title="API instance that handled this">{e.instance_id}</Badge>
            {Object.keys(e.payload).length > 0 && <code className="text-xs text-slate-500 dark:text-slate-400">{JSON.stringify(e.payload)}</code>}
          </li>
        ))}
        {events.length === 0 && <li className="text-slate-600 dark:text-slate-400">No events.</li>}
      </ol>
    </Card>
  );
}
