"use client";
import { api } from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import { usePoll } from "@/lib/hooks";
import type { ServiceSLI, ServiceSLIs } from "@/lib/types";
import { Badge, Card, dim, ErrorBox, pct, type Tone, Scroll } from "@/components/ui";

const DEMO: ServiceSLIs = { scenario: "A", note: "", services: [] };
const TONE: Record<ServiceSLI["status"], Tone> = { ok: "green", burning: "amber", page: "red", no_data: "red", internal_only: "gray" };

export function ServicesTable({ scenario }: { scenario: string }) {
  const { t } = useI18n();
  const d = usePoll(() => api.serviceSLIs(scenario), DEMO);
  return (
    <Card title={t("sec.services")} right={<span className={`text-xs ${dim}`}>{scenario}</span>}>
      <ErrorBox error={d.error} />
      <Scroll><table className="tbl">
        <caption className="sr-only">{t("sec.services")}</caption>
        <thead><tr><th scope="col">{t("col.service")}</th><th scope="col">{t("col.userPath")}</th><th scope="col">{t("col.status")}</th><th scope="col" className="num">{t("col.sli")}</th><th scope="col" className="num">{t("col.burn")}</th><th scope="col" className="num">{t("col.budget")}</th></tr></thead>
        <tbody>
          {(d.data?.services ?? []).map((s) => (
            <tr key={s.service}>
              <th scope="row">{s.service}</th>
              <td>{s.user_path ? t("common.yes") : t("common.no")}</td>
              <td><Badge tone={TONE[s.status]} title={s.note}>{t(`svc.status.${s.status}`)}</Badge></td>
              <td className="num">{pct(s.sli, 3)}</td><td className="num">{s.burn_rate == null ? "n/a" : `${s.burn_rate.toFixed(1)}x`}</td><td className="num">{pct(s.budget_remaining_fraction, 1)}</td>
            </tr>
          ))}
        </tbody>
      </table></Scroll>
      <p className={`mt-1 text-xs ${dim}`}>{t("svc.offPathNote")} {t("svc.noDataNote")}</p>
    </Card>
  );
}
