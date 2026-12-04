import type { Role } from "../types";

export const DEFAULT_BASE_URL = process.env.EXPO_PUBLIC_API_URL ?? "http://160.25.5.64:8080";
export const DEFAULT_ACTOR = "oncall";
export const DEFAULT_ROLE: Role = "operator";
export type ThemeMode = "light" | "dark";
export const DEFAULT_THEME: ThemeMode = "light";
export const ROLES: Role[] = ["viewer", "operator", "approver", "admin"];
export const SETTINGS_STORAGE_KEY = "mu.mobile.settings.v1";
export const POLL_INTERVAL_MS = 3000;
export const SCENARIOS: string[] = [
  "A", "B", "C", "D", "E", "F", "G", "H",
  "I", "J", "K", "L", "M", "N", "O", "P", "Q"
];
export const GITHUB_REPO_URL = "https://github.com/tect0nic-official/mu-ai-builders-hackathon-2026";

export function normalizeBaseUrl(value: string): string {
  const trimmed = value.trim().replace(/\/+$/, "");
  return trimmed.length > 0 ? trimmed : DEFAULT_BASE_URL;
}

export function isRole(value: unknown): value is Role {
  return typeof value === "string" && (ROLES as string[]).includes(value);
}

export function isTheme(value: unknown): value is ThemeMode {
  return value === "light" || value === "dark";
}
