import React, { useMemo, useState } from "react";
import { ActivityIndicator, Alert, Pressable, StyleSheet, Switch, Text, View } from "react-native";
import { ChevronRight, Activity, Play, ShieldAlert, RefreshCw } from "lucide-react-native";
import { api, paths } from "../api/client";
import { usePoll, useMutation } from "../api/hooks";
import { useI18n } from "../i18n";
import { useAppStore } from "../store/use-app-store";
import type { Control, Incident, Replayable } from "../types";
import { spacing, typography, useThemeColors, useThemedStyles, type ColorTokens, type Tone } from "../theme";
import { SCENARIOS, POLL_INTERVAL_MS } from "../utils/config";
import { depTone, fmtTime, hostLabel, num, pct, sevTone, statusTone } from "../utils/format";
import {
  Badge,
  Banner,
  Card,
  EmptyState,
  ErrorNotice,
  Field,
  Mono,
  ScreenScroll,
  ScreenTitle
} from "../components/ui";

const SEVERITY_COLOR = (colors: ColorTokens): Record<string, string> => ({
  "SEV-1": colors.red,
  "SEV-2": colors.orange,
  "SEV-3": colors.amber,
  UNATTRIBUTED: colors.gray
});

function roleTone(role: string): Tone {
  if (role === "admin") return "violet";
  if (role === "approver") return "blue";
  if (role === "operator") return "green";
  return "gray";
}

type TKey = Parameters<ReturnType<typeof useI18n>["t"]>[0];

export function DashboardScreen() {
  const { t } = useI18n();
  const colors = useThemeColors();
  const styles = useThemedStyles(createStyles);
  const severityColor = SEVERITY_COLOR(colors);
  const apiBaseUrl = useAppStore((state) => state.apiBaseUrl);
  const role = useAppStore((state) => state.role);
  const openIncident = useAppStore((state) => state.openIncident);

  const incidents = usePoll(api.incidents, POLL_INTERVAL_MS);
  const ready = usePoll(api.readyz, POLL_INTERVAL_MS);
  const control = usePoll(api.control, POLL_INTERVAL_MS);

  const [reason, setReason] = useState("");
  const [runningScenario, setRunningScenario] = useState<string | null>(null);
  const [lastRun, setLastRun] = useState<Incident | null>(null);
  const [refreshing, setRefreshing] = useState(false);

  const refreshAll = async () => {
    setRefreshing(true);
    try {
      await Promise.all([incidents.refresh(), ready.refresh(), control.refresh()]);
    } finally {
      setRefreshing(false);
    }
  };

  const run = useMutation<string, Replayable<Incident>>(
    (scenario, key) => api.post<Incident>(paths.scenario(scenario), {}, key),
    (incident) => {
      setLastRun(incident);
      void incidents.refresh();
      void control.refresh();
    }
  );

  const kill = useMutation<{ engaged: boolean; reason: string }, Replayable<Control>>(
    (arg, key) => api.post<Control>(paths.killSwitch, arg, key),
    () => {
      void control.refresh();
      void incidents.refresh();
    }
  );

  const sortedIncidents = useMemo(() => {
    const list = incidents.data ?? [];
    return [...list].sort((a, b) => b.created_at.localeCompare(a.created_at));
  }, [incidents.data]);

  const dependencies = Object.entries(ready.data?.dependencies ?? {});
  const down = dependencies.filter(([, value]) => value !== "up");
  const degraded = Boolean(ready.error) || down.length > 0;
  const engaged = control.data?.kill_switch ?? false;
  const isAdmin = role === "admin";

  const toggleKillSwitch = (next: boolean) => {
    if (!isAdmin || !reason.trim()) return;
    if (!next) {
      void kill.run({ engaged: false, reason: reason.trim() });
      return;
    }
    Alert.alert(
      "Engage kill switch?",
      "All incidents drop to L0 (human only) in one step. You can release it from this screen.",
      [
        { text: "Cancel", style: "cancel" },
        { text: "Engage", style: "destructive", onPress: () => void kill.run({ engaged: true, reason: reason.trim() }) }
      ]
    );
  };

  const runScenario = (scenario: string) => {
    setLastRun(null);
    setRunningScenario(scenario);
    void run.run(scenario).finally(() => setRunningScenario(null));
  };

  return (
    <ScreenScroll refreshing={refreshing} onRefresh={() => void refreshAll()}>
      <ScreenTitle
        title="On-call"
        subtitle={`CHA-BAGAN OPS AI · ${hostLabel(apiBaseUrl)}`}
        right={<Badge tone={roleTone(role)}>{role}</Badge>}
      />

      {degraded ? (
        <Banner tone="amber" title={t("tpl.degraded")}>
          {ready.error
            ? `API unreachable at ${apiBaseUrl}. Showing last known data${ready.lastUpdated ? ` (updated ${fmtTime(new Date(ready.lastUpdated).toISOString())})` : " — none cached yet"}.`
            : `${down.map(([name, value]) => `${name}=${value}`).join(" · ")} — showing last known data.`}
        </Banner>
      ) : null}

      {engaged ? (
        <Banner tone="red" title={t("ks.banner")}>
          All incidents are at L0 (human only). Release the kill switch before automation can act again.
        </Banner>
      ) : null}

      <Card
        title={t("sec.dependencies")}
        right={
          <View style={styles.live}>
            <Activity size={12} color={ready.error ? colors.red : colors.green} />
            <Text style={[styles.liveText, { color: ready.error ? colors.red : colors.green }]}>
              {ready.error ? "unreachable" : "polling 3s"}
            </Text>
          </View>
        }
      >
        {dependencies.length === 0 ? (
          <EmptyState text={ready.loaded ? "No dependency data." : "Waiting for /readyz…"} />
        ) : (
          <View style={styles.depRow}>
            {dependencies.map(([name, value]) => (
              <View key={name} style={styles.depItem}>
                <Text style={styles.depName}>{name}</Text>
                <Badge tone={depTone(value)}>{value}</Badge>
              </View>
            ))}
          </View>
        )}
        {ready.data ? (
          <Text style={styles.instance}>
            instance <Mono>{ready.data.instance_id}</Mono> · status <Mono>{ready.data.status}</Mono>
          </Text>
        ) : null}
      </Card>

      <Card
        title={t("sec.killSwitch")}
        right={<Badge tone={engaged ? "red" : isAdmin ? "green" : "gray"}>{engaged ? "engaged" : isAdmin ? "off" : "admin only"}</Badge>}
      >
        <View style={styles.killRow}>
          <View style={styles.killText}>
            <Text style={styles.killLabel}>{engaged ? "Automation halted" : "Automation allowed"}</Text>
            <Text style={styles.killHint}>
              {isAdmin
                ? "Requires a reason. Drops every incident to L0 in one step."
                : `Current role is ${role}. Switch to admin in Settings to operate this switch.`}
            </Text>
          </View>
          <Switch
            value={engaged}
            disabled={!isAdmin || !reason.trim() || kill.pending}
            onValueChange={toggleKillSwitch}
            trackColor={{ false: colors.borderStrong, true: colors.red }}
            thumbColor={colors.textPrimary}
          />
        </View>
        {isAdmin ? (
          <Field label="Reason (required)" value={reason} onChangeText={setReason} placeholder="Why change global autonomy?" />
        ) : null}
        {kill.pending ? <Text style={styles.pendingText}>Applying kill switch…</Text> : null}
        <ErrorNotice error={kill.error} />
      </Card>

      <Card
        title={t("sec.runScenario")}
        right={<Badge tone="gray">A–R</Badge>}
      >
        <View style={styles.scenarioGrid}>
          {SCENARIOS.map((scenario) => {
            const isRunning = runningScenario === scenario;
            return (
              <Pressable
                key={scenario}
                accessibilityRole="button"
                accessibilityLabel={`${t("scn.run", { s: scenario })}: ${t(`scn.${scenario}.title` as TKey)}`}
                disabled={runningScenario !== null}
                onPress={() => runScenario(scenario)}
                style={({ pressed }) => [
                  styles.scenarioButton,
                  pressed && styles.scenarioPressed,
                  runningScenario !== null && runningScenario !== scenario && styles.scenarioDimmed
                ]}
              >
                {isRunning ? (
                  <ActivityIndicator size="small" color={colors.accent} />
                ) : (
                  <Text style={styles.scenarioLabel}>{scenario}</Text>
                )}
                <View style={styles.scenarioText}>
                  <Text style={styles.scenarioTitle}>{t(`scn.${scenario}.title` as TKey)}</Text>
                  <Text style={styles.scenarioDesc}>{t(`scn.${scenario}.desc` as TKey)}</Text>
                </View>
              </Pressable>
            );
          })}
        </View>
        <View style={styles.runNote}>
          <Play size={12} color={colors.textMuted} />
          <Text style={styles.runNoteText}>
            Part I: A–H · Part II (72h SLO): I–R. Each run creates an incident with a fresh id.
          </Text>
        </View>
        {lastRun ? (
          <Pressable
            accessibilityRole="button"
            onPress={() => openIncident(lastRun.id)}
            style={({ pressed }) => [styles.lastRun, pressed && styles.scenarioPressed]}
          >
            <View style={styles.lastRunText}>
              <Text style={styles.lastRunTitle}>
                Scenario {lastRun.scenario} created <Mono>{lastRun.id}</Mono>
              </Text>
              <Text style={styles.lastRunMeta}>
                {lastRun.service} · {lastRun.status}
              </Text>
            </View>
            <ChevronRight size={16} color={colors.textMuted} />
          </Pressable>
        ) : null}
        <ErrorNotice error={run.error} />
      </Card>

      <Card
        title={`${t("sec.incidents")} · ${sortedIncidents.length}`}
        right={
          <Pressable
            accessibilityRole="button"
            accessibilityLabel="Refresh incidents"
            onPress={() => void refreshAll()}
            style={styles.refreshButton}
          >
            <RefreshCw size={13} color={colors.textSecondary} />
            <Text style={styles.refreshText}>{incidents.lastUpdated ? "updated" : "refresh"}</Text>
          </Pressable>
        }
      >
        <ErrorNotice error={incidents.error} />
        {sortedIncidents.length === 0 ? (
          <EmptyState text={incidents.loaded ? "No incidents. Run a scenario above." : "Loading incidents…"} />
        ) : (
          <View style={styles.incidentList}>
            {sortedIncidents.map((incident) => (
              <Pressable
                key={incident.id}
                accessibilityRole="button"
                accessibilityLabel={`Incident ${incident.id}, ${incident.status}, ${incident.severity}`}
                onPress={() => openIncident(incident.id)}
                style={({ pressed }) => [
                  styles.incidentCard,
                  { borderLeftColor: severityColor[incident.severity] ?? colors.gray },
                  pressed && styles.incidentPressed
                ]}
              >
                <View style={styles.incidentTop}>
                  <View style={styles.incidentTitleBlock}>
                    <Text style={styles.incidentService}>{incident.service}</Text>
                    <Text style={styles.incidentSummary} numberOfLines={2}>
                      {incident.summary}
                    </Text>
                  </View>
                  <ChevronRight size={18} color={colors.textMuted} />
                </View>
                <View style={styles.incidentBadges}>
                  <Badge tone={statusTone(incident.status)}>{incident.status}</Badge>
                  <Badge tone={sevTone(incident.severity)}>{incident.severity}</Badge>
                  <Badge tone={incident.autonomy === "L0" ? "red" : "gray"}>{incident.autonomy}</Badge>
                  <Badge tone={incident.processing_state === "failed" ? "red" : incident.processing_state === "processing" ? "amber" : "gray"}>
                    {incident.processing_state}
                  </Badge>
                </View>
                <View style={styles.incidentMeta}>
                  <Mono style={styles.incidentId}>{incident.id}</Mono>
                  <Text style={styles.incidentMetric}>
                    burn <Text style={[styles.incidentMetricValue, incident.indicator.burn_rate >= 1 && styles.hot]}>{num(incident.indicator.burn_rate)}x</Text>
                  </Text>
                  <Text style={styles.incidentMetric}>budget {pct(incident.budget_consumed_fraction, 1)}</Text>
                </View>
              </Pressable>
            ))}
          </View>
        )}
      </Card>

      <View style={styles.footer}>
        <ShieldAlert size={13} color={colors.textMuted} />
        <Text style={styles.footerText}>
          Poll every 3s · mutations use Idempotency-Key · headers X-Actor / X-Role
        </Text>
      </View>
    </ScreenScroll>
  );
}

const createStyles = (colors: ColorTokens) =>
  StyleSheet.create({
  live: { flexDirection: "row", alignItems: "center", gap: 4 },
  liveText: { fontSize: typography.fontSize.xs, fontWeight: "700" },
  depRow: { flexDirection: "row", flexWrap: "wrap", gap: spacing.md },
  depItem: { flexDirection: "row", alignItems: "center", gap: 5 },
  depName: { color: colors.textSecondary, fontSize: typography.fontSize.sm },
  instance: { color: colors.textMuted, fontSize: typography.fontSize.xs, marginTop: 2 },
  killRow: { flexDirection: "row", alignItems: "center", gap: spacing.md },
  killText: { flex: 1, gap: 2 },
  killLabel: { color: colors.textPrimary, fontSize: typography.fontSize.base, fontWeight: "700" },
  killHint: { color: colors.textMuted, fontSize: typography.fontSize.xs, lineHeight: typography.lineHeight.tight },
  pendingText: { color: colors.amber, fontSize: typography.fontSize.xs },
  scenarioGrid: { flexDirection: "row", flexWrap: "wrap", gap: 7 },
  scenarioButton: {
    width: "48%",
    flexGrow: 1,
    flexDirection: "row",
    gap: 6,
    padding: 6,
    borderRadius: spacing.borderRadiusSm,
    borderWidth: 1,
    borderColor: colors.borderStrong,
    backgroundColor: colors.backgroundElevated,
    alignItems: "flex-start"
  },
  scenarioText: { flex: 1 },
  scenarioTitle: { color: colors.textPrimary, fontSize: typography.fontSize.xs, fontWeight: "700" },
  scenarioDesc: { color: colors.textMuted, fontSize: 10 },
  scenarioPressed: { backgroundColor: colors.cardPressed, borderColor: colors.accent },
  scenarioDimmed: { opacity: 0.45 },
  scenarioLabel: { color: colors.textPrimary, fontSize: typography.fontSize.base, fontWeight: "800", fontFamily: typography.fontFamily.mono },
  runNote: { flexDirection: "row", alignItems: "flex-start", gap: 5 },
  runNoteText: { flex: 1, color: colors.textMuted, fontSize: typography.fontSize.xs, lineHeight: typography.lineHeight.tight },
  lastRun: {
    flexDirection: "row",
    alignItems: "center",
    gap: spacing.sm,
    borderWidth: 1,
    borderColor: colors.accent,
    backgroundColor: colors.accentSoft,
    borderRadius: spacing.borderRadiusSm,
    padding: spacing.sm
  },
  lastRunText: { flex: 1, gap: 2 },
  lastRunTitle: { color: colors.textPrimary, fontSize: typography.fontSize.sm },
  lastRunMeta: { color: colors.textSecondary, fontSize: typography.fontSize.xs },
  refreshButton: { flexDirection: "row", alignItems: "center", gap: 4, paddingVertical: 4 },
  refreshText: { color: colors.textSecondary, fontSize: typography.fontSize.xs },
  incidentList: { gap: spacing.sm },
  incidentCard: {
    borderWidth: 1,
    borderColor: colors.border,
    borderLeftWidth: 3,
    borderRadius: spacing.borderRadiusSm,
    backgroundColor: colors.backgroundElevated,
    padding: spacing.sm,
    gap: 6
  },
  incidentPressed: { backgroundColor: colors.cardPressed },
  incidentTop: { flexDirection: "row", alignItems: "center", gap: spacing.sm },
  incidentTitleBlock: { flex: 1, gap: 2 },
  incidentService: { color: colors.textPrimary, fontSize: typography.fontSize.base, fontWeight: "700" },
  incidentSummary: { color: colors.textSecondary, fontSize: typography.fontSize.sm, lineHeight: typography.lineHeight.normal },
  incidentBadges: { flexDirection: "row", flexWrap: "wrap", gap: 4 },
  incidentMeta: { flexDirection: "row", alignItems: "center", gap: spacing.sm, flexWrap: "wrap" },
  incidentId: { color: colors.textMuted, fontSize: typography.fontSize.xs, flexShrink: 1 },
  incidentMetric: { color: colors.textMuted, fontSize: typography.fontSize.xs },
  incidentMetricValue: { color: colors.textPrimary, fontWeight: "700" },
  hot: { color: colors.red },
  footer: { flexDirection: "row", alignItems: "center", gap: 6, paddingVertical: spacing.sm },
  footerText: { color: colors.textMuted, fontSize: typography.fontSize.xs, flex: 1 }
});
