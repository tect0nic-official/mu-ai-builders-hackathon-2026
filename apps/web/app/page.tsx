"use client";
import Link from "next/link";
import { useState } from "react";
import { ApiError, api, paths } from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import { DEMO_INCIDENT } from "@/lib/fixtures-demo";
import { useMutation, usePoll } from "@/lib/hooks";
import type { Control, Incident, Readyz } from "@/lib/types";
import { OpsLinks } from "@/components/OpsLinks";
import { ServicesTable } from "@/components/ServicesTable";
import { Badge, Btn, Card, Empty, ErrorBox, Kpi, PageHeader, Scroll, dim, inputCls, linkCls, pct, sevTone, statusTone } from "@/components/ui";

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
  const deps = Object.entries(ready.data?.dependencies ?? {});
  const down = deps.filter(([, v]) => v !== "up");
  const degraded = !!ready.error || down.length > 0;
  const engaged = ctl.data?.kill_switch ?? false;
  const incidents = inc.data ?? (inc.error ? [DEMO_INCIDENT] : []);
  const active = incidents.filter((i) => i.status !== "RESOLVED");
  const worst = incidents.reduce((m, i) => Math.max(m, i.indicator.burn_rate), 0);
  return (
    <>
      <PageHeader title={t("nav.dashboard")} subtitle={t("sub.dashboard")} />
      {degraded && (
        <div role="alert" className="rounded-lg border border-amber-300 bg-amber-50 p-3 text-sm text-amber-900 dark:border-amber-700 dark:bg-amber-950 dark:text-amber-200">
          <b>{t("tpl.degraded")}</b> {ready.error ? t("tpl.apiDown", { msg: ready.error.body.message }) : down.map(([k, v]) => `${k}=${v}`).join(", ")}
        </div>
      )}
      {engaged && <div role="alert" className="rounded-lg border border-red-300 bg-red-50 p-3 text-sm font-medium text-red-800 dark:border-red-600 dark:bg-red-950 dark:text-red-200">{t("tpl.killSwitch")}</div>}

      <section aria-label={t("kpi.deps")} className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Kpi label={t("kpi.deps")} tone={degraded ? "amber" : "green"} value={ready.error ? "?" : `${deps.length - down.length}/${deps.length}`} hint={ready.error ? t("kpi.apiDown") : down.length ? down.map(([k, v]) => `${k}=${v}`).join(", ") : deps.map(([k]) => k).join(" · ")} />
        <Kpi label={t("kpi.active")} tone={active.length ? "amber" : "green"} value={active.length} hint={`${incidents.length} ${t("sec.incidents").toLowerCase()}`} />
        <Kpi label={t("kpi.worstBurn")} tone={!incidents.length ? "gray" : worst >= 14 ? "red" : worst >= 1 ? "amber" : "green"} value={incidents.length ? `${worst.toFixed(1)}x` : "—"} />
        <Kpi label={t("kpi.killSwitch")} tone={engaged ? "red" : "green"} value={engaged ? t("ks.engaged") : t("ks.off")} hint={ready.data ? `${t("common.instance")} ${ready.data.instance_id}` : undefined} />
      </section>

      <Card title={t("sec.runScenario")}>
        {SCENARIO_GROUPS.map((g) => (
          <div key={g.label} className="mb-4 last:mb-0">
            <h3 className={`mb-2 text-xs font-semibold uppercase tracking-wide ${dim}`}>{t(g.label)}</h3>
            <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
              {g.ids.map((s) => <ScenarioTile key={s} id={s} off={missing.includes(s)} busy={run.pending} onRun={() => void run.run(s)} />)}
            </div>
          </div>
        ))}
        <ErrorBox error={run.error} />
      </Card>

      <Card title={t("sec.incidents")}>
        <ErrorBox error={inc.error} />
        <Scroll>
          <table className="tbl">
            <caption className="sr-only">{t("sec.incidents")}</caption>
            <thead><tr><th scope="col">{t("col.id")}</th><th scope="col">{t("col.status")}</th><th scope="col">{t("col.severity")}</th><th scope="col">{t("col.service")}</th><th scope="col" className="num">{t("col.burn")}</th><th scope="col" className="num">{t("col.budget")}</th></tr></thead>
            <tbody>
              {incidents.map((i) => (
                <tr key={i.id}>
                  <th scope="row"><Link className={linkCls} href={`/incidents/${encodeURIComponent(i.id)}`}>{i.id}</Link></th>
                  <td><Badge tone={statusTone(i.status)}>{te("status", i.status)}</Badge></td>
                  <td><Badge tone={sevTone(i.severity)}>{te("sev", i.severity)}</Badge></td>
                  <td>{i.service}</td>
                  <td className="num">{i.indicator.burn_rate.toFixed(1)}x</td>
                  <td className="num">{pct(i.budget_consumed_fraction, 0)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </Scroll>
        {inc.loaded && incidents.length === 0 && <Empty>{t("empty.incidents")} {t("empty.incidentsHint")}</Empty>}
      </Card>

      <ServicesTable scenario={incidents[0]?.scenario || "A"} />

      <Card title={t("sec.killSwitch")} className="border-red-200 dark:border-red-900" right={<Badge tone={engaged ? "red" : "green"}>{engaged ? t("ks.engaged") : t("ks.off")}</Badge>}>
        <p className={`mb-2 text-xs ${dim}`}>{t("ks.dangerHint")}</p>
        <div className="flex flex-col gap-2 sm:flex-row">
          <input aria-label={t("ks.reason")} placeholder={t("common.reason")} className={inputCls} value={reason} onChange={(e) => setReason(e.target.value)} />
          <Btn tone={engaged ? "green" : "red"} pending={ks.pending} disabled={!reason} onClick={() => void ks.run(!engaged)}>{engaged ? t("ks.release") : t("ks.engage")}</Btn>
        </div>
        <ErrorBox error={ks.error} />
      </Card>

      <div id="ops" className="scroll-mt-20"><OpsLinks /></div>
    </>
  );
}

function ScenarioTile({ id: s, off, busy, onRun }: { id: string; off: boolean; busy: boolean; onRun: () => void }) {
  const { t } = useI18n();
  return (
    <button type="button" disabled={off || busy} aria-busy={busy} title={off ? t("scn.unavailable", { s }) : t("scn.run", { s })} aria-label={`${t("scn.run", { s })}: ${t(`scn.${s}.title` as TKey)}`} onClick={onRun}
      className="flex h-full items-start gap-3 rounded-lg border border-slate-200 bg-slate-50 p-3 text-left hover:border-blue-400 hover:bg-white disabled:cursor-not-allowed disabled:opacity-50 dark:border-slate-700 dark:bg-slate-800/60 dark:hover:border-sky-500 dark:hover:bg-slate-800">
      <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-md bg-blue-700 text-sm font-bold text-white">{s}</span>
      <span className="min-w-0"><span className="block text-sm font-semibold">{t(`scn.${s}.title` as TKey)}</span><span className={`block text-xs ${dim}`}>{t(`scn.${s}.desc` as TKey)}</span></span>
    </button>
  );
}
