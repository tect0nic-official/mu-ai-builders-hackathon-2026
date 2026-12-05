"use client";
import { Arrow } from "@/components/Icon";
import { useState } from "react";
import { api, paths } from "@/lib/api";
import { useMutation } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { Attribution, EvidenceLabel, Incident } from "@/lib/types";
import { Badge, Btn, Card, ErrorBox, fmt, inputCls, pillBtn } from "./ui";

const LABEL_TONE: Record<EvidenceLabel, "green" | "amber" | "blue" | "gray"> = { implemented: "green", measured: "blue", simulated: "amber", proposed: "gray" };

const SOURCES = ["git", "gitops", "k8s_audit", "feature_flag"] as const;
const CONFS = ["high", "medium", "low"] as const;
type CorrKey = "object_kind" | "object_name" | "field" | "previous_value" | "current_value" | "change_event" | "change_source" | "author" | "narrative";
const TEXT_FIELDS = [
  { k: "object_kind", label: "attr.object_kind" }, { k: "object_name", label: "attr.object_name" }, { k: "field", label: "attr.field" },
  { k: "previous_value", label: "attr.previous_value" }, { k: "current_value", label: "attr.current_value" },
  { k: "change_event", label: "attr.change_event" }, { k: "author", label: "attr.author" },
] as const;
type Cand = { text: string; change_event: string; change_source: string; author: string };
export function parseCandidate(s: string): { change_event: string; object_kind: string; object_name: string; field: string } {
  const out = { change_event: "", object_kind: "", object_name: "", field: "" };
  try {
    const toks = String(s ?? "").trim().split(/\s+/);
    out.change_event = toks[0] ?? "";
    const ko = toks[1] ?? "";
    const i = ko.indexOf("/");
    if (i > 0) { out.object_kind = ko.slice(0, i); out.object_name = ko.slice(i + 1).replace(/:$/, ""); }
    if (i > 0 && !ko.endsWith(":")) out.field = (toks[2] ?? "").split(":")[0]?.trim() ?? "";
  } catch { /* defensive: leave fields empty */ }
  return out;
}
function candidateList(a: Attribution): Cand[] {
  const ranked = (a.ranked_candidates ?? []).map((r) => ({ text: r.candidate, change_event: r.change_event ?? "", change_source: r.change_source ?? "", author: r.author ?? "" }));
  const src = ranked.length > 0 ? ranked : (a.ruled_out ?? []).map((r) => ({ text: r.candidate, change_event: "", change_source: "", author: "" }));
  const seen = new Set<string>();
  return src.filter((c) => c.text && !seen.has(c.text) && seen.add(c.text)).slice(0, 6);
}
const LBL = "block text-xs text-slate-600 dark:text-slate-400";

export function AttributionCard({ id, a, onChange }: { id: string; a: Attribution | null; onChange: () => void }) {
  const { t, te } = useI18n();
  const [reason, setReason] = useState("");
  const [edit, setEdit] = useState<Partial<Record<CorrKey, string>>>({});
  const [conf, setConf] = useState<string | null>(null);
  const m = useMutation((arg: { decision: string; correction?: unknown }, key) => api.post<Incident>(paths.attribution(id), { ...arg, reason }, key), onChange);
  if (!a) return <Card title={t("sec.attribution")}><p className="text-sm text-slate-600 dark:text-slate-400">{t("empty.attribution")}</p></Card>;
  const val = (k: CorrKey): string => edit[k] ?? (a[k] == null ? "" : String(a[k]));
  const confVal = conf ?? ((CONFS as readonly string[]).includes(a.confidence) ? a.confidence : "high");
  const noCause = a.confidence === "insufficient_evidence";
  const nameOk = val("object_name").trim() !== "";
  const cands = candidateList(a);
  const prefill = (c: Cand) => {
    const p = parseCandidate(c.text);
    const next: Partial<Record<CorrKey, string>> = { ...edit, object_kind: p.object_kind, object_name: p.object_name, field: p.field, change_event: c.change_event.trim() || p.change_event, change_source: (SOURCES as readonly string[]).includes(c.change_source) ? c.change_source : "" };
    if (c.author) next.author = c.author;
    setEdit(next);
    if (conf === null && !(CONFS as readonly string[]).includes(a.confidence)) setConf("medium");
  };
  const send = (decision: string) => {
    if (decision !== "correct") { void m.run({ decision }); return; }
    const correction: Record<string, string> = { confidence: confVal };
    for (const k of [...TEXT_FIELDS.map((f) => f.k), "change_source", "narrative"] as CorrKey[]) {
      const v = val(k).trim();
      if (v) correction[k] = v;
    }
    void m.run({ decision, correction });
  };
  return (
    <Card title={t("sec.attribution")} right={<span className="flex gap-1"><Badge tone={a.confidence === "high" ? "green" : a.confidence === "insufficient_evidence" ? "red" : "amber"}>{t("tpl.attrConfidence", { level: te("conf", a.confidence) })}</Badge><Badge>{a.status}</Badge><Badge tone="purple">{t("attr.adapter")}: {a.reasoning_adapter}</Badge></span>}>
      {a.injection_flags.length > 0 && (
        <div role="alert" className="mb-2 rounded border border-red-300 bg-red-50 p-2 text-sm text-red-800 dark:border-red-600 dark:bg-red-950 dark:text-red-200">
          <b>{t("tpl.injection")}</b>
          <ul className="list-disc pl-5">{a.injection_flags.map((f, i) => <li key={i}><code>{f.source}</code>: “{f.excerpt}”</li>)}</ul>
        </div>
      )}
      <dl className="grid grid-cols-[6rem_1fr] sm:grid-cols-[8rem_1fr] gap-y-0.5 text-sm [&_dd]:min-w-0 [&_dd]:break-words">
        <dt className="text-slate-600 dark:text-slate-400">{t("attr.object")}</dt><dd>{a.object_kind}/{a.object_name}</dd>
        <dt className="text-slate-600 dark:text-slate-400">{t("attr.field")}</dt><dd>{a.field}: <code className="text-red-700 dark:text-red-300">{a.previous_value}</code> <Arrow /> <code className="text-green-700 dark:text-green-300">{a.current_value}</code></dd>
        <dt className="text-slate-600 dark:text-slate-400">{t("attr.change")}</dt><dd><code>{a.change_event}</code> {t("attr.via")} {a.change_source}</dd>
        <dt className="text-slate-600 dark:text-slate-400">{t("attr.authorTime")}</dt><dd>{a.author} · {fmt(a.changed_at)}<span className="text-xs text-slate-500 dark:text-slate-400"> ({t("common.scenarioTime")})</span></dd>
      </dl>
      <p className="mt-2 text-sm">{a.narrative}</p>
      <section aria-label={t("attr.evidence")} className="mt-3">
        <h3 className="text-xs font-medium text-slate-600 dark:text-slate-400">{t("attr.evidence")} ({a.evidence.length})</h3>
        <ul className="mt-1 space-y-1.5">
          {a.evidence.map((e) => (
            <li key={e.id} id={`ev-${e.id}`} className="rounded-md border border-slate-200 p-2 text-sm dark:border-slate-800">
              <div className="flex flex-wrap items-center gap-1.5">
                <Badge tone={LABEL_TONE[e.label]}>{te("ev", e.label)}</Badge>
                <span className="text-xs font-medium uppercase text-slate-500 dark:text-slate-400">{e.kind}</span>
                <code title={e.id} className="text-xs text-slate-500 dark:text-slate-400">{e.id}</code>
                <code className="break-all text-xs text-blue-700 dark:text-sky-400">{e.ref}</code>
              </div>
              <p className="mt-1">{e.summary}</p>
            </li>
          ))}
        </ul>
      </section>
      {a.ruled_out.length > 0 && (
        <div className="mt-2 text-sm"><span className="text-xs text-slate-600 dark:text-slate-400">{t("attr.ruledOut")}</span>
          <ul className="list-disc pl-5">{a.ruled_out.map((r, i) => <li key={i}><b>{r.candidate}</b>: {r.reason}</li>)}</ul></div>
      )}
      <form className="mt-3 space-y-2 border-t border-slate-200 dark:border-slate-800 pt-2" onSubmit={(e) => e.preventDefault()}>
        <label className="block text-xs text-slate-600 dark:text-slate-400">{t("attr.reasonRequired")}<input className={inputCls} value={reason} onChange={(e) => setReason(e.target.value)} /></label>
        <fieldset className="space-y-2 rounded-md border border-slate-200 p-2 dark:border-slate-800">
          <legend className="px-1 text-xs font-medium text-slate-600 dark:text-slate-400">{t("attr.correctHint")}</legend>
          {cands.length > 0 && (
            <div className="flex flex-wrap items-center gap-1.5">
              <span className="text-xs text-slate-600 dark:text-slate-400">{t("attr.prefillFrom")}:</span>
              {cands.map((c) => {
                const p = parseCandidate(c.text);
                const label = [c.change_event.trim() || p.change_event, p.object_kind && p.object_name ? `${p.object_kind}/${p.object_name}` : ""].filter(Boolean).join(" ") || c.text;
                return <button key={c.text} type="button" className={`${pillBtn} max-w-[16rem]`} title={c.text} onClick={() => prefill(c)}><span className="truncate">{label}</span></button>;
              })}
            </div>
          )}
          <div className="grid gap-2 sm:grid-cols-2">
            {TEXT_FIELDS.map((f) => (
              <label key={f.k} className={LBL}>{t(f.label)}{f.k === "object_name" ? " *" : ""}
                <input className={inputCls} value={val(f.k)} maxLength={2000} required={f.k === "object_name"} onChange={(e) => setEdit({ ...edit, [f.k]: e.target.value })} /></label>
            ))}
            <label className={LBL}>{t("attr.changeSource")}
              <select className={inputCls} value={val("change_source")} onChange={(e) => setEdit({ ...edit, change_source: e.target.value })}>
                <option value="" />{SOURCES.map((o) => <option key={o} value={o}>{o}</option>)}
              </select></label>
            <label className={LBL}>{t("attr.confidence")} *
              <select className={inputCls} value={confVal} onChange={(e) => setConf(e.target.value)}>
                {CONFS.map((o) => <option key={o} value={o}>{o}</option>)}
              </select></label>
          </div>
          <label className={LBL}>{t("attr.narrative")}
            <textarea className={inputCls} rows={2} maxLength={2000} value={val("narrative")} onChange={(e) => setEdit({ ...edit, narrative: e.target.value })} /></label>
          {!nameOk && <p className="text-xs text-amber-700 dark:text-amber-300">{t("attr.objectNameRequired")}</p>}
        </fieldset>
        <div className="flex flex-wrap items-center gap-2">
          <Btn tone="green" pending={m.pending} disabled={!reason || noCause} onClick={() => send("confirm")}>{t("btn.confirm")}</Btn>
          <Btn tone="red" pending={m.pending} disabled={!reason} onClick={() => send("decline")}>{t("btn.decline")}</Btn>
          <Btn tone="blue" pending={m.pending} disabled={!reason || !nameOk} onClick={() => send("correct")}>{t("btn.correct")}</Btn>
          {noCause && <span className="text-xs text-amber-700 dark:text-amber-300">{t("attr.confirmDisabledHint")}</span>}
        </div>
        <ErrorBox error={m.error} />
      </form>
    </Card>
  );
}
