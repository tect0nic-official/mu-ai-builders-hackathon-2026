"use client";
import { getRole, ROLES } from "@/lib/api";
import { useI18n, type Key } from "@/lib/i18n";
import type { Incident, Role, Status } from "@/lib/types";
import { Badge, dim } from "./ui";

type Step = { label: Key; role: Role; states: Status[] };

const STEPS: Step[] = [
  { label: "act.approve", role: "approver", states: ["AWAITING_APPROVAL"] },
  { label: "act.execute", role: "operator", states: ["AWAITING_APPROVAL", "EXECUTING"] },
  { label: "act.verify", role: "operator", states: ["EXECUTING", "VERIFYING"] },
  { label: "act.close", role: "operator", states: ["VERIFYING", "RESOLVED"] },
];

/** Sticky summary of which lifecycle actions are available and, when not, why (role or incident state). Advisory: the API stays the source of truth. */
export function ActionBar({ inc }: { inc: Incident }) {
  const { t, te } = useI18n();
  const role = getRole();
  const roleOk = (need: Role) => ROLES.indexOf(role) >= ROLES.indexOf(need);
  return (
    <aside aria-label={t("act.title")} className="sticky bottom-0 z-10 -mx-4 border-t border-slate-200 bg-white/95 px-4 py-2 sm:-mx-8 sm:px-8 backdrop-blur dark:border-slate-800 dark:bg-slate-900/95">
      <ul className="mx-auto flex max-w-6xl flex-wrap gap-x-5 gap-y-1 text-xs">
        {STEPS.map((s) => {
          const reason = !roleOk(s.role)
            ? t("act.needRole", { role: te("role", s.role), you: te("role", role) })
            : !s.states.includes(inc.status)
              ? t("act.needState", { states: s.states.map((x) => te("status", x)).join(" / ") })
              : null;
          return (
            <li key={s.label} className="flex items-center gap-1.5">
              <Badge tone={reason ? "gray" : "green"}>{t(s.label)}</Badge>
              <span className={reason ? dim : "text-green-700 dark:text-green-400"}>{reason ?? t("act.ready")}</span>
            </li>
          );
        })}
      </ul>
    </aside>
  );
}
