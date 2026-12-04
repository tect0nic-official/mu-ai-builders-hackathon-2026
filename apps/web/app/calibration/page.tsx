"use client";
import Link from "next/link";
import { api } from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import { usePoll } from "@/lib/hooks";
import { LangToggle } from "@/components/LangToggle";
import { RoleSwitcher } from "@/components/RoleSwitcher";
import { ThemeToggle } from "@/components/ThemeToggle";
import { Card, ErrorBox, Scroll, pct } from "@/components/ui";

export default function CalibrationPage() {
  const { t, te } = useI18n();
  const c = usePoll(api.calibration, null, 10000);
  const d = c.data;
  return (
    <main className="mx-auto max-w-4xl space-y-3 p-3">
      <div className="flex items-center justify-between gap-2"><Link href="/" className="text-sm text-blue-700 dark:text-sky-400">← {t("nav.dashboard")}</Link><div className="flex items-center gap-2"><RoleSwitcher /><LangToggle /><ThemeToggle /></div></div>
      <h1 className="text-lg font-semibold">{t("cal.title")}</h1>
      <ErrorBox error={c.error} />
      {!d && <p className="text-slate-600 dark:text-slate-400">{c.loaded ? t("cal.na") : t("common.loading")}</p>}
      {d && (
        <Card title={t("cal.reviewed")} right={<span className="text-sm">n={d.count} · Brier {d.brier_score == null ? t("cal.noReviews") : d.brier_score.toFixed(3)}</span>}>
          <Scroll><table className="w-full text-sm">
            <caption className="sr-only">{t("cal.buckets")}</caption>
            <thead><tr className="text-left text-slate-600 dark:text-slate-400"><th scope="col">{t("cal.confidence")}</th><th scope="col">{t("cal.count")}</th><th scope="col">{t("cal.confirmed")}</th><th scope="col">{t("cal.declined")}</th><th scope="col">{t("cal.corrected")}</th><th scope="col">{t("cal.accuracy")}</th><th scope="col">{t("cal.stated")}</th></tr></thead>
            <tbody>{(d.buckets ?? []).map((b) => <tr key={b.confidence} className="border-t border-slate-200 dark:border-slate-800"><th scope="row" className="text-left font-normal">{te("conf", b.confidence)}</th><td>{b.count}</td><td>{b.confirmed}</td><td>{b.declined}</td><td>{b.corrected}</td><td>{pct(b.accuracy, 0)}</td><td>{pct(b.stated_probability, 0)}</td></tr>)}</tbody>
          </table></Scroll>
          <p className="mt-2 text-sm text-slate-700 dark:text-slate-300"><b>{t("cal.note")}:</b> {d.note || t("cal.defaultNote")}</p>
        </Card>
      )}
    </main>
  );
}
