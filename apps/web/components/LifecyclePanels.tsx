"use client";
import { useState } from "react";
import { api, paths } from "@/lib/api";
import { useMutation } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { BlastRadius, HistoryEvent, Incident } from "@/lib/types";
import { Badge, Btn, Card, ErrorBox, fmt, inputCls, pct } from "./ui";

export function BlastCard({ b }: { b: BlastRadius | null }) {
  const { t } = useI18n();
  if (!b) return <Card title={t("sec.blast")}><p className="text-sm text-slate-600 dark:text-slate-400">{t("empty.blast")}</p></Card>;
  return (
    <Card title={t("sec.blast")} right={<Badge tone={b.user_visible ? "red" : "green"}>{b.user_visible ? t("blast.userVisibleBadge") : t("blast.internalOnly")}</Badge>}>
      <dl className="grid grid-cols-[10rem_1fr] gap-y-0.5 text-sm">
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
        <div className="flex gap-2">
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

export function HistoryCard({ events }: { events: HistoryEvent[] }) {
  const { t } = useI18n();
  return (
    <Card title={t("sec.history")}>
      <ol className="space-y-1 text-sm">
        {events.map((e) => (
          <li key={e.id} className="flex flex-wrap gap-x-2 border-l-2 border-slate-300 dark:border-slate-700 pl-2">
            <time dateTime={e.at} className="text-slate-600 dark:text-slate-400">{fmt(e.at)}</time>
            <b>{e.type}</b><span>{e.actor}</span><Badge tone="gray" title="API instance that handled this">{e.instance_id}</Badge>
            {Object.keys(e.payload).length > 0 && <code className="text-xs text-slate-500 dark:text-slate-400">{JSON.stringify(e.payload)}</code>}
          </li>
        ))}
        {events.length === 0 && <li className="text-slate-600 dark:text-slate-400">{t("empty.events")}</li>}
      </ol>
    </Card>
  );
}
