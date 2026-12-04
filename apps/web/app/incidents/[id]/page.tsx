"use client";
import Link from "next/link";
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
import { Badge, Breadcrumbs, ErrorBox, Hash, PageHeader, dim, linkCls, num, pct, sevTone, statusTone } from "@/components/ui";

export default function IncidentPage({ params }: { params: Promise<{ id: string }> }) {
  const { id } = use(params);
  const { t, te } = useI18n();
  const inc = usePoll(() => api.incident(id), DEMO_INCIDENT);
  const hist = usePoll(() => api.history(id), DEMO_HISTORY);
  const i = inc.data;
  const refresh = () => { void inc.refresh(); void hist.refresh(); };
  return (
    <>
      <Breadcrumbs items={[{ label: t("nav.dashboard"), href: "/" }, { label: id }]} />
      {inc.error && <div role="status" className="rounded-lg border border-amber-300 bg-amber-50 p-3 text-sm text-amber-900 dark:border-amber-700 dark:bg-amber-950 dark:text-amber-200">{t("tpl.degradedShort")} {inc.error.body.message}{i ? ` — ${t("tpl.lastKnown")}` : ""}</div>}
      <ErrorBox error={inc.error} />
      {!i && <p className={dim}>{inc.loaded ? t("empty.incidentNotLoaded") : t("common.loading")}</p>}
      {i && (
        <>
          <header className="space-y-3 rounded-lg border border-slate-200 bg-white p-4 shadow-sm dark:border-slate-800 dark:bg-slate-900">
            <PageHeader
              title={i.summary.startsWith(`${i.service}:`) ? i.summary : `${i.service}: ${i.summary}`}
              subtitle={t("sub.incident")}
              right={<Link className={`text-sm ${linkCls}`} href={`/incidents/${encodeURIComponent(id)}/review`}>{t("rev.title")} →</Link>}
            />
            <div className="flex flex-wrap items-center gap-2 text-sm">
              <Badge tone={statusTone(i.status)}>{te("status", i.status)}</Badge>
              <Badge tone={sevTone(i.severity)}>{te("sev", i.severity)}</Badge>
              <Badge tone={i.autonomy === "L0" ? "red" : "gray"}>{t("inc.autonomy")} {i.autonomy}</Badge>
              <Badge tone={i.processing_state === "failed" ? "red" : i.processing_state === "processing" ? "amber" : "gray"}>{te("proc", i.processing_state)}</Badge>
              <span className={`tabular-nums ${dim}`}>{t("col.service")} {i.service} · {t("col.burn")} {num(i.indicator.burn_rate, 1)}x · {t("col.budget")} {pct(i.budget_consumed_fraction, 0)} · <Hash v={i.id} n={24} /> · {t("inc.scenario")} {i.scenario}</span>
            </div>
            <Stepper status={i.status} />
          </header>
          <div className="grid items-start gap-6 lg:grid-cols-2">
            <div className="min-w-0 space-y-4">
              <IndicatorPanel ind={i.indicator} /><BudgetCard ind={i.indicator} inc={i} /><SloEvalCard e={i.slo_eval} />
              <BlastCard b={i.blast_radius} /><BlastExtras b={i.blast_radius} />
              {i.review_question && <p className="rounded-lg border border-amber-400 bg-amber-50 p-3 text-sm text-amber-900 dark:bg-amber-950 dark:text-amber-200"><b>{t("rev.question")}:</b> {i.review_question}</p>}
              <AttributionCard id={id} a={i.attribution} onChange={refresh} /><CandidatesCard a={i.attribution} /><DedupCard inc={i} />
            </div>
            <div className="min-w-0 space-y-4">
              <PlansPanel id={id} plans={i.plans} onChange={refresh} />
              <VerificationCard id={id} inc={i} onChange={refresh} /><MeasuredCard v={i.verification} inc={i} /><ReopenCard id={id} inc={i} onChange={refresh} />
              <AgentPanel id={id} inc={i} onChange={refresh} />
              <HistoryCard events={hist.data ?? []} />
            </div>
          </div>
          <ActionBar inc={i} />
        </>
      )}
    </>
  );
}
