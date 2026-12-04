import React from "react";
import { Pressable, StyleSheet, Text, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import {
  Activity,
  ArrowLeft,
  LayoutDashboard,
  Link2,
  Settings as SettingsIcon
} from "lucide-react-native";
import { Badge } from "../components/ui";
import { DashboardScreen } from "../screens/DashboardScreen";
import { IncidentScreen } from "../screens/IncidentScreen";
import { LinksScreen } from "../screens/LinksScreen";
import { SettingsScreen } from "../screens/SettingsScreen";
import { useAppStore, type RouteName } from "../store/use-app-store";
import { spacing, typography, useThemeColors, useThemedStyles, type ColorTokens } from "../theme";
import { useI18n } from "../i18n";
import type { Key } from "../i18n";
import { roleTone } from "../utils/format";

interface TabItem {
  route: Exclude<RouteName, "incident">;
  label: Key;
  icon: React.ComponentType<{ size?: number; color?: string; strokeWidth?: number }>;
}

const TABS: TabItem[] = [
  { route: "dashboard", label: "nav.dashboard", icon: LayoutDashboard },
  { route: "links", label: "nav.links", icon: Link2 },
  { route: "settings", label: "nav.settings", icon: SettingsIcon }
];

export function AppNavigator() {
  const route = useAppStore((state) => state.route);
  const incidentId = useAppStore((state) => state.incidentId);
  const role = useAppStore((state) => state.role);
  const navigate = useAppStore((state) => state.navigate);
  const goBack = useAppStore((state) => state.goBack);
  const { t, te, lang } = useI18n();
  const setLang = useAppStore((state) => state.setLang);
  const insets = useSafeAreaInsets();
  const colors = useThemeColors();
  const styles = useThemedStyles(createStyles);
  const showIncident = route === "incident" && incidentId !== null;

  return (
    <View style={styles.root}>
      <View style={[styles.header, { paddingTop: insets.top + 6 }]}>
        {showIncident ? (
          <Pressable
            accessibilityRole="button"
            accessibilityLabel={t("nav.back")}
            onPress={goBack}
            style={({ pressed }) => [styles.backButton, pressed && styles.pressed]}
          >
            <ArrowLeft size={19} color={colors.textPrimary} />
          </Pressable>
        ) : (
          <View style={styles.brandMark}>
            <Activity size={18} color={colors.accent} />
          </View>
        )}
        <View style={styles.brandText}>
          <Text style={styles.brandTitle}>{showIncident ? t("nav.incident") : t("app.title")}</Text>
          <Text style={styles.brandSubtitle}>{showIncident ? t("nav.live") : t("app.subtitle")}</Text>
        </View>
        <Pressable
          accessibilityRole="button"
          accessibilityLabel={t("lang.toggleLabel")}
          onPress={() => void setLang(lang === "en" ? "bn" : "en")}
          style={({ pressed }) => [styles.langButton, pressed && styles.pressed]}
        >
          <Text style={styles.langText}>{lang === "en" ? "বাংলা" : "EN"}</Text>
        </Pressable>
        <Badge tone={roleTone(role)}>{te("role", role)}</Badge>
      </View>

      <View style={styles.screen}>
        {showIncident ? (
          <IncidentScreen id={incidentId} />
        ) : route === "links" ? (
          <LinksScreen />
        ) : route === "settings" ? (
          <SettingsScreen />
        ) : (
          <DashboardScreen />
        )}
      </View>

      {!showIncident ? (
        <View style={[styles.tabBar, { paddingBottom: Math.max(insets.bottom, 8) }]}>
          {TABS.map((tab) => {
            const active = route === tab.route;
            const Icon = tab.icon;
            return (
              <Pressable
                key={tab.route}
                accessibilityRole="tab"
                accessibilityState={{ selected: active }}
                onPress={() => navigate(tab.route)}
                style={({ pressed }) => [styles.tab, pressed && styles.pressed]}
              >
                <View style={[styles.tabIndicator, active && styles.tabIndicatorActive]} />
                <Icon size={20} color={active ? colors.accent : colors.textMuted} strokeWidth={active ? 2.4 : 2} />
                <Text style={[styles.tabLabel, active && styles.tabLabelActive]}>{t(tab.label)}</Text>
              </Pressable>
            );
          })}
        </View>
      ) : null}
    </View>
  );
}

const createStyles = (colors: ColorTokens) =>
  StyleSheet.create({
    root: { flex: 1, backgroundColor: colors.background },
    header: {
      flexDirection: "row",
      alignItems: "center",
      gap: spacing.sm,
      paddingHorizontal: spacing.screenGutter,
      paddingBottom: spacing.sm,
      borderBottomWidth: 1,
      borderBottomColor: colors.border,
      backgroundColor: colors.backgroundElevated
    },
    brandMark: {
      width: 32,
      height: 32,
      borderRadius: spacing.borderRadiusSm,
      backgroundColor: colors.accentSoft,
      borderWidth: 1,
      borderColor: colors.accent,
      alignItems: "center",
      justifyContent: "center"
    },
    backButton: {
      width: 32,
      height: 32,
      borderRadius: spacing.borderRadiusSm,
      borderWidth: 1,
      borderColor: colors.borderStrong,
      alignItems: "center",
      justifyContent: "center"
    },
    langButton: {
      borderWidth: 1,
      borderColor: colors.borderStrong,
      borderRadius: spacing.borderRadiusFull,
      paddingHorizontal: spacing.sm,
      paddingVertical: 4
    },
    langText: { color: colors.textPrimary, fontSize: typography.fontSize.xs, fontWeight: "700" },
    brandText: { flex: 1, gap: 1 },
    brandTitle: { color: colors.textPrimary, fontSize: typography.fontSize.md, fontWeight: "800", letterSpacing: 0.3 },
    brandSubtitle: { color: colors.textMuted, fontSize: typography.fontSize.xs },
    screen: { flex: 1 },
    tabBar: {
      flexDirection: "row",
      borderTopWidth: 1,
      borderTopColor: colors.border,
      backgroundColor: colors.backgroundElevated,
      paddingTop: 4
    },
    tab: { flex: 1, alignItems: "center", justifyContent: "center", gap: 2, minHeight: 48 },
    tabIndicator: {
      position: "absolute",
      top: 0,
      width: 22,
      height: 2,
      borderRadius: 1,
      backgroundColor: "transparent"
    },
    tabIndicatorActive: { backgroundColor: colors.accent },
    tabLabel: { color: colors.textMuted, fontSize: typography.fontSize.micro, fontWeight: "700" },
    tabLabelActive: { color: colors.accent },
    pressed: { opacity: 0.65 }
  });
