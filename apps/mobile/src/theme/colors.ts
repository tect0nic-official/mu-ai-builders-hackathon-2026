export const colors = {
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
  red: "#F87171",
  redSoft: "rgba(248, 113, 113, 0.14)",
  violet: "#A78BFA",
  violetSoft: "rgba(167, 139, 250, 0.12)",
  gray: "#94A3B8",
  graySoft: "rgba(148, 163, 184, 0.12)",
  white: "#FFFFFF",
  black: "#000000",
  overlay: "rgba(0, 0, 0, 0.62)"
} as const;

export type ColorTokens = typeof colors;
export type Tone = "red" | "amber" | "green" | "blue" | "violet" | "gray";
