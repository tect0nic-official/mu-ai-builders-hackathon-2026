"use client";
import Link from "next/link";
import { useState } from "react";
import { api, paths } from "@/lib/api";
import { useMutation } from "@/lib/hooks";
import type { Attribution, BlastRadius, Incident, Indicator, SLOEval, Verification } from "@/lib/types";
import { Badge, Btn, Card, ErrorBox, fmt, inputCls, pct } from "./ui";

const dim = "text-slate-600 dark:text-slate-400";
const num = (x: number | null | undefined, d = 2) => (x == null ? "n/a" : x.toFixed(d));

export function BudgetCard({ ind, inc }: { ind: Indicator; inc: Incident }) {
  const c = inc.closure;
  return (
    <Card title="Error budget">
      <dl className="grid grid-cols-[13rem_1fr] gap-y-0.5 text-sm">
        <dt className={dim}>Remaining</dt><dd>{ind.budget_remaining_fraction == null ? "n/a (older incident)" : `${pct(ind.budget_remaining_fraction, 1)} · ${num(ind.budget_remaining_minutes, 1)} min`}</dd>
        <dt className={dim}>Consumed (window)</dt><dd>{pct(ind.budget_consumed_fraction, 1)}{ind.budget_consumed_minutes != null && ` · ${num(ind.budget_consumed_minutes, 1)} min`}</dd>
        <dt className={dim}>Total budget</dt><dd>{ind.budget_total_minutes != null ? `${num(ind.budget_total_minutes, 1)} min over ${ind.budget_period_minutes ?? "?"} min period` : "n/a"}</dd>
        {c && <><dt className={dim}>At closure (duration {num(c.duration_minutes, 1)} min)</dt><dd>consumed {pct(c.budget_consumed_fraction, 1)} · {num(c.budget_consumed_minutes, 1)} min; remaining {pct(c.budget_remaining_fraction, 1)} · {num(c.budget_remaining_minutes, 1)} min</dd></>}
      </dl>
      {inc.severity_reason && <p className="mt-2 text-sm"><b>Severity reason:</b> {inc.severity_reason}</p>}
      {ind.ladder_assumption && <p className="mt-1 text-sm"><Badge tone="purple">ladder assumption: {ind.ladder_assumption}</Badge> <span className={dim}>{ind.ladder_assumption_note}</span></p>}
      {ind.ladder.some((t) => t.long_assumed || t.short_assumed) && (
        <ul className="mt-1 text-xs">{ind.ladder.filter((t) => t.long_assumed || t.short_assumed).map((t) => <li key={t.tier}>T{t.tier}: <Badge tone="amber">assumed</Badge> {t.long_assumed && "long window "}{t.short_assumed && "short window "}extrapolated beyond data{t.action ? ` · action ${t.action}` : ""}</li>)}</ul>
      )}
      {inc.recurrence_of && <p className="mt-2 text-sm"><Badge tone="orange">recurrence</Badge> of <Link className="text-blue-700 underline dark:text-sky-400" href={`/incidents/${encodeURIComponent(inc.recurrence_of)}`}>{inc.recurrence_of}</Link></p>}
    </Card>
  );
}

export function SloEvalCard({ e }: { e?: SLOEval }) {
  if (!e) return null;
  return (
    <Card title="SLO evaluation (72h counters)" right={<Badge>{e.budgeting_method}</Badge>}>
      <p className={`text-xs ${dim}`}>{fmt(e.start)} – {fmt(e.end)} · {e.points} points · objective {pct(e.objective, 3)}</p>
      {(e.alerts ?? []).length > 0 && <ul className="mt-1 text-sm">{e.alerts.map((a, i) => <li key={i}><Badge tone={a.kind === "burn" ? "red" : "amber"}>{a.kind}</Badge> {a.sli}{a.tier != null ? ` T${a.tier}` : ""}: {a.message}</li>)}</ul>}
      {(e.slis ?? []).map((s) => (
        <table key={s.name + (s.key ?? "")} className="mt-2 w-full text-sm">
          <caption className="text-left text-xs"><b>{s.name}</b> <Badge tone={s.kind === "latency" ? "blue" : s.kind === "merchant" ? "purple" : "gray"}>{s.kind}{s.key ? `:${s.key}` : ""}</Badge> <span className={dim}>{s.errors}/{s.events} bad</span></caption>
          <thead><tr className={`text-left ${dim}`}><th scope="col">Tier</th><th scope="col">Long</th><th scope="col">Short</th><th scope="col">State</th></tr></thead>
          <tbody>{s.tiers.map((t) => <tr key={t.tier}><th scope="row" className="text-left font-normal">T{t.tier} {t.factor}x</th><td>{t.long} · {num(t.long_burn)}</td><td>{t.short} · {num(t.short_burn)}</td><td><Badge tone={t.state === "firing" ? "red" : t.state === "ok" ? "green" : "amber"}>{t.state}</Badge></td></tr>)}</tbody>
        </table>
      ))}
      <div className="mt-2 grid gap-2 text-sm md:grid-cols-2">
        <div><h3 className={`text-xs ${dim}`}>No-data gaps (never interpolated)</h3>{(e.gaps ?? []).length ? <ul className="list-disc pl-5">{e.gaps.map((g, i) => <li key={i}>{g.sli}: {fmt(g.start)} – {fmt(g.end)} ({g.points} pts)</li>)}</ul> : <p>none</p>}</div>
        <div><h3 className={`text-xs ${dim}`}>Counter resets (restarts)</h3>{(e.resets ?? []).length ? <ul className="list-disc pl-5">{e.resets.map((r, i) => <li key={i}>{r.series} at {fmt(r.at)}: {r.before} → {r.after}</li>)}</ul> : <p>none</p>}</div>
      </div>
      {(e.evidence_gaps ?? []).length > 0 && <p className="mt-1 text-sm"><b>Evidence gaps:</b> {e.evidence_gaps?.join("; ")}</p>}
    </Card>
  );
}

export function CandidatesCard({ a }: { a: Attribution | null }) {
  if (!a || (!a.ranked_candidates?.length && !a.sources_searched?.length && !a.discriminator && !a.applied_correction)) return null;
  const ac = a.applied_correction;
  return (
    <Card title="Candidates and sources">
      {a.discriminator && <p className="mb-2 text-sm"><b>Discriminator:</b> {a.discriminator}</p>}
      {a.ranked_candidates && a.ranked_candidates.length > 0 && (
        <table className="w-full text-sm">
          <caption className="sr-only">Ranked candidates</caption>
          <thead><tr className={`text-left ${dim}`}><th scope="col">#</th><th scope="col">Candidate</th><th scope="col">Source</th><th scope="col">Score</th><th scope="col">Verdict / reason</th></tr></thead>
          <tbody>{a.ranked_candidates.map((c) => <tr key={c.rank + c.candidate} className="border-t border-slate-200 align-top dark:border-slate-800"><td>{c.rank}</td><td>{c.candidate}<br /><code className="text-xs">{c.change_event}</code>{c.author && <span className={`text-xs ${dim}`}> · {c.author}{c.author_kind ? ` (${c.author_kind})` : ""}</span>}</td><td>{c.change_source}</td><td>{c.score.toFixed(2)}</td><td><Badge tone={c.verdict === "candidate" ? "blue" : "gray"}>{c.verdict}</Badge> {c.reason}</td></tr>)}</tbody>
        </table>
      )}
      {a.sources_searched && a.sources_searched.length > 0 && (
        <ul className="mt-2 text-sm">{a.sources_searched.map((s) => <li key={s.source}><Badge tone={s.searched ? "green" : "gray"}>{s.searched ? "searched" : "not searched"}</Badge> <b>{s.source}</b>: {s.found} found. {s.summary}</li>)}</ul>
      )}
      {ac && (
        <p className="mt-2 rounded border border-violet-200 bg-violet-50 p-2 text-sm text-slate-900 dark:border-violet-800 dark:bg-violet-950/60 dark:text-slate-100">
          <b>Applied correction</b> from <Link className="text-blue-700 underline dark:text-sky-400" href={`/incidents/${encodeURIComponent(ac.source_incident)}`}>{ac.source_incident}</Link>: {ac.decision} by {ac.actor}, confidence {ac.effect} {ac.from_confidence} → {ac.to_confidence}{ac.corrected_to ? ` (corrected to ${ac.corrected_to})` : ""}{ac.reason ? `. ${ac.reason}` : ""}
        </p>
      )}
    </Card>
  );
}

export function BlastExtras({ b }: { b: BlastRadius | null }) {
  if (!b || (!b.affected_routes?.length && !b.retry_counters && b.user_visible_requests == null)) return null;
  const r = b.retry_counters;
  return (
    <Card title="Blast radius detail">
      <dl className="grid grid-cols-[10rem_1fr] gap-y-0.5 text-sm">
        {b.affected_routes && <><dt className={dim}>Routes</dt><dd>{b.affected_routes.join(", ") || "none"}</dd></>}
        {b.affected_pods && <><dt className={dim}>Pods</dt><dd>{b.affected_pods.join(", ") || "none"}</dd></>}
        {b.user_visible_requests != null && <><dt className={dim}>User-visible</dt><dd>{b.user_visible_errors ?? 0} errors / {b.user_visible_requests} requests</dd></>}
        {r && <><dt className={dim}>Retry counters</dt><dd>attempts {r.attempts}, retries {r.retries}, requests {r.requests}, amplification {r.amplification.toFixed(2)}x</dd></>}
      </dl>
    </Card>
  );
}

export function MeasuredCard({ v, inc }: { v: Verification | null; inc: Incident }) {
  const held = inc.plans.filter((p) => p.hold);
  if (!v && held.length === 0) return null;
  const m = v?.measured;
  return (
    <Card title="Measured verification" right={v?.source && <Badge tone={v.source === "override" ? "amber" : "green"}>{v.source === "override" ? `OVERRIDE: ${(v.overrides ?? []).join(", ")}` : "measured"}</Badge>}>
      {m ? (
        <dl className="grid grid-cols-[11rem_1fr] gap-y-0.5 text-sm">
          <dt className={dim}>Window</dt><dd>{m.window} ({fmt(m.window_start)} – {fmt(m.window_end)}) · {m.evaluator}</dd>
          <dt className={dim}>Requests / errors</dt><dd>{m.requests} / {m.errors} (upstream errors {m.upstream_errors})</dd>
          <dt className={dim}>User-visible rate</dt><dd>{pct(m.user_visible_error_rate)} vs allowed {pct(m.allowed_error_rate)} (objective {pct(m.objective, 3)})</dd>
          <dt className={dim}>Burn</dt><dd>{m.burn_rate.toFixed(2)}x{m.no_data && " · NO DATA"}</dd>
          {m.breached_slis && m.breached_slis.length > 0 && <><dt className={dim}>Breached SLIs</dt><dd>{m.breached_slis.join(", ")}</dd></>}
          <dt className={dim}>Cause evidence</dt><dd>{m.cause_evidence}</dd>
          <dt className={dim}>Symptom evidence</dt><dd>{m.symptom_evidence}</dd>
        </dl>
      ) : <p className={`text-sm ${dim}`}>No measured values recorded.</p>}
      {v?.metastable && <p className="mt-2 text-sm"><Badge tone="amber">metastable</Badge> cause removed but symptom persists.</p>}
      {held.map((p) => <p key={p.id} className="mt-2 rounded border border-amber-300 bg-amber-50 p-2 text-sm text-slate-900 dark:border-amber-700 dark:bg-amber-950/60 dark:text-slate-100"><b>Held shed_load plan</b> <code>{p.id}</code> ({p.status}): {p.actions.map((x) => `${x.kind} ${x.target}${x.hold_minutes ? ` hold ${x.hold_minutes}m` : ""} [${x.state}]`).join("; ")}. Approval required; closure blocked until symptom measured resolved.</p>)}
    </Card>
  );
}

export function ReopenCard({ id, inc, onChange }: { id: string; inc: Incident; onChange: () => void }) {
  const [reason, setReason] = useState("");
  const m = useMutation((arg: { reason: string }, key) => api.post<Incident>(paths.reopen(id), arg, key), onChange);
  const can = inc.status === "RESOLVED" || inc.status === "ESCALATED";
  return (
    <Card title="Reopen">
      {(inc.reopens ?? []).length > 0 && <ul className="mb-2 text-sm">{inc.reopens?.map((r, i) => <li key={i}>{fmt(r.at)} by {r.by} (from {r.from}): {r.reason}</li>)}</ul>}
      <div className="flex gap-2">
        <input aria-label="Reopen reason" placeholder="reason (required)" className={inputCls} value={reason} onChange={(e) => setReason(e.target.value)} />
        <Btn tone="blue" pending={m.pending} disabled={!can || !reason} title={can ? "Reopen" : "Only RESOLVED or ESCALATED incidents can be reopened"} onClick={() => void m.run({ reason })}>Reopen</Btn>
      </div>
      <ErrorBox error={m.error} />
      <p className="mt-2 text-sm"><Link className="text-blue-700 underline dark:text-sky-400" href={`/incidents/${encodeURIComponent(id)}/review`}>Post-incident review</Link></p>
    </Card>
  );
}
