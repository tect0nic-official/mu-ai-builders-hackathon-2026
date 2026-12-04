"use client";
import { api } from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import { usePoll } from "@/lib/hooks";
import { SkeletonRows } from "@/components/ServicesTable";
import { Body, Empty, Card, ConsoleHeader, ErrorBox, PageHeader, Scroll, Stats, dim, pct } from "@/components/ui";

export default function CalibrationPage() {
  const { t, te } = useI18n();
  const c = usePoll(api.calibration, null, 10000);
  const d = c.data;
  return (
    <>
      <ConsoleHeader>
        <PageHeader title={t("cal.title")} subtitle={t("sub.calibration")} />
        <Stats items={[{ label: t("cal.count"), value: d ? d.count : "—" }, { label: "Brier", value: d?.brier_score == null ? "—" : d.brier_score.toFixed(3) }]} />
      </ConsoleHeader>
      <Body>
      <ErrorBox error={c.error} />
      {!d && (c.loaded ? <Empty>{t("cal.na")}</Empty> : <Card title={t("cal.title")}><SkeletonRows rows={4} cols={7} /></Card>)}
      {d && (d.buckets ?? []).length === 0 && <Empty>{t("cal.noReviews")}</Empty>}
      {d && (
        <Card title={t("cal.reviewed")} right={<span className="text-sm">n={d.count} · Brier {d.brier_score == null ? t("cal.noReviews") : d.brier_score.toFixed(3)}</span>}>
          <Scroll><table className="tbl">
            <caption className="sr-only">{t("cal.buckets")}</caption>
            <thead><tr><th scope="col">{t("cal.confidence")}</th><th scope="col" className="num">{t("cal.count")}</th><th scope="col" className="num">{t("cal.confirmed")}</th><th scope="col" className="num">{t("cal.declined")}</th><th scope="col" className="num">{t("cal.corrected")}</th><th scope="col" className="num">{t("cal.accuracy")}</th><th scope="col" className="num">{t("cal.stated")}</th></tr></thead>
            <tbody>{(d.buckets ?? []).map((b) => <tr key={b.confidence}><th scope="row">{te("conf", b.confidence)}</th><td className="num">{b.count}</td><td className="num">{b.confirmed}</td><td className="num">{b.declined}</td><td className="num">{b.corrected}</td><td className="num">{pct(b.accuracy, 0)}</td><td className="num">{pct(b.stated_probability, 0)}</td></tr>)}</tbody>
          </table></Scroll>
          <p className={`mt-3 text-sm ${dim}`}><b>{t("cal.note")}:</b> {d.note || t("cal.defaultNote")}</p>
        </Card>
      )}
      </Body>
    </>
  );
}
