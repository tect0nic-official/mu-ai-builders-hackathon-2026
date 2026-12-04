"use client";
import { ApiError } from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import type { ServiceSLI, ServiceSLIs } from "@/lib/types";
import { Badge, Card, dim, ErrorBox, pct, type Tone, Scroll } from "@/components/ui";

// no_data is unknown, not healthy: rendered red/loud on purpose.
const TONE: Record<ServiceSLI["status"], Tone> = { ok: "green", burning: "amber", page: "red", no_data: "red", internal_only: "gray" };

export function SkeletonRows({ rows = 4, cols = 6 }: { rows?: number; cols?: number }) {
  return (
    <div role="status" aria-busy="true" className="space-y-2" aria-label="loading">
      {Array.from({ length: rows }, (_, r) => (
        <div key={r} className="flex gap-3">
          {Array.from({ length: cols }, (_, c) => <div key={c} className={`h-4 animate-pulse rounded bg-slate-200 dark:bg-slate-800 ${c === 0 ? "w-1/4" : "flex-1"}`} />)}
        </div>
      ))}
    </div>
  );
}

const burnCls = (b: number | null) => (b == null ? "" : b >= 6 ? "font-semibold text-red-700 dark:text-red-400" : b >= 1 ? "font-medium text-amber-700 dark:text-amber-400" : "");

export function ServicesTable({ data, error }: { data: ServiceSLIs | null; error: ApiError | null }) {
  const { t } = useI18n();
  const rows = data?.services ?? [];
  const loading = data == null && !error;
  const sorted = [...rows].sort((a, b) => Number(b.user_path) - Number(a.user_path));
  return (
    <Card title={t("sec.services")} right={data?.scenario ? <Badge tone="blue">{data.scenario}</Badge> : undefined}>
      <ErrorBox error={error} />
      {loading && <SkeletonRows />}
      {!loading && rows.length === 0 && (
        <div className="rounded-md border border-dashed border-slate-300 bg-slate-50 p-5 text-center dark:border-slate-700 dark:bg-slate-900/60">
          <p className="text-sm font-medium text-slate-800 dark:text-slate-200">{t("ov.noServices")}</p>
          {data?.note && <p className={`mx-auto mt-1 max-w-xl text-xs ${dim}`}>{data.note}</p>}
          <p className={`mx-auto mt-2 max-w-xl text-xs ${dim}`}>{t("svc.offPathNote")}</p>
        </div>
      )}
      {rows.length > 0 && (
        <Scroll><table className="tbl">
          <caption className="sr-only">{t("sec.services")}</caption>
          <thead><tr><th scope="col">{t("col.service")}</th><th scope="col">{t("col.userPath")}</th><th scope="col">{t("col.status")}</th><th scope="col" className="num">{t("col.sli")}</th><th scope="col" className="num">{t("col.burn")}</th><th scope="col" className="num">{t("col.budget")}</th></tr></thead>
          <tbody>
            {sorted.map((s) => (
              <tr key={s.service}>
                <th scope="row">{s.service}{s.source === "counter" && <> <Badge tone="gray" title={s.note}>counter-based</Badge></>}</th>
                <td>{s.user_path ? <Badge tone="blue">{t("common.yes")}</Badge> : <span className={dim}>{t("common.no")}</span>}</td>
                <td><Badge tone={TONE[s.status]} title={s.note}>{t(`svc.status.${s.status}`)}</Badge></td>
                <td className="num">{pct(s.sli, 3)}</td>
                <td className={`num ${burnCls(s.burn_rate)}`}>{s.burn_rate == null ? "n/a" : `${s.burn_rate.toFixed(1)}x`}</td>
                <td className="num">{pct(s.budget_remaining_fraction, 1)}</td>
              </tr>
            ))}
          </tbody>
        </table></Scroll>
      )}
      <p className={`mt-2 text-xs ${dim}`}>{t("svc.offPathNote")} {t("svc.noDataNote")}</p>
    </Card>
  );
}
