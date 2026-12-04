import { create } from "zustand";
import AsyncStorage from "@react-native-async-storage/async-storage";
import { DEFAULT_LANG, isLang, type Lang } from "../i18n/dict";
import type { Role } from "../types";
import {
  DEFAULT_ACTOR,
  DEFAULT_BASE_URL,
  DEFAULT_ROLE,
  DEFAULT_THEME,
  isRole,
  isTheme,
  normalizeBaseUrl,
  SETTINGS_STORAGE_KEY,
  type ThemeMode
} from "../utils/config";

const LANG_STORAGE_KEY = "mu.mobile.lang";

export type RouteName = "dashboard" | "incident" | "links" | "settings";

interface StoredSettings {
  apiBaseUrl?: unknown;
  actor?: unknown;
  role?: unknown;
  theme?: unknown;
}

interface AppState {
  apiBaseUrl: string;
  actor: string;
  role: Role;
  theme: ThemeMode;
  lang: Lang;
  hydrated: boolean;
  route: RouteName;
  incidentId: string | null;
  loadSettings: () => Promise<void>;
  saveSettings: (settings: { apiBaseUrl: string; actor: string; role: Role }) => Promise<void>;
  setTheme: (theme: ThemeMode) => Promise<void>;
  setLang: (lang: Lang) => Promise<void>;
  navigate: (route: Exclude<RouteName, "incident">) => void;
  openIncident: (id: string) => void;
  goBack: () => void;
}

function cleanActor(value: string): string {
  const trimmed = value.trim();
  return trimmed.length > 0 ? trimmed : DEFAULT_ACTOR;
}

interface PersistedSettings {
  apiBaseUrl: string;
  actor: string;
  role: Role;
  theme: ThemeMode;
}

async function persist(settings: PersistedSettings): Promise<void> {
  try {
    await AsyncStorage.setItem(SETTINGS_STORAGE_KEY, JSON.stringify(settings));
  } catch {
    // The in-memory setting still applies for this session.
  }
}

export const useAppStore = create<AppState>((set, get) => ({
  apiBaseUrl: DEFAULT_BASE_URL,
  actor: DEFAULT_ACTOR,
  role: DEFAULT_ROLE,
  theme: DEFAULT_THEME,
  lang: DEFAULT_LANG,
  hydrated: false,
  route: "dashboard",
  incidentId: null,
  loadSettings: async () => {
    try {
      const raw = await AsyncStorage.getItem(SETTINGS_STORAGE_KEY);
      if (raw) {
        const parsed = JSON.parse(raw) as StoredSettings;
        set({
          apiBaseUrl: typeof parsed.apiBaseUrl === "string" && !isLocalUrl(parsed.apiBaseUrl) ? normalizeBaseUrl(parsed.apiBaseUrl) : DEFAULT_BASE_URL,
          actor: typeof parsed.actor === "string" ? cleanActor(parsed.actor) : DEFAULT_ACTOR,
          role: isRole(parsed.role) ? parsed.role : DEFAULT_ROLE,
          theme: isTheme(parsed.theme) ? parsed.theme : DEFAULT_THEME
        });
      }
    } catch {
      // Corrupt storage falls back to defaults; never block app start.
    }
    try {
      const lang = await AsyncStorage.getItem(LANG_STORAGE_KEY);
      if (isLang(lang)) set({ lang });
    } catch {
      // Stay English.
    } finally {
      set({ hydrated: true });
    }
  },
  saveSettings: async (settings) => {
    const next = {
      apiBaseUrl: normalizeBaseUrl(settings.apiBaseUrl),
      actor: cleanActor(settings.actor),
      role: settings.role,
      theme: get().theme
    };
    set(next);
    await persist(next);
  },
  setTheme: async (theme) => {
    set({ theme });
    const state = get();
    await persist({ apiBaseUrl: state.apiBaseUrl, actor: state.actor, role: state.role, theme });
  },
  setLang: async (lang) => {
    set({ lang });
    try {
      await AsyncStorage.setItem(LANG_STORAGE_KEY, lang);
    } catch {
      // Session-only.
    }
  },
  navigate: (route) => set({ route, incidentId: null }),
  openIncident: (id) => set({ route: "incident", incidentId: id }),
  goBack: () => set({ route: "dashboard", incidentId: null })
}));

/** Saved dev URLs (localhost / emulator alias) never work on a phone; fall back to the production API. */
function isLocalUrl(url: string): boolean {
  return /^https?:\/\/(localhost|127\.0\.0\.1|10\.0\.2\.2)(:|\/|$)/i.test(url.trim());
}
