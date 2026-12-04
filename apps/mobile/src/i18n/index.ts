import { useCallback } from "react";
import { useAppStore } from "../store/use-app-store";
import { translate, translateEnum, type Key } from "./dict";

export { DEFAULT_LANG, LANGS, isLang, type Key, type Lang } from "./dict";

/** `t(key, vars)` for chrome strings; `te(prefix, value)` for enum labels (status, sev, role...). */
export function useI18n() {
  const lang = useAppStore((state) => state.lang);
  const t = useCallback((key: Key, vars?: Record<string, string | number>) => translate(lang, key, vars), [lang]);
  const te = useCallback((prefix: string, value: string) => translateEnum(lang, prefix, value), [lang]);
  return { lang, t, te };
}
