import { useMemo } from "react";
import { useAppStore } from "../store/use-app-store";
import { darkColors, lightColors, type ColorTokens } from "./colors";

/** Current semantic palette, driven by the persisted theme in the app store. */
export function useThemeColors(): ColorTokens {
  const theme = useAppStore((state) => state.theme);
  return theme === "dark" ? darkColors : lightColors;
}

/** Build StyleSheet objects from the active palette; factory must be module-level. */
export function useThemedStyles<T>(factory: (colors: ColorTokens) => T): T {
  const palette = useThemeColors();
  return useMemo(() => factory(palette), [factory, palette]);
}
