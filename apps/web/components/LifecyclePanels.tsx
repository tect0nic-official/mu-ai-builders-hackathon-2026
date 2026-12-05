"use client";
import { ArrowRight } from "lucide-react";
import type { ReactNode } from "react";
import { useState } from "react";
import { api, paths } from "@/lib/api";
import { useMutation } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { BlastRadius, HistoryEvent, Incident } from "@/lib/types";
import { Badge, Btn, Card, ErrorBox, fmt, inputCls, pct, Scroll, type Tone } from "./ui";

export function BlastCard({ b }: { b: BlastRadius | null }) {
  const { t } = useI18n();
  if (!b) return <Card title={t("sec.blast")}><p className="text-sm text-slate-600 dark:text-slate-400">{t("empty.blast")}</p></Card>;
  return (
    <Card title={t("sec.blast")} right={<Badge tone={b.user_visible ? "red" : "green"}>{b.user_visible ? t("blast.userVisibleBadge") : t("blast.internalOnly")}</Badge>}>
      <dl className="grid grid-cols-[7rem_1fr] sm:grid-cols-[10rem_1fr] gap-y-0.5 text-sm [&_dd]:min-w-0 [&_dd]:break-words">
        <dt className="text-slate-600 dark:text-slate-400">{t("blast.services")}</dt><dd>{b.affected_services.join(", ")}</dd>
        <dt className="text-slate-600 dark:text-slate-400">{t("blast.internal")}</dt><dd>{pct(b.internal_error_rate)}</dd>
        <dt className="text-slate-600 dark:text-slate-400">{t("blast.userVisible")}</dt><dd>{pct(b.user_visible_error_rate)}</dd>
        <dt className="text-slate-600 dark:text-slate-400">{t("blast.retry")}</dt><dd>{b.retry_amplification.toFixed(2)}x</dd>
        {b.affected_pods && <><dt className="text-slate-600 dark:text-slate-400">{t("blast.pods")}</dt><dd>{b.affected_pods.join(", ")}</dd></>}
      </dl>
    </Card>
  );
}

export function VerificationCard({ id, inc, onChange }: { id: string; inc: Incident; onChange: () => void }) {
  const { t } = useI18n();
  const [cause, setCause] = useState(false);
  const [symptom, setSymptom] = useState(false);
  const [notes, setNotes] = useState("");
  const [summary, setSummary] = useState("");
  const canVerify = inc.status === "EXECUTING" || inc.status === "VERIFYING";
  const canClose = (inc.status === "VERIFYING" || inc.status === "RESOLVED") && !!summary;
  const v = useMutation((arg: { cause_removed: boolean; symptom_resolved: boolean; notes: string }, key) => api.post<Incident>(paths.verification(id), arg, key), onChange);
  const c = useMutation((arg: { summary: string }, key) => api.post<Incident>(paths.closure(id), arg, key), onChange);
  const tk = useMutation((_: null, key) => api.post<Incident>(paths.takeover(id), {}, key), onChange);
  return (
    <Card title={t("sec.verification")}>
      {inc.verification && <p className="mb-2 text-sm">{t("ver.recorded")}: <b>cause_removed</b> <Badge tone={inc.verification.cause_removed ? "green" : "red"}>{String(inc.verification.cause_removed)}</Badge> <b>symptom_resolved</b> <Badge tone={inc.verification.symptom_resolved ? "green" : "red"}>{String(inc.verification.symptom_resolved)}</Badge> · {fmt(inc.verification.at)}</p>}
      <form className="space-y-1" onSubmit={(e) => e.preventDefault()}>
        <label className="flex gap-2 text-sm"><input type="checkbox" checked={cause} disabled={!canVerify} onChange={(e) => setCause(e.target.checked)} />{t("ver.causeRemoved")}</label>
        <label className="flex gap-2 text-sm"><input type="checkbox" checked={symptom} disabled={!canVerify} onChange={(e) => setSymptom(e.target.checked)} />{t("ver.symptomResolved")}</label>
        <input aria-label={t("ver.notes")} placeholder={t("ver.notes")} className={inputCls} value={notes} onChange={(e) => setNotes(e.target.value)} />
        <Btn tone="green" pending={v.pending} disabled={!canVerify} onClick={() => void v.run({ cause_removed: cause, symptom_resolved: symptom, notes })}>{t("btn.recordVerification")}</Btn>
        {!canVerify && <p className="text-xs text-slate-500 dark:text-slate-400">{t("ver.recordDisabledHint")}</p>}
        <ErrorBox error={v.error} />
      </form>
      <form className="mt-3 space-y-1 border-t border-slate-200 dark:border-slate-800 pt-2" onSubmit={(e) => e.preventDefault()}>
        <input aria-label={t("ver.closureSummary")} placeholder={t("ver.closureSummary")} className={inputCls} value={summary} onChange={(e) => setSummary(e.target.value)} />
        <div className="flex flex-wrap gap-2">
          <Btn tone="blue" pending={c.pending} disabled={!canClose} onClick={() => void c.run({ summary })}>{t("btn.closeIncident")}</Btn>
          <Btn tone="red" pending={tk.pending} onClick={() => void tk.run(null)}>{t("btn.takeover")}</Btn>
        </div>
        {inc.status !== "VERIFYING" && inc.status !== "RESOLVED" && <p className="text-xs text-slate-500 dark:text-slate-400">{t("ver.closeDisabledHint")}</p>}
        <ErrorBox error={c.error} />
        <ErrorBox error={tk.error} />
      </form>
    </Card>
  );
}

const EVENT_LABELS: Record<string, string> = {
  state_changed: "Status changed",
  incident_detected: "Detected",
  indicator_computed: "Indicator computed",
  cause_attributed: "Cause attributed",
  stage_stopped: "Stage stopped",
  incident_resolved: "Resolved",
  incident_reopened: "Reopened",
  incident_status_set: "Status set",
  action_executed: "Action executed",
};
const eventLabel = (type: string) => {
  const known = EVENT_LABELS[type];
  if (known) return known;
  const s = type.replace(/_/g, " ");
  return s.charAt(0).toUpperCase() + s.slice(1);
};
const EVENT_TONES: Record<string, Tone> = { state_changed: "blue", incident_resolved: "green", incident_reopened: "amber", incident_status_set: "blue" };

const str = (v: unknown) => (v == null ? "" : String(v));
const n1 = (v: unknown) => (typeof v === "number" && isFinite(v) ? (Math.round(v * 10) / 10).toString() : str(v) || "?");
const pct1 = (v: unknown) => (typeof v === "number" && isFinite(v) ? n1(v * 100) : str(v) || "?");
const clip = (s: string, n = 60) => (s.length > n ? `${s.slice(0, n - 1)}…` : s);

function details(e: HistoryEvent): ReactNode {
  const p = e.payload ?? {};
  switch (e.type) {
    case "state_changed": {
      const from = str(p.from);
      return <span className="inline-flex flex-wrap items-center gap-1">{str(p.field)}: {from && <span>{from}</span>}<ArrowRight size={12} aria-hidden /><span>{str(p.to)}</span></span>;
    }
    case "incident_detected":
      return `scenario ${str(p.scenario)} · ${str(p.severity)} · ${str(p.autonomy)}`;
    case "indicator_computed":
      return `burn ${n1(p.burn_rate)}×, err ${pct1(p.raw_error_rate)}%, budget used ${pct1(p.budget_consumed_fraction)}%`;
    case "cause_attributed": {
      const obj = str(p.object), field = str(p.field);
      const loc = [obj, field].filter((x) => x && x !== "/").join(" ");
      return <>{`confidence ${str(p.confidence)} · adapter ${str(p.adapter)}`}{loc && ` · ${loc}`}{typeof p.degraded === "string" && p.degraded !== "" && <> <Badge tone="amber" title={p.degraded}>degraded</Badge></>}</>;
    }
    case "stage_stopped":
      return `${str(p.stage)} stopped: ${str(p.reason)}`;
    case "incident_resolved":
    case "incident_reopened":
    case "incident_status_set":
      if (typeof p.note === "string" && p.note) return p.note;
      if (p.from_status || p.to) return `${str(p.from_status)} → ${str(p.to)}`;
      break;
  }
  const pairs = Object.entries(p).filter(([, v]) => ["string", "number", "boolean"].includes(typeof v)).slice(0, 4);
  if (pairs.length === 0) return "—";
  return pairs.map(([k, v]) => `${k}: ${clip(String(v))}`).join(" · ");
}

export function HistoryCard({ events }: { events: HistoryEvent[] }) {
  const { t } = useI18n();
  return (
    <Card title={t("sec.history")}>
      {events.length === 0 ? <p className="text-sm text-slate-600 dark:text-slate-400">{t("empty.events")}</p> : (
        <Scroll><table className="tbl">
          <thead><tr><th>{t("col.time")}</th><th>{t("col.event")}</th><th>{t("col.actor")}</th><th>{t("col.details")}</th></tr></thead>
          <tbody>
            {events.map((e) => (
              <tr key={e.id}>
                <td className="whitespace-nowrap"><time dateTime={e.at}>{fmt(e.at)}</time></td>
                <td>{EVENT_TONES[e.type] ? <Badge tone={EVENT_TONES[e.type]}>{eventLabel(e.type)}</Badge> : eventLabel(e.type)}</td>
                <td><span className="mr-1.5">{e.actor}</span><Badge tone="gray" title="API instance that handled this">{e.instance_id}</Badge></td>
                <td className="break-words">{details(e)}</td>
              </tr>
            ))}
          </tbody>
        </table></Scroll>
      )}
    </Card>
  );
}
