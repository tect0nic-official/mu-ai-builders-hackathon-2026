"use client";
import Link from "next/link";
import { use, type ReactNode } from "react";
import { api } from "@/lib/api";
import { DEMO_HISTORY, DEMO_INCIDENT } from "@/lib/fixtures-demo";
import { useI18n } from "@/lib/i18n";
import { usePoll } from "@/lib/hooks";
import { AttributionCard } from "@/components/AttributionCard";
import { IndicatorPanel } from "@/components/IndicatorPanel";
import { BlastCard, HistoryCard, VerificationCard } from "@/components/LifecyclePanels";
import { AgentPanel } from "@/components/AgentPanel";
import { BlastExtras, BudgetCard, CandidatesCard, DedupCard, MeasuredCard, ReopenCard, SloEvalCard } from "@/components/InsightPanels";
import { LangToggle } from "@/components/LangToggle";
import { PlansPanel } from "@/components/PlansPanel";
import { RoleSwitcher } from "@/components/RoleSwitcher";
import { Stepper } from "@/components/Stepper";
import { ThemeToggle } from "@/components/ThemeToggle";
import { Badge, ErrorBox, Hash, sevTone, statusTone } from "@/components/ui";

function Section({ title, children }: { title: string; children: ReactNode }) {
  return <section aria-label={title} className="space-y-3"><h2 className="text-base font-semibold">{title}</h2><div className="grid items-start gap-3 lg:grid-cols-2 [&>*:only-child]:lg:col-span-2">{children}</div></section>;
}

export default function IncidentPage({ params }: { params: Promise<{ id: string }> }) {
  const { id } = use(params);
  const { t, te } = useI18n();
  const inc = usePoll(() => api.incident(id), DEMO_INCIDENT);
  const hist = usePoll(() => api.history(id), DEMO_HISTORY);
  const i = inc.data;
  const refresh = () => { void inc.refresh(); void hist.refresh(); };
  return (
    <main className="mx-auto max-w-6xl space-y-3 p-3">
      <div className="flex items-center justify-between gap-2"><Link href="/" className="text-sm text-blue-700 dark:text-sky-400">← {t("nav.dashboard")}</Link><div className="flex items-center gap-2"><RoleSwitcher /><LangToggle /><ThemeToggle /></div></div>
      {inc.error && <div className="rounded border border-amber-300 bg-amber-100 p-2 text-sm text-amber-900 dark:border-amber-700 dark:bg-amber-950 dark:text-amber-200">{t("tpl.degradedShort")} {inc.error.body.message}{i ? ` — ${t("tpl.lastKnown")}` : ""}</div>}
      <ErrorBox error={inc.error} />
      {!i && <p className="text-slate-600 dark:text-slate-400">{inc.loaded ? t("empty.incidentNotLoaded") : t("common.loading")}</p>}
      {i && (
        <>
          <header className="space-y-2 rounded border border-slate-200 bg-white p-3 dark:border-slate-800 dark:bg-slate-900">
            <h1 className="text-lg font-semibold">{i.service}: {i.summary}</h1>
            <div className="flex flex-wrap gap-2 text-sm">
              <Badge tone={statusTone(i.status)}>{te("status", i.status)}</Badge><Badge tone={sevTone(i.severity)}>{te("sev", i.severity)}</Badge>
              <Badge tone={i.autonomy === "L0" ? "red" : "gray"}>{t("inc.autonomy")} {i.autonomy}</Badge>
              <Badge tone={i.processing_state === "failed" ? "red" : i.processing_state === "processing" ? "amber" : "gray"}>{te("proc", i.processing_state)}</Badge>
              <span className="text-slate-500 dark:text-slate-400"><Hash v={i.id} n={24} /> · {t("inc.scenario")} {i.scenario}</span>
            </div>
            <Stepper status={i.status} />
          </header>
          <Section title={t("sec.sloBudgetLadder")}><IndicatorPanel ind={i.indicator} /><BudgetCard ind={i.indicator} inc={i} /><SloEvalCard e={i.slo_eval} /></Section>
          <Section title={t("sec.blast")}><BlastCard b={i.blast_radius} /><BlastExtras b={i.blast_radius} /></Section>
          <Section title={t("sec.attribution")}>{i.review_question && <p className="mb-2 rounded border border-amber-400 p-2 text-sm"><b>{t("rev.question")}:</b> {i.review_question}</p>}<AttributionCard id={id} a={i.attribution} onChange={refresh} /><CandidatesCard a={i.attribution} /><DedupCard inc={i} /></Section>
          <Section title={t("sec.plansActions")}><PlansPanel id={id} plans={i.plans} onChange={refresh} /></Section>
          <Section title={t("sec.verificationShort")}><VerificationCard id={id} inc={i} onChange={refresh} /><MeasuredCard v={i.verification} inc={i} /><ReopenCard id={id} inc={i} onChange={refresh} /></Section>
          <Section title={t("sec.agentTrajectory")}><AgentPanel id={id} inc={i} onChange={refresh} /></Section>
          <Section title={t("sec.history")}><HistoryCard events={hist.data ?? []} /></Section>
        </>
      )}
    </main>
  );
}
