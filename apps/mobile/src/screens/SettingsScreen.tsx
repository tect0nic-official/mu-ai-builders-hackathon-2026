import React, { useState } from "react";
import { Pressable, StyleSheet, Text, View } from "react-native";
import { Check, Moon, RotateCcw, ShieldCheck, Sun } from "lucide-react-native";
import { api, asApiError, type ApiError } from "../api/client";
import { Badge, Button, Card, ErrorNotice, Field, Mono, ScreenScroll, ScreenTitle } from "../components/ui";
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
import { depTone } from "../utils/format";

const ROLE_TONE: Record<Role, Tone> = {
  viewer: "gray",
  operator: "green",
  approver: "blue",
  admin: "violet"
};

const ROLE_HINT: Record<Role, string> = {
  viewer: "Read-only: browse incidents, indicators and links.",
  operator: "Run scenarios and execute approved actions.",
  approver: "Approve or reject plans and actions.",
  admin: "Everything, including the global kill switch."
};

export function SettingsScreen() {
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
      <ScreenTitle title="Settings" subtitle="Identity and API endpoint" right={<Badge tone={ROLE_TONE[role]}>{role}</Badge>} />

      <Card title="Appearance">
        <Text style={styles.note}>
          Light is the default for projector demos. The choice is stored on this device with AsyncStorage.
        </Text>
        <View style={styles.themeRow}>
          {(
            [
              { value: "light", label: "Light", icon: Sun },
              { value: "dark", label: "Dark", icon: Moon }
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

      <Card title="API base URL">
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
            label="Android emulator"
            compact
            onPress={() => {
              setBaseUrl("http://10.0.2.2:8080");
              edit();
            }}
          />
          <Button
            label="iOS simulator"
            compact
            onPress={() => {
              setBaseUrl("http://localhost:8080");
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
          Expo Go on a physical phone cannot reach localhost or 10.0.2.2. Use the host machine's LAN IP and
          keep the phone on the same network.
        </Text>
      </Card>

      <Card title="Actor and role">
        <Field
          label="Actor name"
          value={actor}
          onChangeText={(value) => {
            setActor(value);
            edit();
          }}
          placeholder="oncall"
          autoCapitalize="words"
          hint="Sent as the X-Actor header on every request."
        />
        <Text style={styles.sectionLabel}>Role</Text>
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
                <Text style={[styles.roleLabel, selected && styles.roleLabelSelected]}>{item}</Text>
              </Pressable>
            );
          })}
        </View>
        <Text style={styles.note}>{ROLE_HINT[role]}</Text>
        <View style={styles.headers}>
          <Text style={styles.sectionLabel}>Request headers</Text>
          <Mono style={styles.headerLine}>X-Actor: {actor.trim() || DEFAULT_ACTOR}</Mono>
          <Mono style={styles.headerLine}>X-Role: {role}</Mono>
        </View>
      </Card>

      <Card title="Connection">
        <View style={styles.testRow}>
          <Button label="Test /readyz" variant="primary" compact onPress={() => void test()} pending={testing} />
          {saved && !dirty ? (
            <View style={styles.saved}>
              <ShieldCheck size={13} color={colors.green} />
              <Text style={styles.savedText}>Saved</Text>
            </View>
          ) : (
            <Text style={styles.unsaved}>{dirty ? "Unsaved changes" : "In sync"}</Text>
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
        <Button label="Save settings" variant="primary" onPress={() => void save()} disabled={!dirty && saved} />
        <Button label="Reset defaults" variant="subtle" onPress={() => void reset()} />
      </View>

      <Card title="About">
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
