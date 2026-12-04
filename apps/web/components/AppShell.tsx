"use client";
import Link from "next/link";
import { usePathname } from "next/navigation";
import type { ReactNode } from "react";
import { useI18n } from "@/lib/i18n";
import { LangToggle } from "./LangToggle";
import { RoleSwitcher } from "./RoleSwitcher";
import { ThemeToggle } from "./ThemeToggle";

const NAV = [
  { href: "/", label: "nav.dashboard" },
  { href: "/slo", label: "nav.slo" },
  { href: "/calibration", label: "sec.calibration" },
] as const;

export function AppShell({ children }: { children: ReactNode }) {
  const { t } = useI18n();
  const path = usePathname();
  const active = (href: string) => (href === "/" ? path === "/" || path.startsWith("/incidents") : path.startsWith(href));
  return (
    <>
      <header className="sticky top-0 z-20 border-b border-slate-200 bg-white/95 backdrop-blur dark:border-slate-800 dark:bg-slate-900/95">
        <div className="mx-auto flex max-w-6xl flex-wrap items-center gap-x-6 gap-y-2 px-4 py-2">
          <Link href="/" className="text-sm font-bold tracking-wide">{t("app.title")}</Link>
          <nav aria-label={t("nav.primary")} className="order-3 flex w-full gap-1 text-sm sm:order-none sm:w-auto">
            {NAV.map((n) => (
              <Link key={n.href} href={n.href} aria-current={active(n.href) ? "page" : undefined} className={`rounded-md px-3 py-1.5 font-medium ${active(n.href) ? "bg-slate-100 text-slate-900 dark:bg-slate-800 dark:text-white" : "text-slate-600 hover:bg-slate-50 dark:text-slate-400 dark:hover:bg-slate-800/60"}`}>{t(n.label)}</Link>
            ))}
            <Link href="/#ops" className="rounded-md px-3 py-1.5 font-medium text-slate-600 hover:bg-slate-50 dark:text-slate-400 dark:hover:bg-slate-800/60">{t("nav.ops")}</Link>
          </nav>
          <div className="ml-auto flex items-center gap-2"><RoleSwitcher /><LangToggle /><ThemeToggle /></div>
        </div>
      </header>
      <main className="mx-auto max-w-6xl space-y-6 px-4 py-6">{children}</main>
    </>
  );
}
