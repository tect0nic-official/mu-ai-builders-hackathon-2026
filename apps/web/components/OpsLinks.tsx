"use client";
import { useEffect, useState } from "react";
import { Card } from "./ui";

type PingState = "checking" | "up" | "down";
type OpsLink = { label: string; href: string; ping?: boolean };

const DOT: Record<PingState, string> = { checking: "bg-slate-400 dark:bg-slate-500", up: "bg-green-600 dark:bg-emerald-400", down: "bg-red-600 dark:bg-red-400" };
const PING_WORD: Record<PingState, string> = { checking: "checking", up: "up", down: "down" };

/** Empty or missing env value falls back to a default on the host the UI is served from (__HOST__ is resolved in the browser). */
const url = (value: string | undefined, fallback: string) => (value && value.trim() !== "" ? value.trim() : fallback);

const GITHUB_MAIN = "https://github.com/tect0nic-official/mu-ai-builders-hackathon-2026";

const GROUPS: { title: string; links: OpsLink[] }[] = [
  {
    title: "Observability",
    links: [
      { label: "Grafana", href: url(process.env.NEXT_PUBLIC_OPS_GRAFANA_URL, "http://__HOST__:3001") },
      { label: "Prometheus", href: url(process.env.NEXT_PUBLIC_OPS_PROMETHEUS_URL, "http://__HOST__:9090") },
      { label: "Prometheus alerts", href: url(process.env.NEXT_PUBLIC_OPS_PROMETHEUS_ALERTS_URL, "http://__HOST__:9090/alerts") },
      { label: "Loki (Grafana Explore)", href: url(process.env.NEXT_PUBLIC_OPS_LOKI_URL, "http://__HOST__:3001/explore") },
      { label: "Tempo (Grafana Explore)", href: url(process.env.NEXT_PUBLIC_OPS_TEMPO_URL, "http://__HOST__:3001/explore") },
      { label: "OTel Collector health", href: url(process.env.NEXT_PUBLIC_OPS_OTEL_HEALTH_URL, "http://__HOST__:13133") },
    ],
  },
  {
    title: "Platform",
    links: [
      { label: "API via nginx (/readyz)", href: url(process.env.NEXT_PUBLIC_OPS_API_READYZ_URL, "http://__HOST__:8080/readyz"), ping: true },
      { label: "api-1 metrics", href: url(process.env.NEXT_PUBLIC_OPS_API1_METRICS_URL, "http://__HOST__:8001/metrics"), ping: true },
      { label: "api-2 metrics", href: url(process.env.NEXT_PUBLIC_OPS_API2_METRICS_URL, "http://__HOST__:8002/metrics"), ping: true },
      { label: "worker metrics", href: url(process.env.NEXT_PUBLIC_OPS_WORKER_METRICS_URL, "http://__HOST__:8003/metrics"), ping: true },
      { label: "nginx status", href: url(process.env.NEXT_PUBLIC_OPS_NGINX_STATUS_URL, "http://__HOST__:8080/nginx_status") },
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

function useResolvedHref(href: string): string {
  const [resolved, setResolved] = useState(href.replace("__HOST__", "localhost"));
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
  return (
    <Card title="Ops links">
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
