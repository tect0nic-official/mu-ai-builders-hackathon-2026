"use client";
import { useState } from "react";
import { api, paths } from "@/lib/api";
import { useMutation } from "@/lib/hooks";
import type { Action, Incident, Plan } from "@/lib/types";
import { Badge, Btn, Card, ErrorBox, inputCls } from "./ui";

function ActionRow({ id, plan, a, onChange }: { id: string; plan: Plan; a: Action; onChange: () => void }) {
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
        <Badge tone={a.idempotent ? "green" : "amber"}>{a.idempotent ? "idempotent" : "non-idempotent"}</Badge>
        <Badge tone={a.reversible ? "green" : "red"}>{a.reversible ? "reversible" : "irreversible"}</Badge>
        <Badge tone={a.requires_approval ? "amber" : "gray"}>{a.requires_approval ? "needs approval" : "no approval"}</Badge>
        <Badge tone={a.blast_radius === "high" ? "red" : a.blast_radius === "medium" ? "amber" : "gray"}>blast {a.blast_radius}</Badge>
      </td>
      <td>
        <Badge tone={a.state === "refused" || a.state === "failed" ? "red" : a.state === "executed" ? "green" : "blue"}>{a.state}</Badge>
        {a.refusal && <p className="mt-1 text-xs text-red-700 dark:text-red-300">Refused by <b>{a.refusal.guard}</b>: {a.refusal.reason}</p>}
        {replayed && <p className="mt-1"><Badge tone="purple">replayed</Badge></p>}
      </td>
      <td className="space-y-1">
        <input aria-label={`Reason for ${a.kind}`} placeholder="reason" className={inputCls} value={reason} onChange={(e) => setReason(e.target.value)} />
        <input aria-label={`Edits JSON for ${a.kind}`} placeholder='edits JSON (edit)' className={inputCls} value={edits} onChange={(e) => setEdits(e.target.value)} />
        <div className="flex flex-wrap gap-1">
          <Btn tone="green" pending={appr.pending} disabled={!reason} onClick={() => decide("approve")}>Approve</Btn>
          <Btn tone="red" pending={appr.pending} disabled={!reason} onClick={() => decide("reject")}>Reject</Btn>
          <Btn pending={appr.pending} disabled={!reason || !edits} onClick={() => decide("edit")}>Edit</Btn>
          <Btn tone="blue" pending={appr.pending} disabled={!reason} onClick={() => decide("escalate")}>Escalate</Btn>
          <Btn tone="green" pending={exec.pending} disabled={a.state === "refused" || a.state === "executed"} onClick={() => void exec.run(null)}>Execute</Btn>
        </div>
        <ErrorBox error={appr.error} />
        <ErrorBox error={exec.error} />
      </td>
    </tr>
  );
}

export function PlansPanel({ id, plans, onChange }: { id: string; plans: Plan[]; onChange: () => void }) {
  const mk = useMutation((_: null, key) => api.post<Incident>(paths.plans(id), {}, key), onChange);
  return (
    <Card title="Plans" right={<Btn pending={mk.pending} onClick={() => void mk.run(null)}>Build plan</Btn>}>
      <ErrorBox error={mk.error} />
      {plans.length === 0 && <p className="text-sm text-slate-600 dark:text-slate-400">No plan.</p>}
      {plans.map((p) => (
        <div key={p.id} className="mb-3">
          <p className="text-sm"><code>{p.id}</code> <Badge tone="blue">{p.status}</Badge> <span className="text-xs text-slate-600 dark:text-slate-400">by {p.created_by}</span></p>
          <table className="w-full text-sm">
            <caption className="sr-only">Actions of plan {p.id}</caption>
            <thead><tr className="text-left text-slate-600 dark:text-slate-400"><th scope="col">Action</th><th scope="col">Properties</th><th scope="col">State</th><th scope="col">Decide / execute</th></tr></thead>
            <tbody>{p.actions.map((a) => <ActionRow key={a.id} id={id} plan={p} a={a} onChange={onChange} />)}</tbody>
          </table>
        </div>
      ))}
    </Card>
  );
}
