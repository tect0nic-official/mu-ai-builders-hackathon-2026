"use client";
import { useEffect, useState } from "react";
import { useI18n } from "@/lib/i18n";
import { Card } from "./ui";

type PingState = "checking" | "up" | "down";
type OpsLink = { label: string; href: string; ping?: boolean };

const DOT: Record<PingState, string> = { checking: "bg-slate-400 dark:bg-slate-500", up: "bg-green-600 dark:bg-emerald-400", down: "bg-red-600 dark:bg-red-400" };
const PING_WORD: Record<PingState, string> = { checking: "checking", up: "up", down: "down" };

/** Empty or missing env value falls back to a default on the host the UI is served from (__HOST__ is resolved in the browser). */
export const url = (value: string | undefined, fallback: string) => (value && value.trim() !== "" ? value.trim() : fallback);

export const GITHUB_MAIN = "https://github.com/tect0nic-official/mu-ai-builders-hackathon-2026";

const GROUPS: { title: string; links: OpsLink[] }[] = [
  {
    title: "Observability",
    links: [
      { label: "Grafana", href: url(process.env.NEXT_PUBLIC_OPS_GRAFANA_URL, "http://160.25.5.64:3001") },
      { label: "Prometheus", href: url(process.env.NEXT_PUBLIC_OPS_PROMETHEUS_URL, "http://160.25.5.64:9090") },
      { label: "Prometheus alerts", href: url(process.env.NEXT_PUBLIC_OPS_PROMETHEUS_ALERTS_URL, "http://160.25.5.64:9090/alerts") },
      { label: "Loki (Grafana Explore)", href: url(process.env.NEXT_PUBLIC_OPS_LOKI_URL, "http://160.25.5.64:3001/explore") },
      { label: "Tempo (Grafana Explore)", href: url(process.env.NEXT_PUBLIC_OPS_TEMPO_URL, "http://160.25.5.64:3001/explore") },
      { label: "OTel Collector health", href: url(process.env.NEXT_PUBLIC_OPS_OTEL_HEALTH_URL, "http://160.25.5.64:13133") },
    ],
  },
  {
    title: "Platform",
    links: [
      { label: "API via nginx (/readyz)", href: url(process.env.NEXT_PUBLIC_OPS_API_READYZ_URL, "/api/readyz"), ping: true },
      { label: "API metrics (via nginx LB)", href: url(process.env.NEXT_PUBLIC_OPS_API_METRICS_URL, "/api/metrics"), ping: true },
      { label: "Prometheus targets (each api pod + worker)", href: url(process.env.NEXT_PUBLIC_OPS_PROM_TARGETS_URL, "http://160.25.5.64:9090/targets") },
      { label: "nginx status", href: url(process.env.NEXT_PUBLIC_OPS_NGINX_STATUS_URL, "http://160.25.5.64:8080/nginx_status") },
    ],
  },
  {
    title: "Docs",
    links: [
      { label: "GitHub repo", href: url(process.env.NEXT_PUBLIC_OPS_GITHUB_URL, GITHUB_MAIN) },
      { label: "README", href: url(process.env.NEXT_PUBLIC_OPS_README_URL, `${GITHUB_MAIN}/blob/main/README.md`) },
      { label: "docs/DEMO.md", href: url(process.env.NEXT_PUBLIC_OPS_DEMO_URL, `${GITHUB_MAIN}/blob/main/docs/DEMO.md`) },
      { label: "rnd/", href: url(process.env.NEXT_PUBLIC_OPS_RND_URL, `${GITHUB_MAIN}/tree/main/rnd`) },
    ],
  },
];

/** No-cors reachability probe: resolves when the host answers, rejects on refusal/timeout. */
function usePing(href: string, enabled: boolean): PingState {
  const [state, setState] = useState<PingState>("checking");
  useEffect(() => {
    if (!enabled) return;
    let live = true;
    const ping = async () => {
      const controller = new AbortController();
      const timer = setTimeout(() => controller.abort(), 2000);
      try {
        await fetch(href, { mode: "no-cors", cache: "no-store", signal: controller.signal });
        if (live) setState("up");
      } catch {
        if (live) setState("down");
      } finally {
        clearTimeout(timer);
      }
    };
    void ping();
    const interval = setInterval(() => {
      if (!document.hidden) void ping();
    }, 15000);
    return () => {
      live = false;
      clearInterval(interval);
    };
  }, [href, enabled]);
  return state;
}

export function useResolvedHref(href: string): string {
  const [resolved, setResolved] = useState(() => href.replace("__HOST__", typeof window !== "undefined" ? window.location.hostname : "localhost"));
  useEffect(() => {
    setResolved(href.replace("__HOST__", window.location.hostname));
  }, [href]);
  return resolved;
}

function OpsLinkItem({ label, href: rawHref, ping }: OpsLink) {
  const href = useResolvedHref(rawHref);
  const state = usePing(href, !!ping);
  return (
    <li>
      <a href={href} target="_blank" rel="noopener noreferrer" className="text-blue-700 underline-offset-2 hover:underline dark:text-sky-400">
        {label}
      </a>
      {ping && (
        <span
          role="img"
          aria-label={`${label} ${PING_WORD[state]}`}
          title={PING_WORD[state]}
          className={`ml-1.5 inline-block h-2 w-2 rounded-full align-middle ${DOT[state]}`}
        />
      )}
    </li>
  );
}

/** Quick links to the observability stack, running services and project docs. */
export function OpsLinks() {
  const { t } = useI18n();
  return (
    <Card title={t("sec.opsLinks")}>
      <div className="grid gap-3 sm:grid-cols-3">
        {GROUPS.map((group) => (
          <div key={group.title}>
            <h3 className="mb-1 text-xs font-medium uppercase tracking-wide text-slate-500 dark:text-slate-400">{group.title}</h3>
            <ul className="space-y-1 text-sm">
              {group.links.map((link) => (
                <OpsLinkItem key={link.label} {...link} />
              ))}
            </ul>
          </div>
        ))}
      </div>
    </Card>
  );
}

/** Raw (unresolved) URLs for the sidebar links; resolve with useResolvedHref. */
export const OPS_URLS = {
  grafana: url(process.env.NEXT_PUBLIC_OPS_GRAFANA_URL, "http://160.25.5.64:3001"),
  prometheus: url(process.env.NEXT_PUBLIC_OPS_PROMETHEUS_URL, "http://160.25.5.64:9090"),
  loki: url(process.env.NEXT_PUBLIC_OPS_LOKI_URL, "http://160.25.5.64:3001/explore"),
  otel: url(process.env.NEXT_PUBLIC_OPS_OTEL_HEALTH_URL, "http://160.25.5.64:13133"),
  uiGuide: `${GITHUB_MAIN}/blob/main/docs/UI-GUIDE.md`,
  readme: url(process.env.NEXT_PUBLIC_OPS_README_URL, `${GITHUB_MAIN}/blob/main/README.md`),
};
