import { useI18n } from "@/lib/i18n";
import type { Indicator } from "@/lib/types";
import { Badge, Card, fmt, pct } from "./ui";

export function IndicatorPanel({ ind }: { ind: Indicator }) {
  const { t } = useI18n();
  return (
    <Card title={`${t("sec.indicator")} · ${ind.service}`} right={<span className="text-xs text-slate-500 dark:text-slate-400">{t("ind.measured")} {fmt(ind.measured_at)}</span>}>
      <p className="mb-2 text-xs text-slate-600 dark:text-slate-400">{t("ind.window")} {fmt(ind.window_start)} – {fmt(ind.window_end)} · {t("ind.objective")} {pct(ind.objective, 3)} · {t("col.burn")} <b className="text-slate-900 dark:text-slate-100">{ind.burn_rate.toFixed(2)}x</b> · {t("tpl.budgetRemaining", { pct: pct(1 - ind.budget_consumed_fraction, 1) })}</p>
      {ind.flap && <p role="status" className="mb-2 rounded border border-amber-400 bg-amber-50 p-2 text-xs text-amber-900 dark:bg-amber-950 dark:text-amber-200">{ind.flap.note}{ind.flap.backoff_growing ? " (growing backoff)" : ""}</p>}
      <table className="w-full text-sm">
        <caption className="sr-only">{t("ind.raw")} / {t("ind.userVisible")}</caption>
        <thead><tr className="text-left text-slate-600 dark:text-slate-400"><th scope="col">{t("col.measure")}</th><th scope="col">{t("col.requests")}</th><th scope="col">{t("col.errors")}</th><th scope="col">{t("col.errorRate")}</th></tr></thead>
        <tbody>
          <tr><th scope="row" className="text-left font-normal">{t("ind.raw")}</th><td>{ind.raw_requests}</td><td>{ind.raw_errors}</td><td>{pct(ind.raw_error_rate)}</td></tr>
          <tr><th scope="row" className="text-left font-normal">{t("ind.userVisible")}</th><td>{ind.user_visible.requests}</td><td>{ind.user_visible.errors}</td><td className="font-semibold">{pct(ind.user_visible.error_rate)}</td></tr>
        </tbody>
      </table>
      {(ind.canary_health || ind.shed) && (
        <p className="mt-2 text-sm" title={t("ind.separate")}>
          {ind.canary_health && <span className="mr-4">{t("ind.canary")}: <b>{pct(ind.canary_health.error_rate)}</b> ({ind.canary_health.errors}/{ind.canary_health.requests})</span>}
          {ind.shed && <span>{t("ind.shed")}: <b>{pct(ind.shed.rate)}</b> ({ind.shed.rejected}/{ind.shed.requests})</span>}
        </p>
      )}
      <table className="mt-3 w-full text-sm">
        <caption className="text-left text-xs text-slate-600 dark:text-slate-400">{t("ind.exclusions")}</caption>
        <thead><tr className="text-left text-slate-600 dark:text-slate-400"><th scope="col">{t("col.rule")}</th><th scope="col">{t("col.enabled")}</th><th scope="col">{t("col.removed")}</th><th scope="col">{t("col.rateWithout")}</th></tr></thead>
        <tbody>{ind.exclusions.map((e) => (
          <tr key={e.id}><th scope="row" className="text-left font-normal">{e.id}</th><td>{e.enabled ? t("common.yes") : t("common.no")}</td><td>{e.removed}</td><td>{pct(e.error_rate_without_rule)}</td></tr>
        ))}</tbody>
      </table>
      <table className="mt-3 w-full text-sm">
        <caption className="text-left text-xs text-slate-600 dark:text-slate-400">{t("ind.ladder")}</caption>
        <thead><tr className="text-left text-slate-600 dark:text-slate-400"><th scope="col">{t("col.tier")}</th><th scope="col">{t("col.factor")}</th><th scope="col">{t("col.long")}</th><th scope="col">{t("col.short")}</th><th scope="col">{t("col.state")}</th></tr></thead>
        <tbody>{ind.ladder.map((tr) => (
          <tr key={tr.tier}>
            <th scope="row" className="text-left font-normal" title={t("tpl.ladderTier", { tier: tr.tier, burn: tr.long_burn?.toFixed(2) ?? "n/a", factor: tr.factor })}>T{tr.tier}</th><td>{tr.factor}x</td>
            <td>{tr.long} · {tr.long_burn?.toFixed(2) ?? "n/a"}</td><td>{tr.short} · {tr.short_burn?.toFixed(2) ?? "n/a"}</td>
            <td>{tr.insufficient_data ? <Badge tone="gray">{t("ind.insufficient")}</Badge> : tr.firing ? <Badge tone="red">{t("ind.firing")}</Badge> : <Badge tone="green">{t("ind.ok")}</Badge>}</td>
          </tr>
        ))}</tbody>
      </table>
    </Card>
  );
}
