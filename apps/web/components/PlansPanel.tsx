"use client";
import { useEffect, useRef, useState } from "react";
import { api, paths } from "@/lib/api";
import { useMutation } from "@/lib/hooks";
import { useI18n } from "@/lib/i18n";
import type { Action, Incident, Plan } from "@/lib/types";
import { Badge, Btn, Card, ErrorBox, inputCls } from "./ui";

/** Keyboard intent from the incident page: `n` changes on every key press so repeated presses re-trigger. */
export type Intent = { kind: "approve" | "execute"; n: number } | null;

function ActionRow({ id, plan, a, onChange, intent }: { id: string; plan: Plan; a: Action; onChange: () => void; intent?: Intent }) {
  const { t, te } = useI18n();
  const [reason, setReason] = useState(() => t("plan.reasonSuggest", { kind: a.kind, target: a.target }));
  const [edits, setEdits] = useState(() => JSON.stringify({ kind: a.kind, target: a.target }));
  const [replayed, setReplayed] = useState(false);
  const exec = useMutation((_: null, key) => api.post<Incident>(paths.actions(id), { plan_id: plan.id, action_id: a.id, idempotency_key: key }, key), (r) => { setReplayed(!!r.replayed); onChange(); });
  const appr = useMutation((arg: { decision: string; edits?: unknown }, key) => api.post<Incident>(paths.approvals(id), { plan_id: plan.id, action_id: a.id, reason, ...arg }, key), onChange);
  const decide = (decision: string) => {
    if (decision === "edit") {
      try { void appr.run({ decision, edits: JSON.parse(edits) as unknown }); } catch { /* invalid json: ignore */ }
    } else void appr.run({ decision });
  };
  const reasonRef = useRef<HTMLInputElement>(null);
  const handled = useRef(0);
  const execBlocked = a.state === "refused" || a.state === "executed" || a.state === "queued";
  useEffect(() => {
    if (!intent || handled.current === intent.n) return;
    handled.current = intent.n;
    if (intent.kind === "approve") { if (reason) void appr.run({ decision: "approve" }); else reasonRef.current?.focus(); }
    else if (!execBlocked) void exec.run(null);
  }, [intent]);
  return (
    <li className="space-y-2 border-t border-slate-200 py-3 first:border-t-0 first:pt-0 dark:border-slate-800">
      <div><code className="font-semibold">{a.kind}</code> <span className="break-all text-xs text-slate-600 dark:text-slate-400">{a.target}</span></div>
      <div className="flex flex-wrap items-center gap-1">
        <Badge tone={a.idempotent ? "green" : "amber"}>{a.idempotent ? t("plan.idempotent") : t("plan.nonIdempotent")}</Badge>
        <Badge tone={a.reversible ? "green" : "red"}>{a.reversible ? t("plan.reversible") : t("plan.irreversible")}</Badge>
        <Badge tone={a.requires_approval ? "amber" : "gray"}>{a.requires_approval ? t("plan.needsApproval") : t("plan.noApproval")}</Badge>
        <Badge tone={a.blast_radius === "high" ? "red" : a.blast_radius === "medium" ? "amber" : "gray"}>{t("plan.blast")} {a.blast_radius}</Badge>
        <Badge tone={a.state === "refused" || a.state === "failed" ? "red" : a.state === "executed" ? "green" : a.state === "queued" ? "amber" : "blue"}>{te("act", a.state)}</Badge>
        {replayed && <Badge tone="purple">{t("plan.replayed")}</Badge>}
      </div>
      {a.refusal && <p className="text-xs text-red-700 dark:text-red-300">{t("tpl.guardBlocked", { guard: a.refusal.guard, reason: a.refusal.reason })}</p>}
      <div className="grid gap-2 sm:grid-cols-2">
        <input ref={reasonRef} aria-label={`${t("common.reason")}: ${a.kind}`} placeholder={t("common.reason")} className={inputCls} value={reason} onChange={(e) => setReason(e.target.value)} />
        <input aria-label={`JSON: ${a.kind}`} placeholder="edits JSON" className={inputCls} value={edits} onChange={(e) => setEdits(e.target.value)} />
      </div>
      <div className="flex flex-wrap gap-1.5">
        <Btn tone="green" pending={appr.pending} disabled={!reason} onClick={() => decide("approve")}>{t("btn.approve")}</Btn>
        <Btn tone="red" pending={appr.pending} disabled={!reason} onClick={() => decide("reject")}>{t("btn.reject")}</Btn>
        <Btn pending={appr.pending} disabled={!reason || !edits} onClick={() => decide("edit")}>{t("btn.edit")}</Btn>
        <Btn tone="blue" pending={appr.pending} disabled={!reason} onClick={() => decide("escalate")}>{t("btn.escalate")}</Btn>
        <Btn tone="green" pending={exec.pending} disabled={execBlocked} onClick={() => void exec.run(null)}>{t("btn.execute")}</Btn>
      </div>
      <ErrorBox error={appr.error} />
      <ErrorBox error={exec.error} />
    </li>
  );
}

export function PlansPanel({ id, plans, status, onChange, intent }: { id: string; plans: Plan[]; status: string; onChange: () => void; intent?: Intent }) {
  const { t } = useI18n();
  const canPlan = status === "ATTRIBUTED";
  const mk = useMutation((_: null, key) => api.post<Incident>(paths.plans(id), {}, key), onChange);
  // POST /actions answers 202 (queued for the outbox worker): poll fast until no action is queued.
  const queued = plans.some((p) => p.actions.some((a) => a.state === "queued"));
  useEffect(() => {
    if (!queued) return;
    const timer = setInterval(onChange, 1000);
    return () => clearInterval(timer);
  }, [queued, onChange]);
  const all = plans.flatMap((p) => p.actions);
  const targetId = intent ? (intent.kind === "approve" ? all.find((a) => a.state === "proposed" && a.requires_approval) : all.find((a) => a.state === "approved" || (a.state === "proposed" && !a.requires_approval)))?.id : undefined;
  return (
    <Card title={t("sec.plans")} right={<span className="flex flex-wrap items-center justify-end gap-2">{!canPlan && <span className="text-xs text-slate-500 dark:text-slate-400">{t(status === "NEEDS_REVIEW" ? "plan.buildDisabledReview" : "plan.buildDisabledHint")}</span>}<Btn pending={mk.pending} disabled={!canPlan} onClick={() => void mk.run(null)}>{t("btn.buildPlan")}</Btn></span>}>
      <ErrorBox error={mk.error} />
      {plans.length === 0 && <p className="text-sm text-slate-600 dark:text-slate-400">{t("empty.plans")}</p>}
      {plans.map((p) => (
        <div key={p.id} className="mb-3">
          <p className="text-sm"><code>{p.id}</code> <Badge tone="blue">{p.status}</Badge> <span className="text-xs text-slate-600 dark:text-slate-400">{t("plan.by")} {p.created_by}</span></p>
          <ul aria-label={`Actions of plan ${p.id}`}>{p.actions.map((a) => <ActionRow key={a.id} id={id} plan={p} a={a} onChange={onChange} intent={a.id === targetId ? intent : null} />)}</ul>
        </div>
      ))}
    </Card>
  );
}
