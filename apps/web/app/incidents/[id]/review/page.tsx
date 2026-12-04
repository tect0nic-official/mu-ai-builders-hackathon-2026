"use client";
import Link from "next/link";
import { use } from "react";
import { api } from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import { usePoll } from "@/lib/hooks";
import { LangToggle } from "@/components/LangToggle";
import { RoleSwitcher } from "@/components/RoleSwitcher";
import { ThemeToggle } from "@/components/ThemeToggle";
import { Badge, Card, ErrorBox, pct } from "@/components/ui";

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
    <main className="mx-auto max-w-4xl space-y-3 p-3">
      <div className="flex items-center justify-between gap-2"><Link href={`/incidents/${encodeURIComponent(id)}`} className="text-sm text-blue-700 dark:text-sky-400">← {t("rev.incident")}</Link><div className="flex items-center gap-2"><RoleSwitcher /><LangToggle /><ThemeToggle /></div></div>
      <h1 className="text-lg font-semibold">{t("rev.title")} <code>{id}</code></h1>
      <ErrorBox error={r.error} />
      {!d && <p className="text-slate-600 dark:text-slate-400">{r.loaded ? t("rev.na") : t("common.loading")}</p>}
      {d && (
        <>
          <div className="flex flex-wrap gap-2"><Badge tone={d.complete ? "green" : "amber"}>{d.label || (d.complete ? t("rev.complete") : t("rev.partial"))}</Badge><Badge>{d.status}</Badge><Badge>tz {d.timezone}</Badge></div>
          <Card title={t("rev.markdown")}>{d.markdown ? <Markdown src={d.markdown} /> : <p className="text-sm">{t("rev.noMarkdown")}</p>}{d.narrative && <p className="mt-2 text-sm"><b>{t("rev.narrative")}:</b> {d.narrative}</p>}</Card>
          <Card title={t("rev.summaryJson")}>
            <p className="text-sm">{t("rev.budget")}: {t("bud.consumedWord")} {pct(d.budget?.consumed_fraction, 1)}, {t("bud.remainingWord")} {pct(d.budget?.remaining_fraction, 1)} ({d.budget?.basis})</p>
            <p className="text-sm">{t("rev.timelineEvents")} {(d.timeline ?? []).length} · {t("rev.actions")} {(d.actions ?? []).length} · {t("rev.ruledOut")} {(d.ruled_out ?? []).length} · {t("rev.agentErrors")} {(d.agent_errors ?? []).length}</p>
            {(d.follow_ups ?? []).length > 0 && <ul className="list-disc pl-5 text-sm">{d.follow_ups.map((f, i) => <li key={i}>{f}</li>)}</ul>}
            <details className="mt-2"><summary className="cursor-pointer text-sm">{t("rev.rawJson")}</summary><pre className="overflow-auto text-xs">{JSON.stringify(d, null, 2)}</pre></details>
          </Card>
        </>
      )}
    </main>
  );
}
