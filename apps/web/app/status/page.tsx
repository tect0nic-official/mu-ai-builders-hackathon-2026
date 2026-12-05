"use client";
import { api } from "@/lib/api";
import { usePoll } from "@/lib/hooks";
import type { Health, HealthStatus, Incident } from "@/lib/types";
import { Badge, Body, Card, ConsoleHeader, PageHeader, dim, fmt, type Tone } from "@/components/ui";

type Overall = { label: string; tone: Tone; box: string };

const OVERALL: Record<"ok" | "degraded" | "down" | "unknown", Overall> = {
  ok: { label: "All systems operational", tone: "green", box: "border-green-200 bg-green-50 text-green-800 dark:border-green-800 dark:bg-green-950/60 dark:text-green-200" },
  degraded: { label: "Degraded", tone: "amber", box: "border-amber-200 bg-amber-50 text-amber-800 dark:border-amber-800 dark:bg-amber-950/60 dark:text-amber-200" },
  down: { label: "Major outage", tone: "red", box: "border-red-200 bg-red-50 text-red-800 dark:border-red-800 dark:bg-red-950/60 dark:text-red-200" },
  unknown: { label: "Status unavailable", tone: "gray", box: "border-slate-300 bg-slate-100 text-slate-700 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-300" },
};
const DOT: Record<HealthStatus, string> = { up: "bg-emerald-500", down: "bg-red-500", unknown: "bg-slate-400" };
const WORD: Record<HealthStatus, string> = { up: "Operational", down: "Down", unknown: "Unknown" };

function overallStatus(health: Health | null, active: number): keyof typeof OVERALL {
  if (!health) return "unknown";
  if (health.status === "down") return "down";
  if (health.status === "degraded" || active > 0) return "degraded";
  return "ok";
}

function countIncidents(list: Incident[]) {
  const active = list.filter((i) => i.status !== "RESOLVED").length;
  const review = list.filter((i) => i.status === "NEEDS_REVIEW" || i.status === "ESCALATED").length;
  return { total: list.length, active, review };
}

export default function StatusPage() {
  const health = usePoll(api.health, null, 10000);
  const incs = usePoll(api.incidents, [], 10000);
  const svcs = usePoll(api.services, [], 10000);
  const c = countIncidents(incs.data ?? []);
  const key = overallStatus(health.data, c.active);
  const o = OVERALL[key];
  const checks = Object.entries(health.data?.checks ?? {});
  const updated = health.data?.time ? fmt(health.data.time) : "—";
  return (
    <>
      <ConsoleHeader>
        <PageHeader title="System status" subtitle="Public, read-only platform and mesh health" />
      </ConsoleHeader>
      <Body>
        <div className="mx-auto max-w-4xl space-y-4">
          <div role="status" aria-live="polite" className={`flex items-center gap-3 rounded-xl border p-5 ${o.box}`}>
            <span aria-hidden className={`h-3 w-3 shrink-0 rounded-full ${key === "ok" ? "bg-emerald-500" : key === "degraded" ? "bg-amber-500" : key === "down" ? "bg-red-500" : "bg-slate-400"}`} />
            <div className="text-xl font-semibold tracking-tight sm:text-2xl">{o.label}</div>
          </div>
          <Card title="Components" right={<span className={`text-xs ${dim}`}>{svcs.data?.length ?? 0} mesh services monitored</span>}>
            {checks.length === 0 ? (
              <p className={`text-sm ${dim}`}>{health.loaded ? "Health data unavailable." : "Loading…"}</p>
            ) : (
              <ul className="grid gap-2 sm:grid-cols-2">
                {checks.map(([name, ch]) => (
                  <li key={name} className="flex items-center justify-between gap-2 rounded-lg border border-slate-200 px-3 py-2 dark:border-slate-800">
                    <span className="flex items-center gap-2 text-sm font-medium capitalize text-slate-900 dark:text-slate-100">
                      <span aria-hidden className={`h-2.5 w-2.5 rounded-full ${DOT[ch.status]}`} />{name}
                    </span>
                    <span className={`text-xs ${dim}`}>{WORD[ch.status]}{ch.status === "up" ? ` · ${Math.round(ch.latency_ms)} ms` : ""}</span>
                  </li>
                ))}
              </ul>
            )}
          </Card>
          <Card title="Incidents">
            <div className="grid grid-cols-3 gap-2 text-center">
              <div><div className="text-2xl font-semibold">{c.total}</div><div className={`text-xs ${dim}`}>Total</div></div>
              <div><div className="text-2xl font-semibold">{c.active}</div><div className={`text-xs ${dim}`}>Active</div></div>
              <div><div className="text-2xl font-semibold">{c.review}</div><div className={`text-xs ${dim}`}>Needs review</div></div>
            </div>
          </Card>
          <div className={`flex flex-wrap items-center justify-between gap-2 text-xs ${dim}`}>
            <span>Last updated {updated} · refreshes every 10s</span>
            <Badge tone="gray">DEMO · FICTIONAL</Badge>
          </div>
        </div>
      </Body>
    </>
  );
}
