"use client";
import { use } from "react";
import { api } from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import { usePoll } from "@/lib/hooks";
import { Badge, Body, Breadcrumbs, Card, ConsoleHeader, ErrorBox, PageHeader, Stats, dim, pct } from "@/components/ui";

/** Minimal safe markdown renderer: headings, bullets, bold/code; everything is text (no HTML injection). */
function inline(t: string) {
  return t.split(/(\*\*[^*]+\*\*|`[^`]+`)/g).map((p, i) => p.startsWith("**") && p.endsWith("**") && p.length > 4 ? <b key={i}>{p.slice(2, -2)}</b> : p.startsWith("`") && p.endsWith("`") && p.length > 2 ? <code key={i}>{p.slice(1, -1)}</code> : p);
}
function Markdown({ src }: { src: string }) {
  return (
    <div className="space-y-1 text-sm">
      {src.split("\n").map((l, i) => {
        const h = /^(#{1,4})\s+(.*)/.exec(l);
        if (h) return <h3 key={i} className={`mt-2 font-semibold ${h[1]!.length === 1 ? "text-base" : ""}`}>{inline(h[2]!)}</h3>;
        if (/^\s*[-*]\s+/.test(l)) return <li key={i} className="ml-5 list-disc">{inline(l.replace(/^\s*[-*]\s+/, ""))}</li>;
        if (l.trim() === "") return null;
        return <p key={i}>{inline(l)}</p>;
      })}
    </div>
  );
}

export default function ReviewPage({ params }: { params: Promise<{ id: string }> }) {
  const { id } = use(params);
  const { t } = useI18n();
  const r = usePoll(() => api.review(id), null, 10000);
  const d = r.data;
  return (
    <>
      <ConsoleHeader>
        <Breadcrumbs items={[{ label: t("nav.dashboard"), href: "/" }, { label: id, href: `/incidents/${encodeURIComponent(id)}` }, { label: t("rev.title") }]} />
        <PageHeader title={t("rev.title")} subtitle={t("sub.review")} />
        <Stats items={[
          { label: t("col.status"), value: d ? <Badge tone={d.complete ? "green" : "amber"}>{d.label || (d.complete ? t("rev.complete") : t("rev.partial"))}</Badge> : "—" },
          { label: t("rev.timelineEvents"), value: d ? (d.timeline ?? []).length : "—" },
          { label: t("rev.actions"), value: d ? (d.actions ?? []).length : "—" },
          { label: t("stat.budget"), value: d ? pct(d.budget?.remaining_fraction, 1) : "—" },
        ]} />
      </ConsoleHeader>
      <Body>
      <ErrorBox error={r.error} />
      {!d && <p className={dim}>{r.loaded ? t("rev.na") : t("common.loading")}</p>}
      {d && (
        <>
          <div className="flex flex-wrap gap-2"><Badge tone={d.complete ? "green" : "amber"}>{d.label || (d.complete ? t("rev.complete") : t("rev.partial"))}</Badge><Badge>{d.status}</Badge><Badge>tz {d.timezone}</Badge></div>
          <Card title={t("rev.markdown")}>{d.markdown ? <Markdown src={d.markdown} /> : <p className="text-sm">{t("rev.noMarkdown")}</p>}{d.narrative && <p className="mt-2 text-sm"><b>{t("rev.narrative")}:</b> {d.narrative}</p>}</Card>
          <Card title={t("rev.summaryJson")}>
            <p className="text-sm">{t("rev.budget")}: {t("bud.consumedWord")} {pct(d.budget?.consumed_fraction, 1)}, {t("bud.remainingWord")} {pct(d.budget?.remaining_fraction, 1)} ({d.budget?.basis})</p>
            <p className="text-sm">{t("rev.timelineEvents")} {(d.timeline ?? []).length} · {t("rev.actions")} {(d.actions ?? []).length} · {t("rev.ruledOut")} {(d.ruled_out ?? []).length} · {t("rev.agentErrors")} {(d.agent_errors ?? []).length}</p>
            {(d.follow_ups ?? []).length > 0 && <ul className="list-disc pl-5 text-sm">{d.follow_ups.map((f, i) => <li key={i}>{f}</li>)}</ul>}
            <details className="mt-2"><summary className="cursor-pointer text-sm">{t("rev.rawJson")}</summary><pre className="max-w-full overflow-auto text-xs">{JSON.stringify(d, null, 2)}</pre></details>
          </Card>
        </>
      )}
      </Body>
    </>
  );
}
