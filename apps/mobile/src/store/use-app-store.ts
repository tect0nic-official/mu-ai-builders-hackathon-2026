import { create } from "zustand";
import AsyncStorage from "@react-native-async-storage/async-storage";
import type { Role } from "../types";
import {
  DEFAULT_ACTOR,
  DEFAULT_BASE_URL,
  DEFAULT_ROLE,
  isRole,
  normalizeBaseUrl,
  SETTINGS_STORAGE_KEY
} from "../utils/config";

export type RouteName = "dashboard" | "incident" | "links" | "settings";

interface StoredSettings {
  apiBaseUrl?: unknown;
  actor?: unknown;
  role?: unknown;
}

interface AppState {
  apiBaseUrl: string;
  actor: string;
  role: Role;
  hydrated: boolean;
  route: RouteName;
  incidentId: string | null;
  loadSettings: () => Promise<void>;
  saveSettings: (settings: { apiBaseUrl: string; actor: string; role: Role }) => Promise<void>;
  navigate: (route: Exclude<RouteName, "incident">) => void;
  openIncident: (id: string) => void;
  goBack: () => void;
}

function cleanActor(value: string): string {
  const trimmed = value.trim();
  return trimmed.length > 0 ? trimmed : DEFAULT_ACTOR;
}

export const useAppStore = create<AppState>((set) => ({
  apiBaseUrl: DEFAULT_BASE_URL,
  actor: DEFAULT_ACTOR,
  role: DEFAULT_ROLE,
  hydrated: false,
  route: "dashboard",
  incidentId: null,
  loadSettings: async () => {
    try {
      const raw = await AsyncStorage.getItem(SETTINGS_STORAGE_KEY);
      if (raw) {
        const parsed = JSON.parse(raw) as StoredSettings;
        set({
          apiBaseUrl: typeof parsed.apiBaseUrl === "string" ? normalizeBaseUrl(parsed.apiBaseUrl) : DEFAULT_BASE_URL,
          actor: typeof parsed.actor === "string" ? cleanActor(parsed.actor) : DEFAULT_ACTOR,
          role: isRole(parsed.role) ? parsed.role : DEFAULT_ROLE
        });
      }
    } catch {
      // Corrupt storage falls back to defaults; never block app start.
    } finally {
      set({ hydrated: true });
    }
  },
  saveSettings: async (settings) => {
    const next = {
      apiBaseUrl: normalizeBaseUrl(settings.apiBaseUrl),
      actor: cleanActor(settings.actor),
      role: settings.role
    };
    set(next);
    try {
      await AsyncStorage.setItem(SETTINGS_STORAGE_KEY, JSON.stringify(next));
    } catch {
      // The in-memory setting still applies for this session.
    }
  },
  navigate: (route) => set({ route, incidentId: null }),
  openIncident: (id) => set({ route: "incident", incidentId: id }),
  goBack: () => set({ route: "dashboard", incidentId: null })
}));
