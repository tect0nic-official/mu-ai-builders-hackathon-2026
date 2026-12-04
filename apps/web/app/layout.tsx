import type { Metadata } from "next";
import "./globals.css";
import { AppShell } from "@/components/AppShell";

export const metadata: Metadata = { title: "MU AI Builders Hackathon 2026" };

/** Runs before paint so a saved dark preference does not flash light first. */
const themeScript = `(function(){try{var t=localStorage.getItem("mu.theme");if(t==="dark")document.documentElement.classList.add("dark");if(localStorage.getItem("mu.lang")==="bn")document.documentElement.lang="bn";}catch(e){}})();`;

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en" suppressHydrationWarning>
      <head>
        <script dangerouslySetInnerHTML={{ __html: themeScript }} />
      </head>
      <body className="bg-slate-50 text-slate-900 antialiased dark:bg-slate-950 dark:text-slate-100"><AppShell>{children}</AppShell></body>
    </html>
  );
}
