import { Platform } from "react-native";

export const typography = {
  fontFamily: {
    mono: Platform.select({ ios: "Menlo", android: "monospace", default: "monospace" }) as string
  },
  fontSize: {
    micro: 10,
    xs: 11,
    sm: 12,
    base: 14,
    md: 15,
    lg: 17,
    xl: 20,
    xxl: 26,
    title: 30
  },
  lineHeight: {
    tight: 15,
    normal: 19,
    relaxed: 23,
    loose: 29
  }
} as const;

export type TypographyTokens = typeof typography;
