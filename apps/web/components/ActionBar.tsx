"use client";
import { Arrow } from "@/components/Icon";
import { getRole, ROLES } from "@/lib/api";
import { useI18n, type Key } from "@/lib/i18n";
import type { Incident, Role, Status } from "@/lib/types";
import { Badge, Btn, dim } from "./ui";

export type ActionKind = "approve" | "execute" | "verify" | "close";
type Step = { kind: ActionKind; label: Key; role: Role; states: Status[] };

const STEPS: Step[] = [
  { kind: "approve", label: "act.approve", role: "approver", states: ["AWAITING_APPROVAL"] },
  { kind: "execute", label: "act.execute", role: "operator", states: ["AWAITING_APPROVAL", "EXECUTING"] },
  { kind: "verify", label: "act.verify", role: "operator", states: ["EXECUTING", "VERIFYING"] },
  { kind: "close", label: "act.close", role: "operator", states: ["VERIFYING", "RESOLVED"] },
];

const roleOk = (role: Role, need: Role) => ROLES.indexOf(role) >= ROLES.indexOf(need);

/** Whether a lifecycle action is currently permitted for this role and incident state (advisory; the API stays the source of truth). */
export function canAct(kind: ActionKind, inc: Incident): boolean {
  const s = STEPS.find((x) => x.kind === kind)!;
  return roleOk(getRole(), s.role) && s.states.includes(inc.status);
}

/** Sticky bar: the one primary next action up front, all lifecycle steps with availability beside it. */
export function ActionBar({ inc, onAction }: { inc: Incident; onAction?: (k: ActionKind) => void }) {
  const { t, te } = useI18n();
  const role = getRole();
  const reasonOf = (s: Step) =>
    !roleOk(role, s.role)
      ? t("act.needRole", { role: te("role", s.role), you: te("role", role) })
      : !s.states.includes(inc.status)
        ? t("act.needState", { states: s.states.map((x) => te("status", x)).join(" / ") })
        : null;
  const primary = STEPS.find((s) => !reasonOf(s) && s.kind !== "close") ?? null;
  return (
    <aside aria-label={t("act.title")} className="sticky bottom-0 z-20 -mx-4 border-t border-slate-200 bg-white/95 px-4 py-2.5 shadow-[0_-4px_12px_rgba(0,0,0,0.06)] backdrop-blur sm:-mx-8 sm:px-8 dark:border-slate-800 dark:bg-slate-900/95">
      <div className="mx-auto flex max-w-[1200px] flex-wrap items-center gap-x-5 gap-y-2">
        <div className="flex flex-wrap items-center gap-2">
          <span className={`text-xs font-medium uppercase tracking-wide ${dim}`}>{t("act.title")}</span>
          {primary ? (
            <Btn tone={primary.kind === "approve" ? "green" : "blue"} onClick={() => onAction?.(primary.kind)}>
              {t(primary.label)} <kbd className="ml-1 rounded border border-white/40 px-1 text-[10px]">{primary.kind === "approve" ? "A" : primary.kind === "execute" ? "E" : <Arrow />}</kbd>
            </Btn>
          ) : <Badge>{te("status", inc.status)}</Badge>}
        </div>
        <ul className="flex flex-wrap gap-x-5 gap-y-1 text-xs">
          {STEPS.map((s) => {
            const reason = reasonOf(s);
            return (
              <li key={s.label} className="flex items-center gap-1.5">
                <Badge tone={reason ? "gray" : "green"}>{t(s.label)}</Badge>
                <span className={reason ? `${dim} hidden lg:inline` : "text-green-700 dark:text-green-400"}>{reason ?? t("act.ready")}</span>
              </li>
            );
          })}
        </ul>
      </div>
    </aside>
  );
}
