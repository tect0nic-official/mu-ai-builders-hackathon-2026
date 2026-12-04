"use client";
import { useEffect, useState } from "react";
import { api, paths } from "@/lib/api";
import { usePoll, useMutation } from "@/lib/hooks";
import type { Autonomy, Control, Incident, TrajectoryStep } from "@/lib/types";
import { Badge, Btn, Card, ErrorBox, fmt, inputCls } from "./ui";

const LEVELS: Autonomy[] = ["L0", "L1", "L2", "L3"];
const DESC: Record<Autonomy, string> = { L0: "observe", L1: "suggest", L2: "act with approval", L3: "auto low-risk" };
const stTone = (s: string) => (s === "ok" ? "green" : s === "error" ? "red" : s === "rejected" ? "orange" : "gray") as "green" | "red" | "orange" | "gray";

export function AgentPanel({ id, inc, onChange }: { id: string; inc: Incident; onChange: () => void }) {
  const traj = usePoll(() => api.trajectory(id), [] as TrajectoryStep[]);
  const ctl = usePoll(api.control, null as Control | null);
  const [level, setLevel] = useState<Autonomy>(inc.autonomy);
  const [reason, setReason] = useState("");
  const [cursor, setCursor] = useState(0);
  const [playing, setPlaying] = useState(false);
  const done = () => { onChange(); void traj.refresh(); };
  const run = useMutation((_: null, key) => api.runAgent(id, key), done);
  const au = useMutation((arg: { autonomy: Autonomy; reason: string }, key) => api.patch(paths.autonomy(id), arg, key), done);
  const to = useMutation((_: null, key) => api.post<Incident>(paths.takeover(id), {}, key), done);
  const steps = [...(traj.data ?? [])].sort((a, b) => a.loop_id.localeCompare(b.loop_id) || a.seq - b.seq);
  const killed = ctl.data?.kill_switch ?? false;
  const n = steps.length;
  useEffect(() => {
    if (!playing) return;
    if (cursor >= n) { setPlaying(false); return; }
    const t = setTimeout(() => setCursor((c) => c + 1), 900);
    return () => clearTimeout(t);
  }, [playing, cursor, n]);
  const shown = steps.slice(0, cursor);
  const cur = cursor > 0 ? steps[cursor - 1] : null;
  return (
    <Card title="Agent" right={<span className="flex gap-1"><Badge tone={inc.autonomy === "L0" ? "red" : "blue"}>autonomy {inc.autonomy} ({DESC[inc.autonomy]})</Badge></span>}>
      {killed && <div role="alert" className="mb-2 rounded border border-red-300 bg-red-50 p-2 text-sm text-red-800 dark:border-red-600 dark:bg-red-950 dark:text-red-200"><b>KILL SWITCH ENGAGED</b>: only L0 allowed; agent halted.</div>}
      <div className="flex flex-wrap items-end gap-2">
        <Btn tone="blue" pending={run.pending} disabled={killed || inc.autonomy === "L0"} title={killed || inc.autonomy === "L0" ? "Agent halted at L0" : "Run one bounded agent loop"} onClick={() => void run.run(null)}>Run agent</Btn>
        <Btn tone="red" pending={to.pending} onClick={() => void to.run(null)}>Take over (L0)</Btn>
      </div>
      {run.result && <p className="mt-1 text-sm">Last run <code>{run.result.loop_id}</code>: <Badge>{run.result.outcome}</Badge> {run.result.reason} · {run.result.steps} steps, {run.result.tool_calls} calls, {run.result.tokens} tokens</p>}
      <ErrorBox error={run.error} /><ErrorBox error={to.error} />
      <form className="mt-3 border-t border-slate-200 pt-2 dark:border-slate-800" onSubmit={(e) => e.preventDefault()}>
        <fieldset className="flex flex-wrap items-center gap-3 text-sm"><legend className="text-xs text-slate-600 dark:text-slate-400">Autonomy (approver role; capped by agent.yaml autonomy.max, server-enforced)</legend>
          {LEVELS.map((l) => <label key={l} className="flex items-center gap-1"><input type="radio" name="autonomy" checked={level === l} disabled={killed && l !== "L0"} onChange={() => setLevel(l)} />{l} <span className="text-xs text-slate-600 dark:text-slate-400">{DESC[l]}</span></label>)}
        </fieldset>
        <div className="mt-1 flex gap-2"><input aria-label="Autonomy reason" placeholder="reason (required)" className={inputCls} value={reason} onChange={(e) => setReason(e.target.value)} />
          <Btn pending={au.pending} disabled={!reason || level === inc.autonomy} onClick={() => void au.run({ autonomy: level, reason })}>Set</Btn></div>
        <ErrorBox error={au.error} />
      </form>
      <div className="mt-3 border-t border-slate-200 pt-2 dark:border-slate-800">
        <div className="mb-1 flex flex-wrap items-center gap-2"><h3 className="text-xs font-semibold uppercase text-slate-600 dark:text-slate-400">Trajectory ({n} steps)</h3>
          <Btn disabled={n === 0} onClick={() => { setCursor(0); setPlaying(false); }}>Reset</Btn>
          <Btn disabled={cursor <= 0} onClick={() => { setPlaying(false); setCursor((c) => Math.max(0, c - 1)); }}>Prev</Btn>
          <Btn disabled={cursor >= n} onClick={() => { setPlaying(false); setCursor((c) => c + 1); }}>Next</Btn>
          <Btn tone="green" disabled={n === 0} onClick={() => { if (cursor >= n) setCursor(0); setPlaying((p) => !p); }}>{playing ? "Pause" : "Play"}</Btn>
          <Btn disabled={cursor >= n} onClick={() => { setPlaying(false); setCursor(n); }}>Show all</Btn>
          <span className="text-xs text-slate-600 dark:text-slate-400" aria-live="polite">step {cursor}/{n}</span></div>
        {cur && <p className="mb-1 rounded bg-slate-100 p-2 text-sm dark:bg-slate-800"><b>{cur.tool}</b>: {cur.result_summary} <Badge tone={stTone(cur.status)}>{cur.status}</Badge></p>}
        <ol className="space-y-1 text-sm">
          {shown.map((s) => (
            <li key={s.id} className="border-l-2 border-slate-300 pl-2 dark:border-slate-700">
              <span className="text-xs text-slate-600 dark:text-slate-400">{fmt(s.at)} · loop {s.loop_id.slice(0, 8)} · #{s.seq}</span>{" "}
              <b>{s.tool}</b> <Badge tone={stTone(s.status)}>{s.status}</Badge> <Badge tone="purple" title="guard decision">guard: {s.guard || "none"}</Badge>
              <div className="text-xs">args <code>{s.args_hash.slice(0, 12)}</code> · {s.tokens} tokens · {s.latency_ms} ms</div>
              <div>{s.result_summary}</div>
            </li>
          ))}
          {n === 0 && <li className="text-slate-600 dark:text-slate-400">No agent steps yet.</li>}
        </ol>
      </div>
    </Card>
  );
}
