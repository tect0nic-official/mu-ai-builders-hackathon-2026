/** Semantic colour tokens. Light is the default; dark stays available via the toggle. */
export interface ColorTokens {
  background: string;
  backgroundElevated: string;
  card: string;
  cardAlt: string;
  cardPressed: string;
  border: string;
  borderStrong: string;
  textPrimary: string;
  textSecondary: string;
  textMuted: string;
  accent: string;
  accentStrong: string;
  accentSoft: string;
  green: string;
  greenSoft: string;
  amber: string;
  amberSoft: string;
  orange: string;
  orangeSoft: string;
  red: string;
  redSoft: string;
  violet: string;
  violetSoft: string;
  gray: string;
  graySoft: string;
  white: string;
  black: string;
  overlay: string;
}

/** Light palette, tuned for projectors and white surfaces. */
export const lightColors: ColorTokens = {
  background: "#F8FAFC",
  backgroundElevated: "#FFFFFF",
  card: "#FFFFFF",
  cardAlt: "#F8FAFC",
  cardPressed: "#F1F5F9",
  border: "#E2E8F0",
  borderStrong: "#CBD5E1",
  textPrimary: "#0F172A",
  textSecondary: "#475569",
  textMuted: "#64748B",
  accent: "#1D4ED8",
  accentStrong: "#1E40AF",
  accentSoft: "rgba(29, 78, 216, 0.08)",
  green: "#15803D",
  greenSoft: "rgba(21, 128, 61, 0.10)",
  amber: "#B45309",
  amberSoft: "rgba(180, 83, 9, 0.10)",
  orange: "#C2410C",
  orangeSoft: "rgba(194, 65, 12, 0.10)",
  red: "#B91C1C",
  redSoft: "rgba(185, 28, 28, 0.08)",
  violet: "#6D28D9",
  violetSoft: "rgba(109, 40, 217, 0.08)",
  gray: "#475569",
  graySoft: "rgba(71, 85, 105, 0.08)",
  white: "#FFFFFF",
  black: "#000000",
  overlay: "rgba(15, 23, 42, 0.45)"
};

/** Dark palette kept for the optional late-night mode. */
export const darkColors: ColorTokens = {
  background: "#070B10",
  backgroundElevated: "#0A1018",
  card: "#0E151E",
  cardAlt: "#121A24",
  cardPressed: "#16202C",
  border: "#22303F",
  borderStrong: "#31465C",
  textPrimary: "#E8F0F8",
  textSecondary: "#9FB0C2",
  textMuted: "#6F8296",
  accent: "#38BDF8",
  accentStrong: "#0EA5E9",
  accentSoft: "rgba(56, 189, 248, 0.12)",
  green: "#34D399",
  greenSoft: "rgba(52, 211, 153, 0.12)",
  amber: "#FBBF24",
  amberSoft: "rgba(251, 191, 36, 0.12)",
  orange: "#FB923C",
  orangeSoft: "rgba(251, 146, 60, 0.12)",
  red: "#F87171",
  redSoft: "rgba(248, 113, 113, 0.14)",
  violet: "#A78BFA",
  violetSoft: "rgba(167, 139, 250, 0.12)",
  gray: "#94A3B8",
  graySoft: "rgba(148, 163, 184, 0.12)",
  white: "#FFFFFF",
  black: "#000000",
  overlay: "rgba(0, 0, 0, 0.62)"
};

/** Static default (light). Prefer `useThemeColors()` inside components. */
export const colors = lightColors;

export type Tone = "red" | "orange" | "amber" | "green" | "blue" | "violet" | "gray";
