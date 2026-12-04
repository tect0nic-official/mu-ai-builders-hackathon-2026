import type { Indicator } from "@/lib/types";
import { Badge, Card, fmt, pct } from "./ui";

export function IndicatorPanel({ ind }: { ind: Indicator }) {
  return (
    <Card title={`Indicator · ${ind.service}`} right={<span className="text-xs text-slate-500 dark:text-slate-400">measured {fmt(ind.measured_at)}</span>}>
      <p className="mb-2 text-xs text-slate-600 dark:text-slate-400">Window {fmt(ind.window_start)} – {fmt(ind.window_end)} · objective {pct(ind.objective, 3)} · burn <b className="text-slate-900 dark:text-slate-100">{ind.burn_rate.toFixed(2)}x</b> · budget {pct(ind.budget_consumed_fraction, 1)}</p>
      <table className="w-full text-sm">
        <caption className="sr-only">Raw versus user-visible error rate</caption>
        <thead><tr className="text-left text-slate-600 dark:text-slate-400"><th scope="col">Measure</th><th scope="col">Requests</th><th scope="col">Errors</th><th scope="col">Error rate</th></tr></thead>
        <tbody>
          <tr><th scope="row" className="text-left font-normal">Raw</th><td>{ind.raw_requests}</td><td>{ind.raw_errors}</td><td>{pct(ind.raw_error_rate)}</td></tr>
          <tr><th scope="row" className="text-left font-normal">User-visible</th><td>{ind.user_visible.requests}</td><td>{ind.user_visible.errors}</td><td className="font-semibold">{pct(ind.user_visible.error_rate)}</td></tr>
        </tbody>
      </table>
      <table className="mt-3 w-full text-sm">
        <caption className="text-left text-xs text-slate-600 dark:text-slate-400">Exclusions</caption>
        <thead><tr className="text-left text-slate-600 dark:text-slate-400"><th scope="col">Rule</th><th scope="col">Enabled</th><th scope="col">Removed</th><th scope="col">Rate without rule</th></tr></thead>
        <tbody>{ind.exclusions.map((e) => (
          <tr key={e.id}><th scope="row" className="text-left font-normal">{e.id}</th><td>{e.enabled ? "yes" : "no"}</td><td>{e.removed}</td><td>{pct(e.error_rate_without_rule)}</td></tr>
        ))}</tbody>
      </table>
      <table className="mt-3 w-full text-sm">
        <caption className="text-left text-xs text-slate-600 dark:text-slate-400">Burn-rate ladder</caption>
        <thead><tr className="text-left text-slate-600 dark:text-slate-400"><th scope="col">Tier</th><th scope="col">Factor</th><th scope="col">Long</th><th scope="col">Short</th><th scope="col">State</th></tr></thead>
        <tbody>{ind.ladder.map((t) => (
          <tr key={t.tier}>
            <th scope="row" className="text-left font-normal">T{t.tier}</th><td>{t.factor}x</td>
            <td>{t.long} · {t.long_burn?.toFixed(2) ?? "n/a"}</td><td>{t.short} · {t.short_burn?.toFixed(2) ?? "n/a"}</td>
            <td>{t.insufficient_data ? <Badge tone="gray">insufficient_data</Badge> : t.firing ? <Badge tone="red">firing</Badge> : <Badge tone="green">ok</Badge>}</td>
          </tr>
        ))}</tbody>
      </table>
    </Card>
  );
}
