"use client";
import Link from "next/link";
import { useState } from "react";
import { api, getRole } from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import { useMutation, usePoll } from "@/lib/hooks";
import { LangToggle } from "@/components/LangToggle";
import { RoleSwitcher } from "@/components/RoleSwitcher";
import { ThemeToggle } from "@/components/ThemeToggle";
import { Badge, Btn, Card, ErrorBox, Scroll, dim, fmt, inputCls, num, pct } from "@/components/ui";

export default function SloPage() {
  const { t } = useI18n();
  const slo = usePoll(api.slo, null, 3000);
  const incs = usePoll(api.incidents, [], 3000);
  const [obj, setObj] = useState("");
  const [days, setDays] = useState("");
  const [done, setDone] = useState("");
  const put = useMutation(
    (arg: { objective?: number; window_days?: number }, key) => api.putSlo(arg, key),
    (r) => {
      setDone(t("sl.applied", { v: String(r.version ?? ""), n: String(r.recomputed_incidents ?? 0) }));
      void slo.refresh();
      void incs.refresh();
    },
  );
  const s = slo.data;
  const canEdit = getRole() === "approver" || getRole() === "admin";
  const submit = () => {
    const arg: { objective?: number; window_days?: number } = {};
    if (obj !== "") arg.objective = Number(obj) / 100;
    if (days !== "") arg.window_days = Number(days);
    setDone("");
    void put.run(arg);
  };
  return (
    <main className="mx-auto max-w-4xl space-y-3 p-3">
      <div className="flex items-center justify-between gap-2"><Link href="/" className="text-sm text-blue-700 dark:text-sky-400">← {t("nav.dashboard")}</Link><div className="flex items-center gap-2"><RoleSwitcher /><LangToggle /><ThemeToggle /></div></div>
      <h1 className="text-lg font-semibold">{t("sl.title")}</h1>
      <ErrorBox error={slo.error} />
      {s && (
        <Card title={`${pct(s.objective, 3)} · ${s.window_days}d`} right={<span className="text-sm">{t("sl.version", { v: s.version })} · {s.version === 0 ? t("sl.baseline") : `${t("sl.by", { who: s.updated_by ?? "" })}${s.updated_at ? " · " + fmt(s.updated_at) : ""}`}</span>}>
          <p className={`mb-2 text-sm ${dim}`}>{t("sl.help")}</p>
          <form className="flex flex-wrap items-end gap-2" onSubmit={(e) => { e.preventDefault(); submit(); }}>
            <label className="text-sm">{t("sl.objective")}<input inputMode="decimal" className={inputCls} placeholder={String(s.objective * 100)} value={obj} onChange={(e) => setObj(e.target.value)} /></label>
            <label className="text-sm">{t("sl.window")}<input inputMode="numeric" className={inputCls} placeholder={String(s.window_days)} value={days} onChange={(e) => setDays(e.target.value)} /></label>
            <Btn tone="blue" pending={put.pending} disabled={(obj === "" && days === "") || !canEdit} onClick={submit}>{t("sl.apply")}</Btn>
          </form>
          {!canEdit && <p className={`mt-1 text-xs ${dim}`}>{t("sl.approverOnly")}</p>}
          <ErrorBox error={put.error} />
          {done && <p role="status" className="mt-1 text-sm text-green-700 dark:text-green-400">{done}</p>}
          <Scroll><table className="mt-3 w-full text-sm">
            <caption className="sr-only">{t("ind.ladder")}</caption>
            <thead><tr className={`text-left ${dim}`}><th scope="col">{t("col.tier")}</th><th scope="col">{t("col.factor")}</th><th scope="col">{t("col.long")}</th><th scope="col">{t("col.short")}</th></tr></thead>
            <tbody>{s.burn_rate_ladder.map((x) => <tr key={x.tier}><th scope="row" className="text-left font-normal">T{x.tier}</th><td>{x.factor}x</td><td>{x.long}</td><td>{x.short}</td></tr>)}</tbody>
          </table></Scroll>
        </Card>
      )}
      <Card title={t("sl.incidents")}>
        {(incs.data ?? []).length === 0 && <p className={dim}>{t("sl.none")}</p>}
        <Scroll><table className="w-full text-sm">
          <thead><tr className={`text-left ${dim}`}><th scope="col">ID</th><th scope="col">{t("ind.objective")}</th><th scope="col">{t("col.burn")}</th><th scope="col">{t("sl.firing")}</th></tr></thead>
          <tbody>{(incs.data ?? []).map((i) => {
            const firing = i.indicator.ladder.filter((x) => x.firing).length;
            return <tr key={i.id} className="border-t border-slate-200 dark:border-slate-800"><th scope="row" className="text-left font-normal"><Link className="text-blue-700 underline dark:text-sky-400" href={`/incidents/${i.id}`}>{i.id}</Link></th><td>{pct(i.indicator.objective, 3)}</td><td className="font-semibold">{num(i.indicator.burn_rate, 2)}x</td><td><Badge tone={firing ? "red" : "green"}>{firing}/{i.indicator.ladder.length}</Badge></td></tr>;
          })}</tbody>
        </table></Scroll>
      </Card>
    </main>
  );
}
