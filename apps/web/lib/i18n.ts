"use client";
import { useCallback, useSyncExternalStore } from "react";
import { DEFAULT_LANG, isLang, translate, translateEnum, type Key, type Lang } from "./i18n-dict";

export type { Key, Lang } from "./i18n-dict";
const STORAGE_KEY = "mu.lang";
const listeners = new Set<() => void>();
let current: Lang = DEFAULT_LANG;
let loaded = false;

function load(): Lang {
  if (!loaded && typeof window !== "undefined") {
    loaded = true;
    try { const v = localStorage.getItem(STORAGE_KEY); if (isLang(v)) current = v; } catch { /* blocked storage: stay English */ }
  }
  return current;
}

export function setLang(next: Lang): void {
  current = next;
  loaded = true;
  try { localStorage.setItem(STORAGE_KEY, next); } catch { /* session-only */ }
  if (typeof document !== "undefined") document.documentElement.lang = next;
  listeners.forEach((l) => l());
}

const subscribe = (l: () => void) => { listeners.add(l); return () => { listeners.delete(l); }; };

/** `t(key, vars)` for chrome strings; `te(prefix, value)` for enum labels. Server render and first paint are English. */
export function useI18n() {
  const lang = useSyncExternalStore(subscribe, load, () => DEFAULT_LANG);
  const t = useCallback((key: Key, vars?: Record<string, string | number>) => translate(lang, key, vars), [lang]);
  const te = useCallback((prefix: string, value: string) => translateEnum(lang, prefix, value), [lang]);
  return { lang, t, te, setLang };
}
