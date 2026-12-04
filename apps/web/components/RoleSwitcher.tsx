"use client";
import { useEffect, useState } from "react";
import { ROLES, getActor, getRole, setActor, setRole } from "@/lib/api";
import type { Role } from "@/lib/types";

export function RoleSwitcher() {
  const [role, setR] = useState<Role>("viewer");
  const [actor, setA] = useState("oncall");
  useEffect(() => { setR(getRole()); setA(getActor()); }, []);
  return (
    <div className="flex items-center gap-2 text-sm">
      <label className="flex items-center gap-1">actor
        <input className="w-24 rounded border border-zinc-700 bg-zinc-950 px-1" value={actor} onChange={(e) => { setA(e.target.value); setActor(e.target.value); }} />
      </label>
      <label className="flex items-center gap-1">role
        <select className="rounded border border-zinc-700 bg-zinc-950 px-1" value={role} onChange={(e) => { const r = e.target.value as Role; setR(r); setRole(r); }}>
          {ROLES.map((r) => <option key={r}>{r}</option>)}
        </select>
      </label>
    </div>
  );
}
