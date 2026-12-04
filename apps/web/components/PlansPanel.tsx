"use client";
import { useEffect, useState } from "react";
import { api, paths } from "@/lib/api";
import { useMutation } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { Action, Incident, Plan } from "@/lib/types";
import { Badge, Btn, Card, ErrorBox, inputCls } from "./ui";

function ActionRow({ id, plan, a, onChange }: { id: string; plan: Plan; a: Action; onChange: () => void }) {
  const { t, te } = useI18n();
  const [reason, setReason] = useState("");
  const [edits, setEdits] = useState("");
  const [replayed, setReplayed] = useState(false);
  const exec = useMutation((_: null, key) => api.post<Incident>(paths.actions(id), { plan_id: plan.id, action_id: a.id, idempotency_key: key }, key), (r) => { setReplayed(!!r.replayed); onChange(); });
  const appr = useMutation((arg: { decision: string; edits?: unknown }, key) => api.post<Incident>(paths.approvals(id), { plan_id: plan.id, action_id: a.id, reason, ...arg }, key), onChange);
  const decide = (decision: string) => {
    if (decision === "edit") {
      try { void appr.run({ decision, edits: JSON.parse(edits) as unknown }); } catch { /* invalid json: ignore */ }
    } else void appr.run({ decision });
  };
  return (
    <tr className="align-top border-t border-slate-200 dark:border-slate-800">
      <th scope="row" className="text-left font-normal"><code>{a.kind}</code><br /><span className="text-xs text-slate-600 dark:text-slate-400">{a.target}</span></th>
      <td className="space-x-1">
        <Badge tone={a.idempotent ? "green" : "amber"}>{a.idempotent ? t("plan.idempotent") : t("plan.nonIdempotent")}</Badge>
        <Badge tone={a.reversible ? "green" : "red"}>{a.reversible ? t("plan.reversible") : t("plan.irreversible")}</Badge>
        <Badge tone={a.requires_approval ? "amber" : "gray"}>{a.requires_approval ? t("plan.needsApproval") : t("plan.noApproval")}</Badge>
        <Badge tone={a.blast_radius === "high" ? "red" : a.blast_radius === "medium" ? "amber" : "gray"}>{t("plan.blast")} {a.blast_radius}</Badge>
      </td>
      <td>
        <Badge tone={a.state === "refused" || a.state === "failed" ? "red" : a.state === "executed" ? "green" : a.state === "queued" ? "amber" : "blue"}>{te("act", a.state)}</Badge>
        {a.refusal && <p className="mt-1 text-xs text-red-700 dark:text-red-300">{t("tpl.guardBlocked", { guard: a.refusal.guard, reason: a.refusal.reason })}</p>}
        {replayed && <p className="mt-1"><Badge tone="purple">{t("plan.replayed")}</Badge></p>}
      </td>
      <td className="space-y-1">
        <input aria-label={`${t("common.reason")}: ${a.kind}`} placeholder={t("common.reason")} className={inputCls} value={reason} onChange={(e) => setReason(e.target.value)} />
        <input aria-label={`JSON: ${a.kind}`} placeholder="edits JSON" className={inputCls} value={edits} onChange={(e) => setEdits(e.target.value)} />
        <div className="flex flex-wrap gap-1">
          <Btn tone="green" pending={appr.pending} disabled={!reason} onClick={() => decide("approve")}>{t("btn.approve")}</Btn>
          <Btn tone="red" pending={appr.pending} disabled={!reason} onClick={() => decide("reject")}>{t("btn.reject")}</Btn>
          <Btn pending={appr.pending} disabled={!reason || !edits} onClick={() => decide("edit")}>{t("btn.edit")}</Btn>
          <Btn tone="blue" pending={appr.pending} disabled={!reason} onClick={() => decide("escalate")}>{t("btn.escalate")}</Btn>
          <Btn tone="green" pending={exec.pending} disabled={a.state === "refused" || a.state === "executed" || a.state === "queued"} onClick={() => void exec.run(null)}>{t("btn.execute")}</Btn>
        </div>
        <ErrorBox error={appr.error} />
        <ErrorBox error={exec.error} />
      </td>
    </tr>
  );
}

export function PlansPanel({ id, plans, onChange }: { id: string; plans: Plan[]; onChange: () => void }) {
  const { t } = useI18n();
  const mk = useMutation((_: null, key) => api.post<Incident>(paths.plans(id), {}, key), onChange);
  // POST /actions answers 202 (queued for the outbox worker): poll fast until no action is queued.
  const queued = plans.some((p) => p.actions.some((a) => a.state === "queued"));
  useEffect(() => {
    if (!queued) return;
    const timer = setInterval(onChange, 1000);
    return () => clearInterval(timer);
  }, [queued, onChange]);
  return (
    <Card title={t("sec.plans")} right={<Btn pending={mk.pending} onClick={() => void mk.run(null)}>{t("btn.buildPlan")}</Btn>}>
      <ErrorBox error={mk.error} />
      {plans.length === 0 && <p className="text-sm text-slate-600 dark:text-slate-400">{t("empty.plans")}</p>}
      {plans.map((p) => (
        <div key={p.id} className="mb-3">
          <p className="text-sm"><code>{p.id}</code> <Badge tone="blue">{p.status}</Badge> <span className="text-xs text-slate-600 dark:text-slate-400">{t("plan.by")} {p.created_by}</span></p>
          <table className="w-full text-sm">
            <caption className="sr-only">Actions of plan {p.id}</caption>
            <thead><tr className="text-left text-slate-600 dark:text-slate-400"><th scope="col">{t("col.action")}</th><th scope="col">{t("col.properties")}</th><th scope="col">{t("col.state")}</th><th scope="col">{t("col.decide")}</th></tr></thead>
            <tbody>{p.actions.map((a) => <ActionRow key={a.id} id={id} plan={p} a={a} onChange={onChange} />)}</tbody>
          </table>
        </div>
      ))}
    </Card>
  );
}
