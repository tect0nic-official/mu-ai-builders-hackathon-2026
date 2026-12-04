"use client";
import { api } from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import { usePoll } from "@/lib/hooks";
import type { ServiceSLI, ServiceSLIs } from "@/lib/types";
import { Badge, Card, dim, ErrorBox, pct, type Tone } from "@/components/ui";

const DEMO: ServiceSLIs = { scenario: "A", note: "", services: [] };
const TONE: Record<ServiceSLI["status"], Tone> = { ok: "green", burning: "amber", page: "red", no_data: "red", internal_only: "gray" };

export function ServicesTable({ scenario }: { scenario: string }) {
  const { t } = useI18n();
  const d = usePoll(() => api.serviceSLIs(scenario), DEMO);
  return (
    <Card title={t("sec.services")} right={<span className={`text-xs ${dim}`}>{scenario}</span>}>
      <ErrorBox error={d.error} />
      <table className="w-full text-sm">
        <caption className="sr-only">{t("sec.services")}</caption>
        <thead><tr className={`text-left ${dim}`}><th scope="col">{t("col.service")}</th><th scope="col">{t("col.userPath")}</th><th scope="col">{t("col.status")}</th><th scope="col">{t("col.sli")}</th><th scope="col">{t("col.burn")}</th><th scope="col">{t("col.budget")}</th></tr></thead>
        <tbody>
          {(d.data?.services ?? []).map((s) => (
            <tr key={s.service} className="border-t border-slate-200 dark:border-slate-800">
              <th scope="row" className="text-left font-normal">{s.service}</th>
              <td>{s.user_path ? t("common.yes") : t("common.no")}</td>
              <td><Badge tone={TONE[s.status]} title={s.note}>{t(`svc.status.${s.status}`)}</Badge></td>
              <td>{pct(s.sli, 3)}</td><td>{s.burn_rate == null ? "n/a" : `${s.burn_rate.toFixed(1)}x`}</td><td>{pct(s.budget_remaining_fraction, 1)}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <p className={`mt-1 text-xs ${dim}`}>{t("svc.offPathNote")} {t("svc.noDataNote")}</p>
    </Card>
  );
}
