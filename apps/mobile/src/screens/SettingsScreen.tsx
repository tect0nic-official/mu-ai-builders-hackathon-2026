import React, { useState } from "react";
import { Pressable, StyleSheet, Text, View } from "react-native";
import { Check, Moon, RotateCcw, ShieldCheck, Sun } from "lucide-react-native";
import { api, asApiError, type ApiError } from "../api/client";
import { Badge, Button, Card, ErrorNotice, Field, Mono, ScreenScroll, ScreenTitle } from "../components/ui";
import type { Key } from "../i18n";
import { useAppStore } from "../store/use-app-store";
import type { Readyz, Role } from "../types";
import { spacing, typography, useThemeColors, useThemedStyles, type ColorTokens, type Tone } from "../theme";
import {
  DEFAULT_ACTOR,
  DEFAULT_BASE_URL,
  DEFAULT_ROLE,
  ROLES,
  normalizeBaseUrl
} from "../utils/config";
import { useI18n } from "../i18n";
import { depTone } from "../utils/format";

const ROLE_TONE: Record<Role, Tone> = {
  viewer: "gray",
  operator: "green",
  approver: "blue",
  admin: "violet"
};

export function SettingsScreen() {
  const { t, te, lang } = useI18n();
  const setLang = useAppStore((state) => state.setLang);
  const colors = useThemeColors();
  const styles = useThemedStyles(createStyles);
  const storedBaseUrl = useAppStore((state) => state.apiBaseUrl);
  const storedActor = useAppStore((state) => state.actor);
  const storedRole = useAppStore((state) => state.role);
  const theme = useAppStore((state) => state.theme);
  const setTheme = useAppStore((state) => state.setTheme);
  const saveSettings = useAppStore((state) => state.saveSettings);

  const [baseUrl, setBaseUrl] = useState(storedBaseUrl);
  const [actor, setActor] = useState(storedActor);
  const [role, setRole] = useState<Role>(storedRole);
  const [saved, setSaved] = useState(false);
  const [testing, setTesting] = useState(false);
  const [testReady, setTestReady] = useState<Readyz | null>(null);
  const [testError, setTestError] = useState<ApiError | null>(null);

  const dirty =
    normalizeBaseUrl(baseUrl) !== storedBaseUrl ||
    actor.trim() !== storedActor ||
    role !== storedRole;

  const edit = () => {
    setSaved(false);
    setTestReady(null);
  };

  const save = async () => {
    await saveSettings({ apiBaseUrl: baseUrl, actor, role });
    setBaseUrl(normalizeBaseUrl(baseUrl));
    setActor(actor.trim() || DEFAULT_ACTOR);
    setSaved(true);
  };

  const reset = async () => {
    setBaseUrl(DEFAULT_BASE_URL);
    setActor(DEFAULT_ACTOR);
    setRole(DEFAULT_ROLE);
    await saveSettings({ apiBaseUrl: DEFAULT_BASE_URL, actor: DEFAULT_ACTOR, role: DEFAULT_ROLE });
    setTestReady(null);
    setTestError(null);
    setSaved(true);
  };

  const test = async () => {
    setTesting(true);
    setTestError(null);
    setTestReady(null);
    try {
      const next = await api.ping(normalizeBaseUrl(baseUrl));
      setTestReady(next);
    } catch (caught) {
      setTestError(asApiError(caught));
    } finally {
      setTesting(false);
    }
  };

  return (
    <ScreenScroll>
      <ScreenTitle title={t("nav.settings")} subtitle={t("set.subtitle")} right={<Badge tone={ROLE_TONE[role]}>{te("role", role)}</Badge>} />

      <Card title={t("sec.appearance")}>
        <Text style={styles.note}>
          Light is the default for projector demos. The choice is stored on this device with AsyncStorage.
        </Text>
        <View style={styles.themeRow}>
          {(
            [
              { value: "light", label: t("theme.light"), icon: Sun },
              { value: "dark", label: t("theme.dark"), icon: Moon }
            ] as const
          ).map((option) => {
            const selected = theme === option.value;
            const Icon = option.icon;
            return (
              <Pressable
                key={option.value}
                accessibilityRole="radio"
                accessibilityState={{ selected }}
                onPress={() => void setTheme(option.value)}
                style={({ pressed }) => [
                  styles.themeChip,
                  selected && styles.themeChipSelected,
                  pressed && styles.roleChipPressed
                ]}
              >
                <Icon size={14} color={selected ? colors.accent : colors.textMuted} />
                <Text style={[styles.themeLabel, selected && styles.themeLabelSelected]}>{option.label}</Text>
              </Pressable>
            );
          })}
        </View>
      </Card>

      <Card title={t("lang.title")}>
        <Text style={styles.note}>{t("lang.note")}</Text>
        <View style={styles.themeRow}>
          {(
            [
              { value: "en", label: "English" },
              { value: "bn", label: "বাংলা" }
            ] as const
          ).map((option) => {
            const selected = lang === option.value;
            return (
              <Pressable
                key={option.value}
                accessibilityRole="radio"
                accessibilityState={{ selected }}
                onPress={() => void setLang(option.value)}
                style={({ pressed }) => [
                  styles.themeChip,
                  selected && styles.themeChipSelected,
                  pressed && styles.roleChipPressed
                ]}
              >
                <Text style={[styles.themeLabel, selected && styles.themeLabelSelected]}>{option.label}</Text>
              </Pressable>
            );
          })}
        </View>
      </Card>

      <Card title={t("sec.apiUrl")}>
        <Field
          label="Base URL"
          value={baseUrl}
          onChangeText={(value) => {
            setBaseUrl(value);
            edit();
          }}
          placeholder={DEFAULT_BASE_URL}
          keyboardType="url"
          mono
          hint="No trailing slash. The app sends every request to this origin through nginx."
        />
        <View style={styles.quickRow}>
          <Button
            label="Production (VPS)"
            compact
            onPress={() => {
              setBaseUrl(DEFAULT_BASE_URL);
              edit();
            }}
          />
          <Button
            label="LAN example"
            compact
            onPress={() => {
              setBaseUrl("http://192.168.1.10:8080");
              edit();
            }}
          />
        </View>
        <Text style={styles.note}>
          Default is the production API on the VPS. Local URLs (localhost, 10.0.2.2) are reset to production on start because a phone cannot reach them.
        </Text>
      </Card>

      <Card title={t("sec.actorRole")}>
        <Field
          label={t("set.actorName")}
          value={actor}
          onChangeText={(value) => {
            setActor(value);
            edit();
          }}
          placeholder="oncall"
          autoCapitalize="words"
          hint="Sent as the X-Actor header on every request."
        />
        <Text style={styles.sectionLabel}>{t("set.role")}</Text>
        <View style={styles.roleGrid}>
          {ROLES.map((item) => {
            const selected = item === role;
            return (
              <Pressable
                key={item}
                accessibilityRole="radio"
                accessibilityState={{ selected }}
                onPress={() => {
                  setRole(item);
                  edit();
                }}
                style={({ pressed }) => [
                  styles.roleChip,
                  selected && styles.roleChipSelected,
                  pressed && styles.roleChipPressed
                ]}
              >
                {selected ? <Check size={12} color={colors.textPrimary} /> : null}
                <Text style={[styles.roleLabel, selected && styles.roleLabelSelected]}>{te("role", item)}</Text>
              </Pressable>
            );
          })}
        </View>
        <Text style={styles.note}>{t(`roleHint.${role}` as Key)}</Text>
        <View style={styles.headers}>
          <Text style={styles.sectionLabel}>Request headers</Text>
          <Mono style={styles.headerLine}>X-Actor: {actor.trim() || DEFAULT_ACTOR}</Mono>
          <Mono style={styles.headerLine}>X-Role: {role}</Mono>
        </View>
      </Card>

      <Card title={t("sec.connection")}>
        <View style={styles.testRow}>
          <Button label={t("set.testReadyz")} variant="primary" compact onPress={() => void test()} pending={testing} />
          {saved && !dirty ? (
            <View style={styles.saved}>
              <ShieldCheck size={13} color={colors.green} />
              <Text style={styles.savedText}>{t("common.saved")}</Text>
            </View>
          ) : (
            <Text style={styles.unsaved}>{dirty ? t("common.unsaved") : t("common.inSync")}</Text>
          )}
        </View>
        {testReady ? (
          <View style={styles.readyResult}>
            <View style={styles.readyHead}>
              <Text style={styles.readyStatus}>status {testReady.status}</Text>
              <Mono style={styles.readyInstance}>{testReady.instance_id}</Mono>
            </View>
            <View style={styles.depRow}>
              {Object.entries(testReady.dependencies).map(([name, value]) => (
                <View key={name} style={styles.depItem}>
                  <Text style={styles.depName}>{name}</Text>
                  <Badge tone={depTone(value)}>{value}</Badge>
                </View>
              ))}
            </View>
          </View>
        ) : null}
        <ErrorNotice error={testError} />
        <Text style={styles.note}>
          Test uses the URL in the field, even before saving. Saving stores settings on this device with
          AsyncStorage.
        </Text>
      </Card>

      <View style={styles.actions}>
        <Button label={t("common.save")} variant="primary" onPress={() => void save()} disabled={!dirty && saved} />
        <Button label={t("common.reset")} variant="subtle" onPress={() => void reset()} />
      </View>

      <Card title={t("sec.about")}>
        <View style={styles.aboutRow}>
          <RotateCcw size={14} color={colors.textMuted} />
          <Text style={styles.aboutText}>
            CHA-BAGAN OPS AI operator console · Expo {`SDK 58`} · light theme by default, dark for 2 a.m. on-call use.
          </Text>
        </View>
        {saved ? (
          <View style={styles.savedRow}>
            <ShieldCheck size={13} color={colors.green} />
            <Text style={styles.savedText}>Settings saved on this device.</Text>
          </View>
        ) : null}
      </Card>
    </ScreenScroll>
  );
}

const createStyles = (colors: ColorTokens) =>
  StyleSheet.create({
  quickRow: { flexDirection: "row", flexWrap: "wrap", gap: 6 },
  themeRow: { flexDirection: "row", flexWrap: "wrap", gap: 6 },
  themeChip: {
    flexDirection: "row",
    alignItems: "center",
    gap: 6,
    borderWidth: 1,
    borderColor: colors.borderStrong,
    backgroundColor: colors.backgroundElevated,
    borderRadius: spacing.borderRadiusFull,
    paddingHorizontal: spacing.md,
    paddingVertical: 7
  },
  themeChipSelected: { borderColor: colors.accent, backgroundColor: colors.accentSoft },
  themeLabel: { color: colors.textSecondary, fontSize: typography.fontSize.sm, fontWeight: "700" },
  themeLabelSelected: { color: colors.textPrimary },
  note: { color: colors.textMuted, fontSize: typography.fontSize.xs, lineHeight: typography.lineHeight.normal },
  sectionLabel: {
    color: colors.textSecondary,
    fontSize: typography.fontSize.xs,
    fontWeight: "800",
    letterSpacing: 0.8,
    marginTop: spacing.xs
  },
  roleGrid: { flexDirection: "row", flexWrap: "wrap", gap: 6 },
  roleChip: {
    flexDirection: "row",
    alignItems: "center",
    gap: 4,
    borderWidth: 1,
    borderColor: colors.borderStrong,
    backgroundColor: colors.backgroundElevated,
    borderRadius: spacing.borderRadiusFull,
    paddingHorizontal: spacing.md,
    paddingVertical: 7
  },
  roleChipSelected: { borderColor: colors.accent, backgroundColor: colors.accentSoft },
  roleChipPressed: { opacity: 0.75 },
  roleLabel: { color: colors.textSecondary, fontSize: typography.fontSize.sm, fontWeight: "700" },
  roleLabelSelected: { color: colors.textPrimary },
  headers: { gap: 3, marginTop: spacing.sm },
  headerLine: { color: colors.textSecondary, fontSize: typography.fontSize.xs },
  testRow: { flexDirection: "row", alignItems: "center", justifyContent: "space-between", gap: spacing.sm },
  saved: { flexDirection: "row", alignItems: "center", gap: 4 },
  savedText: { color: colors.green, fontSize: typography.fontSize.xs, fontWeight: "700" },
  unsaved: { color: colors.textMuted, fontSize: typography.fontSize.xs },
  readyResult: {
    borderWidth: 1,
    borderColor: colors.green,
    backgroundColor: colors.greenSoft,
    borderRadius: spacing.borderRadiusSm,
    padding: spacing.sm,
    gap: spacing.sm
  },
  readyHead: { flexDirection: "row", alignItems: "center", justifyContent: "space-between", gap: spacing.sm },
  readyStatus: { color: colors.green, fontSize: typography.fontSize.sm, fontWeight: "700" },
  readyInstance: { color: colors.textSecondary, fontSize: typography.fontSize.xs },
  depRow: { flexDirection: "row", flexWrap: "wrap", gap: spacing.md },
  depItem: { flexDirection: "row", alignItems: "center", gap: 5 },
  depName: { color: colors.textSecondary, fontSize: typography.fontSize.sm },
  actions: { flexDirection: "row", gap: spacing.sm, flexWrap: "wrap" },
  aboutRow: { flexDirection: "row", alignItems: "flex-start", gap: 6 },
  aboutText: { color: colors.textMuted, fontSize: typography.fontSize.xs, lineHeight: typography.lineHeight.normal, flex: 1 },
  savedRow: { flexDirection: "row", alignItems: "center", gap: 4 }
});
