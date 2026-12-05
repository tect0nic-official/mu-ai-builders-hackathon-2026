"use client";
import Link from "next/link";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useMemo, useState } from "react";
import { ApiError, api, paths } from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import { DEMO_INCIDENT, DEMO_SERVICES, DEMO_SLO } from "@/lib/fixtures-demo";
import { useMutation, usePoll } from "@/lib/hooks";
import { CATEGORIES, FILTER_KEY, SCENARIO_GROUPS, STATUS_FILTERS, matchesFilter, type StatusFilter } from "@/lib/scenarios";
import type { Control, Health, Incident, Readyz, ServiceSLIs, SloState } from "@/lib/types";
import { BudgetBars, Ring, ringTone, StatusDonut } from "@/components/Charts";
import { Arrow, Icon } from "@/components/Icon";
import { OpsLinks, OPS_URLS, useResolvedHref } from "@/components/OpsLinks";
import { ServicesTable, SkeletonRows } from "@/components/ServicesTable";
import { Badge, Body, Btn, Card, ConsoleHeader, Empty, ErrorBox, PageHeader, Scroll, Stats, TabPanel, Tabs, dim, fmt, inputCls, linkCls, pct, pillBtn, sevTone, statusTone } from "@/components/ui";

type TKey = Parameters<ReturnType<typeof useI18n>["t"]>[0];
const DEMO_READY: Readyz = { status: "ok", instance_id: "demo", dependencies: { postgres: "up", llm: "degraded", collector: "up" } };
const DEMO_CONTROL: Control = { kill_switch: false, default_autonomy: "L1" };
const TABS = ["overview", "incidents", "scenarios", "services"] as const;
type Tab = (typeof TABS)[number];
const TAB_ICON = { overview: "grid", incidents: "alert", scenarios: "flask", services: "server" } as const;
const SQUARE: Record<string, string> = { RESOLVED: "bg-emerald-500", ESCALATED: "bg-red-500", NEEDS_REVIEW: "bg-amber-400" };

export default function Dashboard() {
  const { t, te } = useI18n();
  const router = useRouter();
  const path = usePathname();
  const sp = useSearchParams();
  const tabParam = sp.get("tab");
  const tab: Tab = (TABS as readonly string[]).includes(tabParam ?? "") ? (tabParam as Tab) : "overview";
  const sf = sp.get("status");
  const filter: StatusFilter = (STATUS_FILTERS as readonly string[]).includes(sf ?? "") ? (sf as StatusFilter) : "all";
  const nav = (patch: Record<string, string | null>) => {
    const q = new URLSearchParams(sp.toString());
    for (const [k, v] of Object.entries(patch)) { if (v == null) q.delete(k); else q.set(k, v); }
    const s = q.toString();
    router.replace(s ? `${path}?${s}` : path, { scroll: false });
  };
  const setTab = (id: string) => nav({ tab: id === "overview" ? null : id, status: id === "incidents" ? sp.get("status") : null });

  const inc = usePoll(api.incidents, [DEMO_INCIDENT]);
  const ready = usePoll(api.readyz, DEMO_READY);
  const health = usePoll<Health>(api.health, null, 10000);
  const ctl = usePoll(api.control, DEMO_CONTROL);
  const slo = usePoll<SloState>(api.slo, DEMO_SLO);
  const incidents = inc.data ?? (inc.error ? [DEMO_INCIDENT] : []);
  const scenario = incidents[0]?.scenario || "A";
  const svc = usePoll<ServiceSLIs>(() => api.serviceSLIs(scenario), DEMO_SERVICES);
  const [reason, setReason] = useState("");
  const refresh = () => { void inc.refresh(); void ctl.refresh(); };
  const [missing, setMissing] = useState<string[]>([]);
  const run = useMutation((s: string, key) => api.post<Incident>(paths.scenario(s), {}, key).catch((e: unknown) => { if (e instanceof ApiError && e.status === 404) setMissing((m) => [...m, s]); throw e; }), refresh);
  const ks = useMutation((engaged: boolean, key) => api.post(paths.killSwitch, { engaged, reason }, key), refresh);
  const deps = Object.entries(ready.data?.dependencies ?? {});
  const down = deps.filter(([, v]) => v !== "up");
  const llmUp = !ready.error && ready.data?.dependencies?.llm === "up";
  const [q, setQ] = useState("");
  const [sort, setSort] = useState<{ k: "created" | "severity" | "status"; dir: 1 | -1 }>({ k: "created", dir: -1 });
  const toggleSort = (k: "created" | "severity" | "status") => setSort((s) => (s.k === k ? { k, dir: (s.dir * -1) as 1 | -1 } : { k, dir: k === "created" ? -1 : 1 }));
  const shown = useMemo(() => {
    const needle = q.trim().toLowerCase();
    const sevRank = (v: string) => (v === "SEV-1" ? 0 : v === "SEV-2" ? 1 : v === "SEV-3" ? 2 : 3);
    return incidents
      .filter((i) => matchesFilter(i.status, filter) && (!needle || [i.id, i.service, i.status, i.severity].some((v) => v.toLowerCase().includes(needle))))
      .sort((a, b) => sort.dir * (sort.k === "created" ? a.created_at.localeCompare(b.created_at) : sort.k === "severity" ? sevRank(a.severity) - sevRank(b.severity) : a.status.localeCompare(b.status)));
  }, [incidents, filter, q, sort]);
  const degraded = !!ready.error || down.length > 0;
  const engaged = ctl.data?.kill_switch ?? false;
  const services = (svc.data ?? (svc.error ? DEMO_SERVICES : null))?.services ?? [];
  const svcData = svc.data ?? (svc.error ? DEMO_SERVICES : null);
  const objective = (slo.data ?? (slo.error ? DEMO_SLO : null))?.objective;
  const active = incidents.filter((i) => i.status !== "RESOLVED");
  const worst = incidents.reduce((m, i) => Math.max(m, i.indicator.burn_rate), 0);
  const maxConsumed = incidents.reduce((m, i) => Math.max(m, i.budget_consumed_fraction), 0);
  const scored = services.filter((s) => s.status !== "internal_only");
  const okN = scored.filter((s) => s.status === "ok").length;
  const okPct = scored.length ? Math.round((okN / scored.length) * 100) : null;
  const grafana = useResolvedHref(OPS_URLS.grafana);

  const tabs = TABS.map((id) => ({ id, label: t(`tab.${id}` as TKey), icon: <Icon name={TAB_ICON[id]} /> }));
  return (
    <>
      <ConsoleHeader tabs={<Tabs tabs={tabs} active={tab} onChange={setTab} label={t("tab.sections")} />}>
        <PageHeader title={t("page.dashboard")} subtitle={t("sub.dashboard")} />
        <Stats items={[
          { label: t("stat.slo"), icon: <Ring value={okPct == null ? null : okPct / 100} tone={ringTone(okPct == null ? null : okPct / 100)} />, value: <>{objective == null ? "—" : pct(objective, 3)}{okPct != null && <span className="font-normal text-slate-500 dark:text-slate-400"> · {okPct}% · {okN}/{scored.length} {t("stat.servicesOk")}</span>}</> },
          { label: t("kpi.active"), value: <>{active.length}<span className="font-normal text-slate-500 dark:text-slate-400"> / {incidents.length}</span></> },
          { label: t("kpi.worstBurn"), value: incidents.length ? `${worst.toFixed(1)}x` : "—" },
          { label: t("stat.budget"), value: pct(1 - maxConsumed, 1) },
          { label: t("kpi.deps"), value: ready.error ? "?" : `${deps.length - down.length}/${deps.length}` },
          { label: "LLM", value: <Badge tone={llmUp ? "green" : "amber"}>{llmUp ? t("llm.live") : t("llm.degraded")}</Badge> },
          { label: t("kpi.killSwitch"), value: <Badge tone={engaged ? "red" : "green"}>{engaged ? t("ks.engaged") : t("ks.off")}</Badge> },
        ]} />
      </ConsoleHeader>
      <Body>
        {degraded && (
          <div role="alert" className="rounded-md border border-amber-300 bg-amber-50 p-3 text-[13px] text-amber-900 dark:border-amber-700 dark:bg-amber-950 dark:text-amber-200">
            <b>{t("tpl.degraded")}</b> {ready.error ? t("tpl.apiDown", { msg: ready.error.body.message }) : down.map(([k, v]) => `${k}=${v}`).join(", ")}
          </div>
        )}
        {engaged && <div role="alert" className="rounded-md border border-red-300 bg-red-50 p-3 text-[13px] font-medium text-red-800 dark:border-red-600 dark:bg-red-950 dark:text-red-200">{t("tpl.killSwitch")}</div>}

        <TabPanel id="overview" active={tab}>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h2 className="text-sm font-semibold">{t("sec.errorBudget")}</h2>
            <div className="flex flex-wrap gap-2"><a className={pillBtn} href={grafana} target="_blank" rel="noopener noreferrer"><Icon name="chart" className="h-3.5 w-3.5" />{t("ov.openGrafana")}</a></div>
          </div>
          <section aria-label={t("sec.errorBudget")} className="grid divide-y divide-slate-200 rounded-md border border-slate-200 bg-white dark:divide-slate-800 dark:border-slate-800 dark:bg-slate-900 lg:grid-cols-[1.1fr_1.3fr_1fr] lg:divide-x lg:divide-y-0">
            <div className="min-w-0 p-4">
              <div className="mb-2 flex items-center justify-between"><h3 className="text-xs font-semibold">{t("ov.serviceSli")}</h3><button type="button" onClick={() => setTab("services")} className={`text-xs ${linkCls}`}>{t("ov.viewAll")} <Arrow /></button></div>
              {!svcData && !svc.error && <SkeletonRows rows={4} cols={3} />}
              {svcData && services.length === 0 && <Empty>{t("ov.noServices")}</Empty>}
              <ul className="space-y-2">
                {services.slice(0, 5).map((s) => (
                  <li key={s.service} className="flex items-center gap-2 text-xs">
                    <Icon name="server" className="h-3.5 w-3.5 text-slate-400" />
                    <span className="min-w-0 flex-1 truncate font-medium">{s.service}</span>
                    <span className="tabular-nums text-slate-500 dark:text-slate-400">{s.sli == null ? "n/a" : pct(s.sli, 2)}</span>
                    <Ring value={s.budget_remaining_fraction} tone={ringTone(s.budget_remaining_fraction)} label={`${s.service} ${t("ov.budgetLeft")}`} />
                    <span className="w-9 text-right tabular-nums text-slate-500 dark:text-slate-400">{s.budget_remaining_fraction == null ? "—" : pct(s.budget_remaining_fraction, 0)}</span>
                  </li>
                ))}
              </ul>
            </div>
            <div className="min-w-0 p-4">
              <div className="mb-2 flex flex-wrap items-center justify-between gap-2"><h3 className="text-xs font-semibold">{t("ov.budgetChart")}</h3>
                <span className="flex gap-3 text-[11px] text-slate-500 dark:text-slate-400"><span className="flex items-center gap-1"><i aria-hidden className="h-2 w-2 rounded-sm bg-indigo-600" />{t("ov.consumed")}</span><span className="flex items-center gap-1"><i aria-hidden className="h-2 w-2 rounded-sm bg-indigo-100 dark:bg-indigo-950" />{t("ov.remaining")}</span></span></div>
              {incidents.length ? <BudgetBars incidents={incidents} /> : inc.loaded ? <Empty>{t("ov.noIncidents")} {t("empty.incidentsHint")}</Empty> : <SkeletonRows rows={3} cols={6} />}
            </div>
            <div className="min-w-0 p-4">
              <h3 className="mb-2 text-xs font-semibold">{t("ov.byStatus")}</h3>
              <StatusDonut incidents={incidents} labelOf={(s) => te("status", s)} />
            </div>
          </section>

          <h2 className="pt-2 text-sm font-semibold">{t("cat.title")}</h2>
          <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
            {CATEGORIES.map((c) => {
              const runs = incidents.filter((i) => c.ids.includes(i.scenario)).sort((a, b) => a.created_at.localeCompare(b.created_at)).slice(-16);
              const resolved = runs.filter((r) => r.status === "RESOLVED").length;
              return (
                <section key={c.key} aria-label={t(c.key)} className="rounded-md border border-slate-200 bg-white p-3 dark:border-slate-800 dark:bg-slate-900">
                  <h3 className="flex items-center gap-2 text-[13px] font-semibold"><Icon name={c.icon} className="h-4 w-4 text-slate-500" />{t(c.key)}</h3>
                  <ul className="my-3 flex flex-wrap gap-1" aria-label={t(c.key)}>
                    {Array.from({ length: 16 }, (_, k) => {
                      const r = runs[k - (16 - runs.length)];
                      return <li key={k} title={r ? t("cat.square", { s: r.scenario, status: te("status", r.status) }) : t("cat.noRun")} className={`h-3.5 w-3.5 rounded-[3px] border ${r ? `${SQUARE[r.status] ?? "bg-blue-400"} border-transparent` : "border-slate-200 bg-slate-50 dark:border-slate-700 dark:bg-slate-800"}`}><span className="sr-only">{r ? t("cat.square", { s: r.scenario, status: te("status", r.status) }) : t("cat.noRun")}</span></li>;
                    })}
                  </ul>
                  <div className="flex items-center justify-between gap-2 text-[11px] text-slate-500 dark:text-slate-400">
                    <span>{t("cat.runsResolved", { x: resolved, y: runs.length })}</span>
                    <span className="flex gap-1">
                      {c.ids.map((s) => <button key={s} type="button" disabled={missing.includes(s) || run.pending} title={`${t(`scn.${s}.title` as TKey)} — ${t(`scn.${s}.desc` as TKey)}`} aria-label={`${t("scn.run", { s })}: ${t(`scn.${s}.title` as TKey)}`} onClick={() => void run.run(s)} className="h-5 w-5 rounded border border-slate-200 bg-slate-50 text-[10px] font-semibold text-slate-700 hover:border-blue-400 hover:bg-white disabled:opacity-50 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200">{s}</button>)}
                    </span>
                  </div>
                </section>
              );
            })}
          </div>
          <ErrorBox error={run.error} />

          <Card title={t("sec.killSwitch")} className="border-red-200 dark:border-red-900" right={<Badge tone={engaged ? "red" : "green"}>{engaged ? t("ks.engaged") : t("ks.off")}</Badge>}>
            <p className={`mb-2 text-xs ${dim}`}>{t("ks.dangerHint")}</p>
            <div className="flex flex-col gap-2 sm:flex-row">
              <input aria-label={t("ks.reason")} placeholder={t("common.reason")} className={inputCls} value={reason} onChange={(e) => setReason(e.target.value)} />
              <Btn tone={engaged ? "green" : "red"} pending={ks.pending} disabled={!reason} onClick={() => void ks.run(!engaged)}>{engaged ? t("ks.release") : t("ks.engage")}</Btn>
            </div>
            <ErrorBox error={ks.error} />
          </Card>
          <Card title={t("sec.health")} right={health.data ? <Badge tone={health.data.status === "ok" ? "green" : health.data.status === "degraded" ? "amber" : "red"}>{health.data.status}</Badge> : <Badge tone="red">{health.error ? "down" : "…"}</Badge>}>
            <ul className="grid grid-cols-2 gap-x-4 gap-y-1.5 text-xs sm:grid-cols-3">
              {Object.entries(health.data?.checks ?? {}).map(([name, c]) => (
                <li key={name} className="flex items-center gap-2" title={c.detail}>
                  <span aria-hidden className={`h-2 w-2 rounded-full ${c.status === "up" ? "bg-emerald-500" : c.status === "down" ? "bg-red-500" : "bg-slate-400"}`} />
                  <span className="font-medium">{name}</span>
                  <span className={dim}>{c.status === "unknown" ? "—" : `${c.latency_ms}ms`}</span>
                </li>
              ))}
            </ul>
          </Card>
          <div id="ops" className="scroll-mt-20"><OpsLinks /></div>
        </TabPanel>

        <TabPanel id="incidents" active={tab}>
          <div role="group" aria-label={t("filt.label")} className="flex flex-wrap gap-1.5">
            {STATUS_FILTERS.map((f) => (
              <button key={f} type="button" aria-pressed={filter === f} onClick={() => nav({ status: f === "all" ? null : f })} className={`rounded-full border px-3 py-1 text-xs font-medium ${filter === f ? "border-slate-900 bg-slate-900 text-white dark:border-slate-100 dark:bg-slate-100 dark:text-slate-900" : "border-slate-200 bg-white text-slate-600 hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-300"}`}>
                {t(FILTER_KEY[f])} <span className="tabular-nums opacity-70">{incidents.filter((i) => matchesFilter(i.status, f)).length}</span>
              </button>
            ))}
          </div>
          <Card title={t("sec.incidents")} right={<input type="search" value={q} onChange={(e) => setQ(e.target.value)} placeholder={t("inc.search")} aria-label={t("inc.search")} className={`${inputCls} !w-64`} />}>
            <ErrorBox error={inc.error} />
            {!inc.loaded && !inc.error && <SkeletonRows rows={5} cols={6} />}
            <Scroll>
              <table className="tbl">
                <caption className="sr-only">{t("sec.incidents")}</caption>
                <thead><tr><th scope="col">{t("col.id")}</th><th scope="col" aria-sort={sort.k === "status" ? (sort.dir === 1 ? "ascending" : "descending") : "none"}><button type="button" onClick={() => toggleSort("status")} className="font-semibold">{t("col.status")}{sort.k === "status" ? (sort.dir === 1 ? " ▲" : " ▼") : ""}</button></th><th scope="col" aria-sort={sort.k === "severity" ? (sort.dir === 1 ? "ascending" : "descending") : "none"}><button type="button" onClick={() => toggleSort("severity")} className="font-semibold">{t("col.severity")}{sort.k === "severity" ? (sort.dir === 1 ? " ▲" : " ▼") : ""}</button></th><th scope="col">{t("col.service")}</th><th scope="col" aria-sort={sort.k === "created" ? (sort.dir === 1 ? "ascending" : "descending") : "none"}><button type="button" onClick={() => toggleSort("created")} className="font-semibold">{t("col.created")}{sort.k === "created" ? (sort.dir === 1 ? " ▲" : " ▼") : ""}</button></th><th scope="col" className="num">{t("col.burn")}</th><th scope="col" className="num">{t("col.budget")}</th></tr></thead>
                <tbody>
                  {shown.map((i) => (
                    <tr key={i.id}>
                      <th scope="row"><Link className={linkCls} href={`/incidents/${encodeURIComponent(i.id)}`}>{i.id}</Link></th>
                      <td><Badge tone={statusTone(i.status)}>{te("status", i.status)}</Badge></td>
                      <td><Badge tone={sevTone(i.severity)}>{te("sev", i.severity)}</Badge></td>
                      <td>{i.service}</td>
                      <td className="whitespace-nowrap">{fmt(i.created_at)}</td>
                      <td className="num">{i.indicator.burn_rate.toFixed(1)}x</td>
                      <td className="num">{pct(i.budget_consumed_fraction, 0)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </Scroll>
            {inc.loaded && shown.length === 0 && <Empty>{t("empty.incidents")} {filter === "all" && t("empty.incidentsHint")}</Empty>}
          </Card>
        </TabPanel>

        <TabPanel id="scenarios" active={tab}>
          <Card title={t("sec.runScenario")}>
            {SCENARIO_GROUPS.map((g) => (
              <div key={g.id} id={g.id} className="mb-4 scroll-mt-20 last:mb-0">
                <h3 className={`mb-2 text-xs font-semibold uppercase tracking-wide ${dim}`}>{t(g.label)}</h3>
                <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-3">
                  {g.ids.map((s) => <ScenarioTile key={s} id={s} off={missing.includes(s)} busy={run.pending} onRun={() => void run.run(s)} />)}
                </div>
              </div>
            ))}
            <ErrorBox error={run.error} />
          </Card>
        </TabPanel>

        <TabPanel id="services" active={tab}>
          <ServicesTable data={svcData} error={svc.error} />
        </TabPanel>
      </Body>
    </>
  );
}

function ScenarioTile({ id: s, off, busy, onRun }: { id: string; off: boolean; busy: boolean; onRun: () => void }) {
  const { t } = useI18n();
  return (
    <button type="button" disabled={off || busy} aria-busy={busy} title={off ? t("scn.unavailable", { s }) : t("scn.run", { s })} aria-label={`${t("scn.run", { s })}: ${t(`scn.${s}.title` as TKey)}`} onClick={onRun}
      className="flex h-full items-start gap-3 rounded-md border border-slate-200 bg-slate-50 p-3 text-left hover:border-blue-400 hover:bg-white disabled:cursor-not-allowed disabled:opacity-50 dark:border-slate-700 dark:bg-slate-800/60 dark:hover:border-sky-500 dark:hover:bg-slate-800">
      <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-md bg-slate-900 text-xs font-bold text-white dark:bg-slate-100 dark:text-slate-900">{s}</span>
      <span className="min-w-0"><span className="block text-[13px] font-semibold">{t(`scn.${s}.title` as TKey)}</span><span className={`block text-xs ${dim}`}>{t(`scn.${s}.desc` as TKey)}</span></span>
    </button>
  );
}
