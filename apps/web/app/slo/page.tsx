"use client";
import Link from "next/link";
import { useState } from "react";
import { api, getRole } from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import { useMutation, usePoll } from "@/lib/hooks";
import { SkeletonRows } from "@/components/ServicesTable";
import { Badge, Body, Btn, Card, ConsoleHeader, Empty, ErrorBox, PageHeader, Scroll, Stats, dim, fmt, inputCls, linkCls, num, pct } from "@/components/ui";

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
    <>
      <ConsoleHeader>
        <PageHeader title={t("sl.title")} subtitle={t("sub.slo")} />
        <Stats items={[
          { label: t("sl.objective"), value: s ? pct(s.objective, 3) : "—" },
          { label: t("sl.window"), value: s ? `${s.window_days}d` : "—" },
          { label: t("sl.version", { v: "" }).trim(), value: s ? `v${s.version}` : "—" },
          { label: t("sl.firing"), value: String((incs.data ?? []).filter((x) => x.indicator.ladder.some((l) => l.firing)).length) },
        ]} />
      </ConsoleHeader>
      <Body>
      <ErrorBox error={slo.error} />
      {!s && !slo.error && <Card title={t("sl.title")}><SkeletonRows rows={3} cols={4} /></Card>}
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
          <Scroll><table className="tbl">
            <caption className="sr-only">{t("ind.ladder")}</caption>
            <thead><tr><th scope="col">{t("col.tier")}</th><th scope="col" className="num">{t("col.factor")}</th><th scope="col">{t("col.long")}</th><th scope="col">{t("col.short")}</th></tr></thead>
            <tbody>{s.burn_rate_ladder.map((x) => <tr key={x.tier}><th scope="row">T{x.tier}</th><td className="num">{x.factor}x</td><td>{x.long}</td><td>{x.short}</td></tr>)}</tbody>
          </table></Scroll>
        </Card>
      )}
      <Card title={t("sl.incidents")}>
        <Scroll><table className="tbl">
          <thead><tr><th scope="col">ID</th><th scope="col" className="num">{t("ind.objective")}</th><th scope="col" className="num">{t("col.burn")}</th><th scope="col">{t("sl.firing")}</th></tr></thead>
          <tbody>{(incs.data ?? []).map((i) => {
            const firing = i.indicator.ladder.filter((x) => x.firing).length;
            return <tr key={i.id}><th scope="row"><Link className={linkCls} href={`/incidents/${i.id}`}>{i.id}</Link></th><td className="num">{pct(i.indicator.objective, 3)}</td><td className="num font-semibold">{num(i.indicator.burn_rate, 2)}x</td><td><Badge tone={firing ? "red" : "green"}>{firing}/{i.indicator.ladder.length}</Badge></td></tr>;
          })}</tbody>
        </table></Scroll>
        {(incs.data ?? []).length === 0 && <Empty>{t("sl.none")}</Empty>}
      </Card>
      </Body>
    </>
  );
}
