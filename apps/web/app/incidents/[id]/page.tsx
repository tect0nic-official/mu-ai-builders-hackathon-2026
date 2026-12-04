"use client";
import Link from "next/link";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { use, useCallback, useEffect, useState } from "react";
import { api } from "@/lib/api";
import { DEMO_HISTORY, DEMO_INCIDENT } from "@/lib/fixtures-demo";
import { useI18n } from "@/lib/i18n";
import { usePoll } from "@/lib/hooks";
import { ActionBar, canAct, type ActionKind } from "@/components/ActionBar";
import { AttributionCard } from "@/components/AttributionCard";
import { IndicatorPanel } from "@/components/IndicatorPanel";
import { BlastCard, HistoryCard, VerificationCard } from "@/components/LifecyclePanels";
import { AgentPanel } from "@/components/AgentPanel";
import { BlastExtras, BudgetCard, CandidatesCard, DedupCard, MeasuredCard, ReopenCard, SloEvalCard } from "@/components/InsightPanels";
import { PlansPanel, type Intent } from "@/components/PlansPanel";
import { Stepper } from "@/components/Stepper";
import { Arrow, Icon } from "@/components/Icon";
import { Badge, Body, Breadcrumbs, ConsoleHeader, ErrorBox, Hash, Kpi, Stats, TabPanel, Tabs, dim, linkCls, num, pct, sevTone, statusTone } from "@/components/ui";

const TABS = [{ id: "overview", label: "tab.overview", icon: "grid" }, { id: "attribution", label: "tab.attribution", icon: "branch" }, { id: "plans", label: "tab.plans", icon: "plans" }, { id: "agent", label: "tab.agent", icon: "bot" }, { id: "history", label: "tab.history", icon: "history" }] as const;

export default function IncidentPage({ params }: { params: Promise<{ id: string }> }) {
  const { id } = use(params);
  const { t, te } = useI18n();
  const inc = usePoll(() => api.incident(id), DEMO_INCIDENT);
  const hist = usePoll(() => api.history(id), DEMO_HISTORY);
  const i = inc.data;
  const refresh = () => { void inc.refresh(); void hist.refresh(); };
  const router = useRouter();
  const path = usePathname();
  const sp = useSearchParams();
  const tp = sp.get("tab");
  const tab = TABS.some((x) => x.id === tp) ? (tp as string) : "overview";
  const setTab = (next: string) => {
    const q = new URLSearchParams(sp.toString());
    if (next === "overview") q.delete("tab"); else q.set("tab", next);
    const qs = q.toString();
    router.replace(qs ? `${path}?${qs}` : path, { scroll: false });
  };
  const [intent, setIntent] = useState<Intent>(null);
  const [help, setHelp] = useState(false);
  const act = useCallback((k: ActionKind) => {
    if (!i || !canAct(k, i)) return;
    setTab("plans");
    if (k === "approve" || k === "execute") setIntent((p) => ({ kind: k, n: (p?.n ?? 0) + 1 }));
  }, [i, sp, path]);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.metaKey || e.ctrlKey || e.altKey) return;
      const el = e.target as HTMLElement | null;
      if (el && (el.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(el.tagName))) return;
      if (e.key === "?") { e.preventDefault(); setHelp((h) => !h); }
      else if (e.key === "Escape") setHelp(false);
      else if (e.key === "a") act("approve");
      else if (e.key === "e") act("execute");
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [act]);
  const sli = i ? 1 - i.indicator.user_visible.error_rate : null;
  const burnTone = !i ? "gray" : i.indicator.burn_rate >= 10 ? "red" : i.indicator.burn_rate >= 2 ? "amber" : "green";
  const budTone = !i ? "gray" : i.budget_consumed_fraction >= 0.75 ? "red" : i.budget_consumed_fraction >= 0.4 ? "amber" : "green";
  return (
    <>
      <ConsoleHeader tabs={i ? <Tabs tabs={TABS.map((x) => ({ id: x.id, label: t(x.label), icon: <Icon name={x.icon} /> }))} active={tab} onChange={setTab} label={t("tab.sections")} /> : undefined}>
      <Breadcrumbs items={[{ label: t("nav.dashboard"), href: "/" }, { label: id }]} />
      {i && (
        <>
          <div className="space-y-3">
            <div className="flex flex-wrap items-center gap-2">
              <Badge tone={statusTone(i.status)}>{te("status", i.status)}</Badge>
              <Badge tone={sevTone(i.severity)}>{te("sev", i.severity)}</Badge>
              <Badge tone="blue">{i.service}</Badge>
              <Badge tone={i.autonomy === "L0" ? "red" : "gray"}>{i.autonomy}</Badge>
              <Badge tone={i.processing_state === "failed" ? "red" : i.processing_state === "processing" ? "amber" : "gray"}>{te("proc", i.processing_state)}</Badge>
              <span className="ml-auto flex items-center gap-3">
                <button type="button" onClick={() => setHelp(true)} aria-label="?" className="rounded border border-slate-300 px-1.5 text-xs font-medium text-slate-600 hover:bg-slate-100 dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800">?</button>
                <Link className={`text-[13px] ${linkCls}`} href={`/incidents/${encodeURIComponent(id)}/review`}>{t("rev.title")} <Arrow /></Link>
              </span>
            </div>
            <h1 className="text-2xl font-semibold tracking-tight sm:text-3xl">{i.summary.startsWith(`${i.service}:`) ? i.summary : `${i.service}: ${i.summary}`}</h1>
            <p className="-mt-2 text-xs text-slate-500 dark:text-slate-400">{t("inc.scenarioTimeNote")}</p>
            <section aria-label={t("inc.adminSummary")} className="rounded-lg border border-sky-200 bg-sky-50 p-4 dark:border-sky-800 dark:bg-sky-950">
              <h2 className="text-xs font-semibold uppercase tracking-wide text-sky-800 dark:text-sky-300">{t("inc.adminSummary")}</h2>
              <p className="mt-1 text-base leading-relaxed text-slate-900 dark:text-slate-100">{i.attribution?.admin_summary || i.summary}</p>
            </section>
            <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
              <Kpi label={t("col.burn")} value={`${num(i.indicator.burn_rate, 1)}x`} tone={burnTone} />
              <Kpi label={t("col.sli")} value={pct(sli, 2)} tone={sli != null && sli < i.indicator.objective ? "red" : "green"} />
              <Kpi label={t("col.budget")} value={pct(i.budget_consumed_fraction, 0)} tone={budTone} />
              <Kpi label={t("col.status")} value={te("status", i.status)} tone={statusTone(i.status)} />
            </div>
            <Stats items={[
              { label: t("inc.scenario"), value: i.scenario },
              { label: t("col.id"), value: <Hash v={i.id} n={14} /> },
            ]} />
          </div>
          <Stepper status={i.status} />
        </>
      )}
      </ConsoleHeader>
      <Body>
      {inc.error && <div role="status" className="rounded-lg border border-amber-300 bg-amber-50 p-3 text-sm text-amber-900 dark:border-amber-700 dark:bg-amber-950 dark:text-amber-200">{t("tpl.degradedShort")} {inc.error.body.message}{i ? ` — ${t("tpl.lastKnown")}` : ""}</div>}
      <ErrorBox error={inc.error} />
      {!i && <p className={dim}>{inc.loaded ? t("empty.incidentNotLoaded") : t("common.loading")}</p>}
      {i && (
        <>
          <TabPanel id="overview" active={tab}>
            <div className="grid items-start gap-4 lg:grid-cols-2">
              <div className="min-w-0 space-y-4"><IndicatorPanel ind={i.indicator} /><BudgetCard ind={i.indicator} inc={i} /><SloEvalCard e={i.slo_eval} /></div>
              <div className="min-w-0 space-y-4">
                <BlastCard b={i.blast_radius} /><BlastExtras b={i.blast_radius} />
                {i.review_question && <p className="rounded-md border border-amber-400 bg-amber-50 p-3 text-sm text-amber-900 dark:bg-amber-950 dark:text-amber-200"><b>{t("rev.question")}:</b> {i.review_question}</p>}
              </div>
            </div>
          </TabPanel>
          <TabPanel id="attribution" active={tab}>
            <div className="grid items-start gap-4 lg:grid-cols-2">
              <div className="min-w-0 space-y-4"><AttributionCard id={id} a={i.attribution} onChange={refresh} /></div>
              <div className="min-w-0 space-y-4"><CandidatesCard a={i.attribution} /><DedupCard inc={i} /></div>
            </div>
          </TabPanel>
          <TabPanel id="plans" active={tab}>
            <div className="grid items-start gap-4 lg:grid-cols-2">
              <div className="min-w-0 space-y-4"><PlansPanel id={id} plans={i.plans} status={i.status} onChange={refresh} intent={intent} /></div>
              <div className="min-w-0 space-y-4"><VerificationCard id={id} inc={i} onChange={refresh} /><MeasuredCard v={i.verification} inc={i} /><ReopenCard id={id} inc={i} onChange={refresh} /></div>
            </div>
          </TabPanel>
          <TabPanel id="agent" active={tab}><AgentPanel id={id} inc={i} onChange={refresh} /></TabPanel>
          <TabPanel id="history" active={tab}><HistoryCard events={hist.data ?? []} /></TabPanel>
          <ActionBar inc={i} onAction={act} />
          {help && (
            <div role="dialog" aria-modal="true" aria-label="?" onClick={() => setHelp(false)} className="fixed inset-0 z-50 flex items-center justify-center bg-black/40 p-4">
              <div onClick={(e) => e.stopPropagation()} className="w-full max-w-xs rounded-md border border-slate-200 bg-white p-4 text-sm shadow-xl dark:border-slate-700 dark:bg-slate-900">
                <h2 className="mb-2 font-semibold">{t("act.title")}</h2>
                <dl className="space-y-1.5">
                  {([["a", "act.approve"], ["e", "act.execute"]] as const).map(([k, l]) => <div key={k} className="flex items-center justify-between"><dt>{t(l)}</dt><dd><kbd className="rounded border border-slate-300 px-1.5 font-mono text-xs dark:border-slate-600">{k}</kbd></dd></div>)}
                  <div className="flex items-center justify-between"><dt>{t("act.title")}</dt><dd><kbd className="rounded border border-slate-300 px-1.5 font-mono text-xs dark:border-slate-600">?</kbd></dd></div>
                  <div className="flex items-center justify-between"><dt>Esc</dt><dd><kbd className="rounded border border-slate-300 px-1.5 font-mono text-xs dark:border-slate-600">Esc</kbd></dd></div>
                </dl>
              </div>
            </div>
          )}
        </>
      )}
      </Body>
    </>
  );
}
