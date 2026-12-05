"use client";
import Link from "next/link";
import { usePathname, useSearchParams } from "next/navigation";
import { Suspense, useEffect, useState, type ReactNode } from "react";
import { useI18n, type Key } from "@/lib/i18n";
import { FILTER_KEY, STATUS_FILTERS } from "@/lib/scenarios";
import { Icon, type IconName } from "./Icon";
import { LangToggle } from "./LangToggle";
import { OPS_URLS, useResolvedHref } from "./OpsLinks";
import { RoleSwitcher } from "./RoleSwitcher";
import { ThemeToggle } from "./ThemeToggle";

const ITEM = "flex items-center gap-2 rounded-md border px-2 py-1.5 text-[13px]";
const itemCls = (on: boolean) => `${ITEM} ${on ? "border-slate-200 bg-white font-medium text-slate-900 dark:border-slate-700 dark:bg-slate-800 dark:text-white" : "border-transparent text-slate-600 hover:bg-slate-100 dark:text-slate-400 dark:hover:bg-slate-800/60"}`;
const SUB = "ml-4 border-l border-slate-200 pl-2 dark:border-slate-800";

function Section({ title, icon, children }: { title: string; icon: IconName; children: ReactNode }) {
  return (
    <div className="mt-4">
      <h2 className="mb-1 flex items-center gap-1.5 px-2 text-[10px] font-semibold uppercase tracking-wider text-slate-500 dark:text-slate-400"><Icon name={icon} className="h-3 w-3" />{title}</h2>
      <ul className="space-y-0.5">{children}</ul>
    </div>
  );
}
function NavLink({ href, label, icon, on, sub }: { href: string; label: string; icon?: IconName; on: boolean; sub?: boolean }) {
  return <li className={sub ? SUB : undefined}><Link href={href} aria-current={on ? "page" : undefined} className={`${itemCls(on)}${sub ? " !py-1" : ""}`}>{icon && <Icon name={icon} />}{label}</Link></li>;
}
function ExtItem({ raw, label, icon }: { raw: string; label: string; icon: IconName }) {
  const href = useResolvedHref(raw);
  return <li><a href={href} target="_blank" rel="noopener noreferrer" className={itemCls(false)}><Icon name={icon} /><span className="flex-1">{label}</span><Icon name="ext" className="h-3 w-3 opacity-50" /></a></li>;
}

function SidebarBody() {
  const { t } = useI18n();
  const path = usePathname();
  const sp = useSearchParams();
  const tab = sp.get("tab");
  const status = sp.get("status") ?? "all";
  const home = path === "/";
  const onInc = home && tab === "incidents";
  const L = (k: Key) => t(k);
  return (
    <>
      <Link href="/" className="flex items-center gap-2 px-2 py-1 text-[13px] font-bold tracking-wide">
        <span aria-hidden className="flex h-6 w-6 items-center justify-center rounded-md bg-slate-900 text-[11px] text-white dark:bg-slate-100 dark:text-slate-900">C</span>{t("app.title")}
      </Link>
      <nav aria-label={t("nav.primary")} className="mt-4 flex-1 overflow-y-auto">
        <ul className="space-y-0.5">
          <NavLink href="/" label={L("nav.dashboard")} icon="dashboard" on={(home && tab !== "incidents" && tab !== "scenarios") || path.startsWith("/incidents")} />
          <NavLink href="/slo" label={L("nav.slo")} icon="gauge" on={path.startsWith("/slo")} />
          <NavLink href="/status" label="Status" icon="activity" on={path.startsWith("/status")} />
          <NavLink href="/calibration" label={L("sec.calibration")} icon="target" on={path.startsWith("/calibration")} />
        </ul>
        <Section title={L("nav.incidents")} icon="alert">
          {STATUS_FILTERS.map((f) => <NavLink key={f} sub href={f === "all" ? "/?tab=incidents" : `/?tab=incidents&status=${f}`} label={L(FILTER_KEY[f])} on={onInc && status === f} />)}
        </Section>
        <Section title={L("nav.scenarios")} icon="flask">
          <NavLink sub href="/?tab=scenarios#baseline" label={L("nav.baseline")} on={false} />
          <NavLink sub href="/?tab=scenarios#advanced" label={L("nav.advanced")} on={false} />
        </Section>
        <Section title={L("nav.observability")} icon="activity">
          <ExtItem raw={OPS_URLS.grafana} label={L("nav.grafana")} icon="chart" />
          <ExtItem raw={OPS_URLS.prometheus} label={L("nav.prometheus")} icon="flame" />
          <ExtItem raw={OPS_URLS.loki} label={L("nav.lokiTempo")} icon="search" />
          <ExtItem raw={OPS_URLS.otel} label={L("nav.otel")} icon="tower" />
        </Section>
        <Section title={L("nav.docs")} icon="doc">
          <ExtItem raw={OPS_URLS.uiGuide} label={L("nav.uiGuide")} icon="doc" />
          <ExtItem raw={OPS_URLS.readme} label={L("nav.readme")} icon="github" />
        </Section>
      </nav>
      <div className="mt-3 space-y-2 border-t border-slate-200 pt-3 dark:border-slate-800" aria-label={t("nav.preferences")} role="group">
        <RoleSwitcher />
        <div className="flex gap-2"><LangToggle /><ThemeToggle /></div>
      </div>
    </>
  );
}

export function AppShell({ children }: { children: ReactNode }) {
  const { t } = useI18n();
  const path = usePathname();
  const [open, setOpen] = useState(false);
  useEffect(() => setOpen(false), [path]);
  useEffect(() => {
    if (!open) return;
    const k = (e: KeyboardEvent) => { if (e.key === "Escape") setOpen(false); };
    window.addEventListener("keydown", k);
    return () => window.removeEventListener("keydown", k);
  }, [open]);
  const aside = "flex flex-col border-r border-slate-200 bg-slate-50 p-3 dark:border-slate-800 dark:bg-slate-900";
  return (
    <>
      <div className="sticky top-0 z-20 flex items-center gap-3 border-b border-slate-200 bg-slate-50 px-3 py-2 dark:border-slate-800 dark:bg-slate-900 lg:hidden">
        <button type="button" aria-label={t("nav.menu")} aria-expanded={open} aria-controls="sidebar-drawer" onClick={() => setOpen(true)} className="rounded-md border border-slate-200 bg-white p-1.5 dark:border-slate-700 dark:bg-slate-800"><Icon name="menu" className="h-4 w-4" /></button>
        <span className="text-[13px] font-bold tracking-wide">{t("app.title")}</span>
      </div>
      <aside className={`${aside} fixed inset-y-0 left-0 z-30 hidden w-[220px] lg:flex`}>
        <Suspense fallback={null}><SidebarBody /></Suspense>
      </aside>
      {open && (
        <div className="fixed inset-0 z-40 lg:hidden">
          <button type="button" aria-label={t("nav.closeMenu")} className="absolute inset-0 bg-slate-900/40" onClick={() => setOpen(false)} />
          <aside id="sidebar-drawer" className={`${aside} absolute inset-y-0 left-0 w-[260px] max-w-[85vw]`}>
            <button type="button" aria-label={t("nav.closeMenu")} onClick={() => setOpen(false)} className="absolute right-2 top-2 rounded-md p-1 text-slate-500"><Icon name="close" /></button>
            <Suspense fallback={null}><SidebarBody /></Suspense>
          </aside>
        </div>
      )}
      <main className="lg:pl-[220px]"><Suspense fallback={null}>{children}</Suspense></main>
    </>
  );
}
