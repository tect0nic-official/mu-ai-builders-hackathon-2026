"use client";
import Link from "next/link";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { use } from "react";
import { api } from "@/lib/api";
import { DEMO_HISTORY, DEMO_INCIDENT } from "@/lib/fixtures-demo";
import { useI18n } from "@/lib/i18n";
import { usePoll } from "@/lib/hooks";
import { ActionBar } from "@/components/ActionBar";
import { AttributionCard } from "@/components/AttributionCard";
import { IndicatorPanel } from "@/components/IndicatorPanel";
import { BlastCard, HistoryCard, VerificationCard } from "@/components/LifecyclePanels";
import { AgentPanel } from "@/components/AgentPanel";
import { BlastExtras, BudgetCard, CandidatesCard, DedupCard, MeasuredCard, ReopenCard, SloEvalCard } from "@/components/InsightPanels";
import { PlansPanel } from "@/components/PlansPanel";
import { Stepper } from "@/components/Stepper";
import { Icon } from "@/components/Icon";
import { Badge, Body, Breadcrumbs, ConsoleHeader, ErrorBox, Hash, PageHeader, Stats, TabPanel, Tabs, dim, linkCls, num, pct, sevTone, statusTone } from "@/components/ui";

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
  return (
    <>
      <ConsoleHeader tabs={i ? <Tabs tabs={TABS.map((x) => ({ id: x.id, label: t(x.label), icon: <Icon name={x.icon} /> }))} active={tab} onChange={setTab} label={t("tab.sections")} /> : undefined}>
      <Breadcrumbs items={[{ label: t("nav.dashboard"), href: "/" }, { label: id }]} />
      {i && (
        <>
          <PageHeader
            title={i.summary.startsWith(`${i.service}:`) ? i.summary : `${i.service}: ${i.summary}`}
            subtitle={t("sub.incident")}
            right={<Link className={`text-[13px] ${linkCls}`} href={`/incidents/${encodeURIComponent(id)}/review`}>{t("rev.title")} →</Link>}
          />
          <Stats items={[
            { label: t("col.status"), value: <Badge tone={statusTone(i.status)}>{te("status", i.status)}</Badge> },
            { label: t("col.severity"), value: <Badge tone={sevTone(i.severity)}>{te("sev", i.severity)}</Badge> },
            { label: t("col.burn"), value: `${num(i.indicator.burn_rate, 1)}x` },
            { label: t("col.budget"), value: pct(i.budget_consumed_fraction, 0) },
            { label: t("stat.autonomy"), value: <Badge tone={i.autonomy === "L0" ? "red" : "gray"}>{i.autonomy}</Badge> },
            { label: t("col.service"), value: i.service },
            { label: t("inc.scenario"), value: i.scenario },
            { label: t("col.state"), value: <Badge tone={i.processing_state === "failed" ? "red" : i.processing_state === "processing" ? "amber" : "gray"}>{te("proc", i.processing_state)}</Badge> },
            { label: t("col.id"), value: <Hash v={i.id} n={14} /> },
          ]} />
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
              <div className="min-w-0 space-y-4"><PlansPanel id={id} plans={i.plans} onChange={refresh} /></div>
              <div className="min-w-0 space-y-4"><VerificationCard id={id} inc={i} onChange={refresh} /><MeasuredCard v={i.verification} inc={i} /><ReopenCard id={id} inc={i} onChange={refresh} /></div>
            </div>
          </TabPanel>
          <TabPanel id="agent" active={tab}><AgentPanel id={id} inc={i} onChange={refresh} /></TabPanel>
          <TabPanel id="history" active={tab}><HistoryCard events={hist.data ?? []} /></TabPanel>
          <ActionBar inc={i} />
        </>
      )}
      </Body>
    </>
  );
}
