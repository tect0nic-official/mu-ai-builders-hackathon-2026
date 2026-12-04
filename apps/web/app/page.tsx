"use client";
import Link from "next/link";
import { useState } from "react";
import { ApiError, api, paths } from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import { DEMO_INCIDENT } from "@/lib/fixtures-demo";
import { useMutation, usePoll } from "@/lib/hooks";
import type { Control, Incident, Readyz } from "@/lib/types";
import { LangToggle } from "@/components/LangToggle";
import { OpsLinks } from "@/components/OpsLinks";
import { ServicesTable } from "@/components/ServicesTable";
import { RoleSwitcher } from "@/components/RoleSwitcher";
import { ThemeToggle } from "@/components/ThemeToggle";
import { Badge, Btn, Card, ErrorBox, inputCls, pct, sevTone, statusTone } from "@/components/ui";

type TKey = Parameters<ReturnType<typeof useI18n>["t"]>[0];
const SCENARIO_GROUPS = [{ label: "scn.baseline", ids: "ABCDEFGH".split("") }, { label: "scn.advanced", ids: "IJKLMNOPQR".split("") }] as const;
const DEMO_READY: Readyz = { status: "ok", instance_id: "demo", dependencies: { postgres: "up", llm: "degraded", collector: "up" } };
const DEMO_CONTROL: Control = { kill_switch: false, default_autonomy: "L1" };

export default function Dashboard() {
  const { t, te } = useI18n();
  const inc = usePoll(api.incidents, [DEMO_INCIDENT]);
  const ready = usePoll(api.readyz, DEMO_READY);
  const ctl = usePoll(api.control, DEMO_CONTROL);
  const [reason, setReason] = useState("");
  const refresh = () => { void inc.refresh(); void ctl.refresh(); };
  const [missing, setMissing] = useState<string[]>([]);
  const run = useMutation((s: string, key) => api.post<Incident>(paths.scenario(s), {}, key).catch((e: unknown) => { if (e instanceof ApiError && e.status === 404) setMissing((m) => [...m, s]); throw e; }), refresh);
  const ks = useMutation((engaged: boolean, key) => api.post(paths.killSwitch, { engaged, reason }, key), refresh);
  const down = Object.entries(ready.data?.dependencies ?? {}).filter(([, v]) => v !== "up");
  const degraded = !!ready.error || down.length > 0;
  const engaged = ctl.data?.kill_switch ?? false;
  return (
    <main className="mx-auto max-w-6xl space-y-3 p-3">
      <div className="flex items-center justify-between gap-2"><h1 className="text-lg font-semibold">CHA-BAGAN OPS AI</h1><div className="flex items-center gap-2"><RoleSwitcher /><LangToggle /><ThemeToggle /></div></div>
      {degraded && (
        <div role="alert" className="rounded border border-amber-300 bg-amber-100 p-2 text-sm text-amber-900 dark:border-amber-700 dark:bg-amber-950 dark:text-amber-200">
          <b>{t("tpl.degraded")}</b> {ready.error ? t("tpl.apiDown", { msg: ready.error.body.message }) : down.map(([k, v]) => `${k}=${v}`).join(", ")}
        </div>
      )}
      {engaged && <div role="alert" className="rounded border border-red-300 bg-red-50 p-2 text-sm text-red-800 dark:border-red-600 dark:bg-red-950 dark:text-red-200">{t("tpl.killSwitch")}</div>}
      <nav className="flex gap-3 text-sm"><Link className="text-blue-700 underline dark:text-sky-400" href="/calibration">{t("sec.calibration")}</Link><Link className="text-blue-700 underline dark:text-sky-400" href="/slo">{t("sl.title")}</Link></nav>
      <OpsLinks />
      <div className="grid gap-3 md:grid-cols-2">
        <Card title={t("sec.dependencies")}>
          <ul className="flex flex-wrap gap-2 text-sm">
            {Object.entries(ready.data?.dependencies ?? {}).map(([k, v]) => <li key={k}>{k} <Badge tone={v === "up" ? "green" : v === "down" ? "red" : "amber"}>{v}</Badge></li>)}
            {ready.data && <li className="text-slate-500 dark:text-slate-400">{t("common.instance")} {ready.data.instance_id}</li>}
          </ul>
        </Card>
        <Card title={t("sec.killSwitch")} right={<Badge tone={engaged ? "red" : "green"}>{engaged ? t("ks.engaged") : t("ks.off")}</Badge>}>
          <div className="flex gap-2">
            <input aria-label={t("ks.reason")} placeholder={t("common.reason")} className={inputCls} value={reason} onChange={(e) => setReason(e.target.value)} />
            <Btn tone={engaged ? "green" : "red"} pending={ks.pending} disabled={!reason} onClick={() => void ks.run(!engaged)}>{engaged ? t("ks.release") : t("ks.engage")}</Btn>
          </div>
          <ErrorBox error={ks.error} />
        </Card>
      </div>
      <Card title={t("sec.runScenario")}>
        {SCENARIO_GROUPS.map((g) => (
          <div key={g.label} className="mb-2"><h3 className="mb-1 text-xs font-semibold text-slate-600 dark:text-slate-400">{t(g.label)}</h3>
            <div className="grid grid-cols-2 gap-2 md:grid-cols-3 lg:grid-cols-4">{g.ids.map((s) => { const off = missing.includes(s); return (
              <button key={s} type="button" disabled={off || run.pending} aria-busy={run.pending} title={off ? t("scn.unavailable", { s }) : t("scn.run", { s })} aria-label={`${t("scn.run", { s })}: ${t(`scn.${s}.title` as TKey)}`} onClick={() => void run.run(s)}
                className="flex items-start gap-2 rounded border border-slate-300 bg-slate-100 p-2 text-left hover:bg-slate-200 disabled:cursor-not-allowed disabled:opacity-50 dark:border-slate-700 dark:bg-slate-800 dark:hover:bg-slate-700">
                <span className="text-2xl font-bold leading-none">{s}</span>
                <span className="min-w-0"><span className="block text-sm font-semibold">{t(`scn.${s}.title` as TKey)}</span><span className="block text-xs text-slate-600 dark:text-slate-400">{t(`scn.${s}.desc` as TKey)}</span></span>
              </button>); })}</div></div>
        ))}
        <ErrorBox error={run.error} />
      </Card>
      <ServicesTable scenario={(inc.data ?? [])[0]?.scenario || "A"} />
      <Card title={t("sec.incidents")}>
        <ErrorBox error={inc.error} />
        <table className="w-full text-sm">
          <caption className="sr-only">{t("sec.incidents")}</caption>
          <thead><tr className="text-left text-slate-600 dark:text-slate-400"><th scope="col">{t("col.id")}</th><th scope="col">{t("col.status")}</th><th scope="col">{t("col.severity")}</th><th scope="col">{t("col.service")}</th><th scope="col">{t("col.burn")}</th><th scope="col">{t("col.budget")}</th></tr></thead>
          <tbody>
            {(inc.data ?? []).map((i) => (
              <tr key={i.id} className="border-t border-slate-200 dark:border-slate-800">
                <th scope="row" className="text-left font-normal"><Link className="text-blue-700 underline dark:text-sky-400" href={`/incidents/${encodeURIComponent(i.id)}`}>{i.id}</Link></th>
                <td><Badge tone={statusTone(i.status)}>{te("status", i.status)}</Badge></td><td><Badge tone={sevTone(i.severity)}>{te("sev", i.severity)}</Badge></td>
                <td>{i.service}</td><td>{i.indicator.burn_rate.toFixed(1)}x</td><td>{pct(i.budget_consumed_fraction, 0)}</td>
              </tr>
            ))}
            {inc.loaded && (inc.data ?? []).length === 0 && <tr><td colSpan={6} className="text-slate-600 dark:text-slate-400">{t("empty.incidents")}</td></tr>}
          </tbody>
        </table>
      </Card>
    </main>
  );
}
