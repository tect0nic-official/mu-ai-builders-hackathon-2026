"use client";
import { Arrow } from "@/components/Icon";
import Link from "next/link";
import { useState } from "react";
import { useI18n } from "@/lib/i18n";
import { api, paths } from "@/lib/api";
import { useMutation } from "@/lib/hooks";
import type { Attribution, BlastRadius, Incident, Indicator, SLOEval, Verification } from "@/lib/types";
import { Badge, Btn, Card, ErrorBox, Hash, Scroll, dim, fmt, inputCls, num, pct } from "./ui";

export function BudgetCard({ ind, inc }: { ind: Indicator; inc: Incident }) {
  const { t } = useI18n();
  const c = inc.closure;
  return (
    <Card title={t("sec.errorBudget")}>
      <dl className="grid grid-cols-[9rem_1fr] sm:grid-cols-[13rem_1fr] gap-y-0.5 text-sm [&_dd]:min-w-0 [&_dd]:break-words">
        <dt className={dim}>{t("bud.remaining")}</dt><dd>{ind.budget_remaining_fraction == null ? t("bud.olderIncident") : `${pct(ind.budget_remaining_fraction, 1)} · ${num(ind.budget_remaining_minutes, 1)} min`}</dd>
        <dt className={dim}>{t("bud.consumed")}</dt><dd>{pct(ind.budget_consumed_fraction, 1)}{ind.budget_consumed_minutes != null && ` · ${num(ind.budget_consumed_minutes, 1)} min`}</dd>
        <dt className={dim}>{t("bud.total")}</dt><dd>{ind.budget_total_minutes != null ? `${num(ind.budget_total_minutes, 1)} min / ${ind.budget_period_minutes ?? "?"} min` : t("bud.na")}</dd>
        {c && <><dt className={dim}>{t("bud.atClosure")} {num(c.duration_minutes, 1)} min)</dt><dd>{t("bud.consumedWord")} {pct(c.budget_consumed_fraction, 1)} · {num(c.budget_consumed_minutes, 1)} min; {t("bud.remainingWord")} {pct(c.budget_remaining_fraction, 1)} · {num(c.budget_remaining_minutes, 1)} min</dd></>}
      </dl>
      {inc.severity_reason && <p className="mt-2 text-sm"><b>{t("bud.severityReason")}:</b> {inc.severity_reason}</p>}
      {ind.ladder_assumption && <p className="mt-1 text-sm"><Badge tone="purple">{t("bud.ladderAssumption")}: {ind.ladder_assumption}</Badge> <span className={dim}>{ind.ladder_assumption_note}</span></p>}
      {ind.ladder.some((x) => x.long_assumed || x.short_assumed) && (
        <ul className="mt-1 text-xs">{ind.ladder.filter((x) => x.long_assumed || x.short_assumed).map((x) => <li key={x.tier}>T{x.tier}: <Badge tone="amber">{t("bud.assumed")}</Badge> {x.long_assumed && `${t("bud.longWindow")} `}{x.short_assumed && `${t("bud.shortWindow")} `}{t("bud.extrapolated")}{x.action ? ` · ${t("slo.action")} ${x.action}` : ""}</li>)}</ul>
      )}
      {inc.recurrence_of && <p className="mt-2 text-sm"><Badge tone="orange">{t("bud.recurrence")}</Badge> <Link className="text-blue-700 underline dark:text-sky-400" href={`/incidents/${encodeURIComponent(inc.recurrence_of)}`}>{inc.recurrence_of}</Link></p>}
    </Card>
  );
}

export function SloEvalCard({ e }: { e?: SLOEval }) {
  const { t } = useI18n();
  if (!e) return null;
  return (
    <Card title={t("sec.sloEval")} right={<Badge>{e.budgeting_method}</Badge>}>
      <p className={`text-xs ${dim}`}>{fmt(e.start)} – {fmt(e.end)} · {e.points} {t("slo.counterPoints")} · {t("ind.objective")} {pct(e.objective, 3)}</p>
      {(e.alerts ?? []).length > 0 && <ul className="mt-1 text-sm">{e.alerts.map((a, i) => <li key={i}><Badge tone={a.kind === "burn" ? "red" : "amber"}>{a.kind}</Badge> {a.sli}{a.tier != null ? ` T${a.tier}` : ""}: {a.message}</li>)}</ul>}
      {(e.slis ?? []).map((s) => (
        <Scroll><table key={s.name + (s.key ?? "")} className="tbl">
          <caption className="text-left text-xs"><b>{s.name}</b> <Badge tone={s.kind === "latency" ? "blue" : s.kind === "merchant" ? "purple" : "gray"}>{s.kind}{s.key ? `:${s.key}` : ""}</Badge> <span className={dim}>{s.errors}/{s.events} {t("slo.bad")}</span></caption>
          <thead><tr><th scope="col">{t("col.tier")}</th><th scope="col">{t("col.long")}</th><th scope="col">{t("col.short")}</th><th scope="col">{t("col.state")}</th></tr></thead>
          <tbody>{s.tiers.map((t) => <tr key={t.tier}><th scope="row">T{t.tier} {t.factor}x</th><td>{t.long} · {num(t.long_burn)}</td><td>{t.short} · {num(t.short_burn)}</td><td><Badge tone={t.state === "firing" ? "red" : t.state === "ok" ? "green" : "amber"}>{t.state}</Badge></td></tr>)}</tbody>
        </table></Scroll>
      ))}
      <div className="mt-2 grid gap-2 text-sm md:grid-cols-2">
        <div><h3 className={`text-xs ${dim}`}>{t("slo.noDataGaps")}</h3>{(e.gaps ?? []).length ? <ul className="list-disc pl-5">{e.gaps.map((g, i) => <li key={i}>{g.sli}: {fmt(g.start)} – {fmt(g.end)} ({g.points} pts)</li>)}</ul> : <p>{t("slo.none2")}</p>}</div>
        <div><h3 className={`text-xs ${dim}`}>{t("slo.counterResets")}</h3>{(e.resets ?? []).length ? <ul className="list-disc pl-5">{e.resets.map((r, i) => <li key={i}>{r.series} at {fmt(r.at)}: {r.before} <Arrow /> {r.after}</li>)}</ul> : <p>{t("slo.none2")}</p>}</div>
      </div>
      {(e.evidence_gaps ?? []).length > 0 && <p className="mt-1 text-sm"><b>{t("slo.evidenceGaps")}:</b> {e.evidence_gaps?.join("; ")}</p>}
    </Card>
  );
}

export function CandidatesCard({ a }: { a: Attribution | null }) {
  const { t } = useI18n();
  if (!a || (!a.ranked_candidates?.length && !a.sources_searched?.length && !a.discriminator && !a.applied_correction)) return null;
  const ac = a.applied_correction;
  return (
    <Card title={t("sec.candidates")}>
      {a.discriminator && <p className="mb-2 text-sm"><b>{t("cand.discriminator")}:</b> {a.discriminator}</p>}
      {a.ranked_candidates && a.ranked_candidates.length > 0 && (
        <Scroll><table className="tbl">
          <caption className="sr-only">{t("cand.ranked")}</caption>
          <thead><tr><th scope="col">#</th><th scope="col">{t("cand.candidate")}</th><th scope="col">{t("cand.source")}</th><th scope="col">{t("cand.score")}</th><th scope="col">{t("cand.verdict")}</th></tr></thead>
          <tbody>{a.ranked_candidates.map((c) => <tr key={c.rank + c.candidate} className="border-t border-slate-200 align-top dark:border-slate-800"><td>{c.rank}</td><td>{c.candidate}<br /><span className="text-xs"><Hash v={c.change_event} n={16} /></span>{c.author && <span className={`text-xs ${dim}`}> · {c.author}{c.author_kind ? ` (${c.author_kind})` : ""}</span>}</td><td>{c.change_source}</td><td>{num(c.score)}</td><td><Badge tone={c.verdict === "candidate" ? "blue" : "gray"}>{c.verdict}</Badge> {c.reason}</td></tr>)}</tbody>
        </table></Scroll>
      )}
      {a.sources_searched && a.sources_searched.length > 0 && (
        <ul className="mt-2 text-sm">{a.sources_searched.map((s) => <li key={s.source}><Badge tone={s.searched ? "green" : "gray"}>{s.searched ? t("cand.searched") : t("cand.notSearched")}</Badge> <b>{s.source}</b>: {s.found} {t("cand.found")}. {s.summary}</li>)}</ul>
      )}
      {ac && (
        <p className="mt-2 rounded border border-violet-200 bg-violet-50 p-2 text-sm text-slate-900 dark:border-violet-800 dark:bg-violet-950/60 dark:text-slate-100">
          <b>{t("cand.applied")}</b> {t("cand.from")} <Link className="text-blue-700 underline dark:text-sky-400" href={`/incidents/${encodeURIComponent(ac.source_incident)}`}>{ac.source_incident}</Link>: {ac.decision} {t("cand.by")} {ac.actor}, {t("cand.confidence")} {ac.effect} {ac.from_confidence} <Arrow /> {ac.to_confidence}{ac.corrected_to ? ` (${t("cand.correctedTo")} ${ac.corrected_to})` : ""}{ac.reason ? `. ${ac.reason}` : ""}
        </p>
      )}
    </Card>
  );
}

export function BlastExtras({ b }: { b: BlastRadius | null }) {
  const { t } = useI18n();
  if (!b || (!b.affected_routes?.length && !b.retry_counters && b.user_visible_requests == null)) return null;
  const r = b.retry_counters;
  return (
    <Card title={t("sec.blastDetail")}>
      <dl className="grid grid-cols-[7rem_1fr] sm:grid-cols-[10rem_1fr] gap-y-0.5 text-sm [&_dd]:min-w-0 [&_dd]:break-words">
        {b.affected_routes && <><dt className={dim}>{t("blast.routes")}</dt><dd>{b.affected_routes.join(", ") || t("blast.none")}</dd></>}
        {b.affected_pods && <><dt className={dim}>{t("blast.pods")}</dt><dd>{b.affected_pods.join(", ") || t("blast.none")}</dd></>}
        {b.user_visible_requests != null && <><dt className={dim}>{t("blast.userShort")}</dt><dd>{b.user_visible_errors ?? 0} {t("blast.errorsWord")} / {b.user_visible_requests} {t("blast.requestsWord")}</dd></>}
        {r && <><dt className={dim}>{t("blast.retryCounters")}</dt><dd>{t("blast.attempts")} {r.attempts}, {t("blast.retries")} {r.retries}, {t("blast.requestsWord")} {r.requests}, {t("blast.amplification")} {num(r.amplification)}x</dd></>}
      </dl>
    </Card>
  );
}

export function MeasuredCard({ v, inc }: { v: Verification | null; inc: Incident }) {
  const { t } = useI18n();
  const held = inc.plans.filter((p) => p.hold);
  if (!v && held.length === 0) return null;
  const m = v?.measured;
  return (
    <Card title={t("sec.measured")} right={v?.source && <Badge tone={v.source === "override" ? "amber" : "green"}>{v.source === "override" ? `${t("meas.override")}: ${(v.overrides ?? []).join(", ")}` : t("meas.measured")}</Badge>}>
      {m ? (
        <dl className="grid grid-cols-[8rem_1fr] sm:grid-cols-[11rem_1fr] gap-y-0.5 text-sm [&_dd]:min-w-0 [&_dd]:break-words">
          <dt className={dim}>{t("ind.window")}</dt><dd>{m.window} ({fmt(m.window_start)} – {fmt(m.window_end)}) · {m.evaluator}</dd>
          <dt className={dim}>{t("meas.requestsErrors")}</dt><dd>{m.requests} / {m.errors} ({t("meas.upstream")} {m.upstream_errors})</dd>
          <dt className={dim}>{t("meas.rate")}</dt><dd>{pct(m.user_visible_error_rate)} {t("meas.vsAllowed")} {pct(m.allowed_error_rate)} ({t("ind.objective")} {pct(m.objective, 3)})</dd>
          <dt className={dim}>{t("col.burn")}</dt><dd>{num(m.burn_rate)}x{m.no_data && ` · ${t("meas.noData")}`}</dd>
          {m.breached_slis && m.breached_slis.length > 0 && <><dt className={dim}>{t("meas.breached")}</dt><dd>{m.breached_slis.join(", ")}</dd></>}
          <dt className={dim}>{t("meas.causeEvidence")}</dt><dd>{m.cause_evidence}</dd>
          <dt className={dim}>{t("meas.symptomEvidence")}</dt><dd>{m.symptom_evidence}</dd>
        </dl>
      ) : <p className={`text-sm ${dim}`}>{t("meas.noValues")}</p>}
      {v?.metastable && <p className="mt-2 text-sm"><Badge tone="amber">{t("meas.metastable")}</Badge> {t("meas.metastableNote")}</p>}
      {held.map((p) => <p key={p.id} className="mt-2 rounded border border-amber-300 bg-amber-50 p-2 text-sm text-slate-900 dark:border-amber-700 dark:bg-amber-950/60 dark:text-slate-100"><b>{t("meas.held")}</b> <Hash v={p.id} /> ({p.status}): {p.actions.map((x) => `${x.kind} ${x.target}${x.hold_minutes ? ` hold ${x.hold_minutes}m` : ""} [${x.state}]`).join("; ")}. {t("meas.heldNote")}</p>)}
    </Card>
  );
}

export function ReopenCard({ id, inc, onChange }: { id: string; inc: Incident; onChange: () => void }) {
  const { t } = useI18n();
  const [reason, setReason] = useState("");
  const m = useMutation((arg: { reason: string }, key) => api.post<Incident>(paths.reopen(id), arg, key), onChange);
  const can = inc.status === "RESOLVED" || inc.status === "ESCALATED";
  return (
    <Card title={t("sec.reopen")}>
      {(inc.reopens ?? []).length > 0 && <ul className="mb-2 text-sm">{inc.reopens?.map((r, i) => <li key={i}>{fmt(r.at)} {t("reopen.by")} {r.by} (from {r.from}): {r.reason}</li>)}</ul>}
      <div className="flex flex-wrap gap-2">
        <input aria-label={t("reopen.aria")} placeholder={t("reopen.reasonReq")} className={inputCls} value={reason} onChange={(e) => setReason(e.target.value)} />
        <Btn tone="blue" pending={m.pending} disabled={!can || !reason} title={can ? t("sec.reopen") : t("reopen.onlyHint")} onClick={() => void m.run({ reason })}>{t("sec.reopen")}</Btn>
      </div>
      <ErrorBox error={m.error} />
      <p className="mt-2 text-sm"><Link className="text-blue-700 underline dark:text-sky-400" href={`/incidents/${encodeURIComponent(id)}/review`}>{t("reopen.review")}</Link></p>
    </Card>
  );
}

export function DedupCard({ inc }: { inc: Incident }) {
  const { t } = useI18n();
  const a = inc.attribution;
  const syms = inc.symptoms ?? [];
  const gaps = a?.missing_evidence ?? [];
  if (syms.length === 0 && gaps.length === 0) return null;
  return (
    <Card title={t("dedup.title")} right={<Badge>{inc.observations_total ?? 0} <Arrow /> {syms.length}</Badge>}>
      {syms.length > 0 && <p className={`text-xs ${dim}`}>{inc.observations_total ?? 0} {t("dedup.summary")} ({inc.deduplicated ?? 0} {t("dedup.merged")})</p>}
      <ul className="mt-1 text-sm">
        {syms.map((s, i) => <li key={i}><Badge tone={s.primary ? "red" : "gray"}>{s.primary ? t("dedup.cause") : t("dedup.symptom")}</Badge> {s.service} · {s.kind} × {s.count}</li>)}
      </ul>
      {gaps.length > 0 && (
        <div className="mt-2 text-sm">
          <p><Badge tone="amber">{t("dedup.evidenceInsufficient")}</Badge> {a?.history_rewritten && <Badge tone="orange">{t("dedup.rewritten")}</Badge>}</p>
          <p className="mt-1"><b>{t("dedup.missing")}:</b></p>
          <ul className="list-disc pl-5">{gaps.map((g, i) => <li key={i}><b>{g.kind}</b>: {g.detail}</li>)}</ul>
        </div>
      )}
    </Card>
  );
}
