"use client";
import { useEffect, useState } from "react";
import { ROLES, getActor, getRole, setActor, setRole } from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import type { Role } from "@/lib/types";

const FIELD = "w-full rounded-md border border-slate-200 bg-white px-2 py-1 text-xs text-slate-900 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100";

export function RoleSwitcher() {
  const { t, te } = useI18n();
  const [role, setR] = useState<Role>("approver");
  const [actor, setA] = useState("Rahim");
  useEffect(() => { setR(getRole()); setA(getActor()); }, []);
  return (
    <div className="grid grid-cols-2 gap-2 text-[11px] text-slate-500 dark:text-slate-400">
      <label className="block">{t("common.actor")}
        <input className={`mt-0.5 ${FIELD}`} value={actor} onChange={(e) => { setA(e.target.value); setActor(e.target.value); }} />
      </label>
      <label className="block">{t("common.role")}
        <select className={`mt-0.5 ${FIELD}`} value={role} onChange={(e) => { const r = e.target.value as Role; setR(r); setRole(r); }}>
          {ROLES.map((r) => <option key={r} value={r}>{te("role", r)}</option>)}
        </select>
      </label>
    </div>
  );
}
