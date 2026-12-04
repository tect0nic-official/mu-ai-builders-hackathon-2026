"use client";
import { useI18n } from "@/lib/i18n";

/** English is the default; বাংলা is opt-in and persisted in localStorage. */
export function LangToggle() {
  const { lang, t, setLang } = useI18n();
  return (
    <button
      type="button"
      onClick={() => setLang(lang === "en" ? "bn" : "en")}
      aria-label={t("lang.toggleLabel")}
      className="rounded-md border border-slate-300 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200 dark:hover:bg-slate-700"
    >
      {lang === "en" ? "বাংলা" : "EN"}
    </button>
  );
}
