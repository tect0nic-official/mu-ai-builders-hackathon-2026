"use client";
import { useEffect, useState } from "react";
import { ROLES, getActor, getRole, setActor, setRole } from "@/lib/api";
import { useI18n } from "@/lib/i18n";
import type { Role } from "@/lib/types";

export function RoleSwitcher() {
  const { t, te } = useI18n();
  const [role, setR] = useState<Role>("approver");
  const [actor, setA] = useState("Rahim");
  useEffect(() => { setR(getRole()); setA(getActor()); }, []);
  return (
    <div className="flex items-center gap-1 text-xs">
      <label className="flex items-center gap-1"><span className="sr-only sm:not-sr-only">{t("common.actor")}</span>
        <input className="w-20 rounded-md border border-slate-300 bg-white px-1.5 py-1 text-slate-900 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100" value={actor} onChange={(e) => { setA(e.target.value); setActor(e.target.value); }} />
      </label>
      <label className="flex items-center gap-1"><span className="sr-only sm:not-sr-only">{t("common.role")}</span>
        <select className="rounded-md border border-slate-300 bg-white px-1.5 py-1 text-slate-900 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-100" value={role} onChange={(e) => { const r = e.target.value as Role; setR(r); setRole(r); }}>
          {ROLES.map((r) => <option key={r} value={r}>{te("role", r)}</option>)}
        </select>
      </label>
    </div>
  );
}
