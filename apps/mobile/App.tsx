import React, { useEffect, useMemo } from "react";
import { ActivityIndicator, StyleSheet, Text, View } from "react-native";
import { SafeAreaProvider } from "react-native-safe-area-context";
import { StatusBar } from "expo-status-bar";
import { AppNavigator } from "./src/navigation/AppNavigator";
import { useAppStore } from "./src/store/use-app-store";
import { spacing, typography, useThemeColors, type ColorTokens } from "./src/theme";

export default function App() {
  const hydrated = useAppStore((state) => state.hydrated);
  const theme = useAppStore((state) => state.theme);
  const loadSettings = useAppStore((state) => state.loadSettings);
  const colors = useThemeColors();
  const styles = useMemo(() => createStyles(colors), [colors]);

  useEffect(() => {
    void loadSettings();
  }, [loadSettings]);

  const statusBarStyle = theme === "dark" ? "light" : "dark";

  if (!hydrated) {
    return (
      <View style={styles.loading}>
        <StatusBar style={statusBarStyle} />
        <ActivityIndicator size="large" color={colors.accent} />
        <Text style={styles.loadingText}>Loading operator settings…</Text>
      </View>
    );
  }

  return (
    <SafeAreaProvider>
      <StatusBar style={statusBarStyle} />
      <AppNavigator />
    </SafeAreaProvider>
  );
}

const createStyles = (colors: ColorTokens) =>
  StyleSheet.create({
    loading: {
      flex: 1,
      alignItems: "center",
      justifyContent: "center",
      gap: spacing.md,
      backgroundColor: colors.background
    },
    loadingText: { color: colors.textMuted, fontSize: typography.fontSize.sm }
  });
