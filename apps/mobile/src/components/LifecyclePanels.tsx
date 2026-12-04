import React, { useState } from "react";
import { Alert, StyleSheet, Switch, Text, View } from "react-native";
import { api, paths } from "../api/client";
import { useMutation } from "../api/hooks";
import type { BlastRadius, HistoryEvent, Incident, Replayable, SLOEval } from "../types";
import { spacing, typography, useThemeColors, useThemedStyles, type ColorTokens, type Tone } from "../theme";
import { fmtTime, num, pct, shortJson } from "../utils/format";
import { Badge, Button, Card, EmptyState, ErrorNotice, Field, InfoRow, Mono } from "./ui";

export function BlastCard({ blast }: { blast: BlastRadius | null }) {
  const styles = useThemedStyles(createStyles);
  return (
    <Card
      title="Blast radius"
      right={blast ? <Badge tone={blast.user_visible ? "red" : "green"}>{blast.user_visible ? "user-visible" : "internal only"}</Badge> : undefined}
    >
      {!blast ? (
        <EmptyState text="Not computed yet." />
      ) : (
        <View style={styles.rows}>
          <InfoRow label="Services">
            <Text style={styles.value}>{blast.affected_services.length > 0 ? blast.affected_services.join(", ") : "n/a"}</Text>
          </InfoRow>
          <InfoRow label="Internal err">
            <Text style={styles.value}>{pct(blast.internal_error_rate)}</Text>
          </InfoRow>
          <InfoRow label="User-visible">
            <Text style={styles.value}>{pct(blast.user_visible_error_rate)}</Text>
          </InfoRow>
          <InfoRow label="Retry ampl.">
            <Text style={styles.value}>{num(blast.retry_amplification)}x</Text>
          </InfoRow>
          {blast.affected_pods ? (
            <InfoRow label="Pods">
              <Text style={styles.value}>{blast.affected_pods.join(", ")}</Text>
            </InfoRow>
          ) : null}
        </View>
      )}
    </Card>
  );
}

type VerifyArg = { cause_removed: boolean; symptom_resolved: boolean; notes: string };

export function VerificationCard({ id, incident, onChange }: { id: string; incident: Incident; onChange: () => void }) {
  const colors = useThemeColors();
  const styles = useThemedStyles(createStyles);
  const [causeRemoved, setCauseRemoved] = useState(false);
  const [symptomResolved, setSymptomResolved] = useState(false);
  const [notes, setNotes] = useState("");
  const [summary, setSummary] = useState("");

  const verify = useMutation<VerifyArg, Replayable<Incident>>(
    (arg, key) => api.post<Incident>(paths.verification(id), arg, key),
    () => onChange()
  );
  const close = useMutation<{ summary: string }, Replayable<Incident>>(
    (arg, key) => api.post<Incident>(paths.closure(id), arg, key),
    () => onChange()
  );
  const takeover = useMutation<null, Replayable<Incident>>(
    (_arg, key) => api.post<Incident>(paths.takeover(id), {}, key),
    () => onChange()
  );

  const confirmTakeover = () => {
    Alert.alert(
      "Take over incident?",
      "Autonomy drops to L0 for this incident. Automation stops acting and a human owns the next steps.",
      [
        { text: "Cancel", style: "cancel" },
        { text: "Take over", style: "destructive", onPress: () => void takeover.run(null) }
      ]
    );
  };

  return (
    <Card title="Verify · close · takeover">
      {incident.verification ? (
        <View style={styles.verificationRecord}>
          <Text style={styles.recordLabel}>Recorded verification</Text>
          <View style={styles.recordBadges}>
            <Badge tone={incident.verification.cause_removed ? "green" : "red"}>
              cause {incident.verification.cause_removed ? "removed" : "present"}
            </Badge>
            <Badge tone={incident.verification.symptom_resolved ? "green" : "red"}>
              symptom {incident.verification.symptom_resolved ? "resolved" : "present"}
            </Badge>
            <Text style={styles.recordTime}>{fmtTime(incident.verification.at)}</Text>
          </View>
        </View>
      ) : null}

      <View style={styles.switchRow}>
        <View style={styles.switchText}>
          <Text style={styles.switchLabel}>Cause removed</Text>
          <Text style={styles.switchHint}>The bad change is reverted or fixed.</Text>
        </View>
        <Switch
          value={causeRemoved}
          onValueChange={setCauseRemoved}
          trackColor={{ false: colors.borderStrong, true: colors.green }}
          thumbColor={colors.textPrimary}
        />
      </View>
      <View style={styles.switchRow}>
        <View style={styles.switchText}>
          <Text style={styles.switchLabel}>Symptom resolved</Text>
          <Text style={styles.switchHint}>User-visible error rate is back within SLO.</Text>
        </View>
        <Switch
          value={symptomResolved}
          onValueChange={setSymptomResolved}
          trackColor={{ false: colors.borderStrong, true: colors.green }}
          thumbColor={colors.textPrimary}
        />
      </View>
      <Field label="Verification notes" value={notes} onChangeText={setNotes} placeholder="What did you check?" />
      <Button
        label="Record verification"
        variant="success"
        onPress={() => void verify.run({ cause_removed: causeRemoved, symptom_resolved: symptomResolved, notes })}
        pending={verify.pending}
      />
      <ErrorNotice error={verify.error} />
      <Text style={styles.note}>Cause and symptom are separate checks. Both are required before closure succeeds.</Text>

      <View style={styles.divider} />
      <Field label="Closure summary" value={summary} onChangeText={setSummary} placeholder="What happened and what fixed it?" multiline />
      <View style={styles.buttons}>
        <Button
          label="Close incident"
          variant="primary"
          onPress={() => void close.run({ summary })}
          disabled={!summary}
          pending={close.pending}
        />
        <Button label="Human takeover (L0)" variant="danger" onPress={confirmTakeover} pending={takeover.pending} />
      </View>
      <ErrorNotice error={close.error} />
      <ErrorNotice error={takeover.error} />
    </Card>
  );
}

export function HistoryTimeline({ events }: { events: HistoryEvent[] }) {
  const styles = useThemedStyles(createStyles);
  return (
    <Card title="History">
      {events.length === 0 ? <EmptyState text="No history events." /> : null}
      <View style={styles.timeline}>
        {events.map((event) => {
          const payload = shortJson(event.payload);
          return (
            <View key={event.id} style={styles.event}>
              <View style={styles.eventDot} />
              <View style={styles.eventBody}>
                <View style={styles.eventHead}>
                  <Text style={styles.eventType}>{event.type}</Text>
                  <Text style={styles.eventTime}>{fmtTime(event.at)}</Text>
                </View>
                <View style={styles.eventMeta}>
                  <Text style={styles.eventActor}>{event.actor}</Text>
                  <Badge tone="gray">{event.instance_id}</Badge>
                </View>
                {payload ? <Mono style={styles.eventPayload}>{payload}</Mono> : null}
              </View>
            </View>
          );
        })}
      </View>
    </Card>
  );
}

const ALERT_TONE: Record<string, Tone> = {
  burn: "red",
  latency: "amber",
  merchant: "amber",
  no_data: "violet",
  insufficient_traffic: "gray"
};

export function SLOEvalPanel({ evaluation }: { evaluation: SLOEval }) {
  const styles = useThemedStyles(createStyles);
  const gaps = evaluation.gaps.slice(0, 5);
  const resets = evaluation.resets.slice(0, 5);
  const evidenceGaps = evaluation.evidence_gaps?.slice(0, 8) ?? [];

  return (
    <Card
      title="SLO evaluation · 72h"
      right={<Badge tone="violet">{evaluation.points} points</Badge>}
    >
      <View style={styles.rows}>
        <InfoRow label="Method">
          <Text style={styles.value}>{evaluation.budgeting_method}</Text>
        </InfoRow>
        <InfoRow label="Objective">
          <Text style={styles.value}>{pct(evaluation.objective, 3)}</Text>
        </InfoRow>
        <InfoRow label="Window">
          <Text style={styles.value}>
            {fmtTime(evaluation.start)} — {fmtTime(evaluation.end)}
          </Text>
        </InfoRow>
      </View>

      <Text style={styles.subhead}>Alerts</Text>
      {evaluation.alerts.length === 0 ? (
        <EmptyState text="No SLO alerts." />
      ) : (
        evaluation.alerts.map((alert, index) => (
          <View key={`${alert.kind}-${alert.sli}-${index}`} style={styles.alertRow}>
            <View style={styles.alertHead}>
              <Badge tone={ALERT_TONE[alert.kind] ?? "gray"}>{alert.kind}</Badge>
              <Mono style={styles.alertSli}>{alert.sli}{alert.key ? `[${alert.key}]` : ""}</Mono>
              {alert.tier ? <Badge tone="gray">T{alert.tier}</Badge> : null}
            </View>
            <Text style={styles.alertMessage}>{alert.message}</Text>
            <Text style={styles.alertAction}>action: {alert.action}</Text>
          </View>
        ))
      )}

      <Text style={styles.subhead}>SLIs</Text>
      {evaluation.slis.map((sli, index) => (
        <View key={`${sli.name}-${index}`} style={styles.sliRow}>
          <View style={styles.sliHead}>
            <Text style={styles.sliName}>{sli.name}</Text>
            <Badge tone={sli.errors > 0 ? "amber" : "green"}>{sli.kind}</Badge>
          </View>
          <Text style={styles.sliMeta}>
            objective {pct(sli.objective, 3)} · {sli.events} events · {sli.errors} errors
            {sli.key ? ` · ${sli.key}` : ""}
          </Text>
        </View>
      ))}

      {gaps.length > 0 || resets.length > 0 || evidenceGaps.length > 0 ? (
        <View style={styles.gaps}>
          <Text style={styles.subhead}>Data quality</Text>
          {gaps.length > 0 ? (
            <Text style={styles.gapText}>
              scrape gaps: {gaps.map((gap) => `${gap.sli}@${fmtTime(gap.start)} (${gap.points}p)`).join(", ")}
              {evaluation.gaps.length > gaps.length ? ` +${evaluation.gaps.length - gaps.length} more` : ""}
            </Text>
          ) : null}
          {resets.length > 0 ? (
            <Text style={styles.gapText}>
              counter resets: {resets.map((reset) => `${reset.series}@${fmtTime(reset.at)}`).join(", ")}
              {evaluation.resets.length > resets.length ? ` +${evaluation.resets.length - resets.length} more` : ""}
            </Text>
          ) : null}
          {evidenceGaps.length > 0 ? (
            <Text style={styles.gapText}>
              evidence gaps: {evidenceGaps.join("; ")}
              {evaluation.evidence_gaps && evaluation.evidence_gaps.length > evidenceGaps.length
                ? `; +${evaluation.evidence_gaps.length - evidenceGaps.length} more`
                : ""}
            </Text>
          ) : null}
          <Text style={styles.note}>Scrape gaps are never interpolated.</Text>
        </View>
      ) : null}
    </Card>
  );
}

const createStyles = (colors: ColorTokens) =>
  StyleSheet.create({
  rows: { gap: 3 },
  value: { color: colors.textPrimary, fontSize: typography.fontSize.sm, lineHeight: typography.lineHeight.normal },
  note: { color: colors.textMuted, fontSize: typography.fontSize.xs, lineHeight: typography.lineHeight.tight },
  verificationRecord: {
    backgroundColor: colors.backgroundElevated,
    borderWidth: 1,
    borderColor: colors.border,
    borderRadius: spacing.borderRadiusSm,
    padding: spacing.sm,
    gap: 4
  },
  recordLabel: { color: colors.textSecondary, fontSize: typography.fontSize.xs, fontWeight: "700" },
  recordBadges: { flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: 4 },
  recordTime: { color: colors.textMuted, fontSize: typography.fontSize.xs },
  switchRow: { flexDirection: "row", alignItems: "center", gap: spacing.md, paddingVertical: 3 },
  switchText: { flex: 1, gap: 1 },
  switchLabel: { color: colors.textPrimary, fontSize: typography.fontSize.base, fontWeight: "600" },
  switchHint: { color: colors.textMuted, fontSize: typography.fontSize.xs },
  divider: { height: 1, backgroundColor: colors.border, marginVertical: spacing.sm },
  buttons: { flexDirection: "row", flexWrap: "wrap", gap: spacing.sm },
  timeline: { gap: 0 },
  event: { flexDirection: "row", gap: spacing.sm },
  eventDot: {
    width: 7,
    height: 7,
    borderRadius: 4,
    backgroundColor: colors.accent,
    marginTop: 6
  },
  eventBody: {
    flex: 1,
    borderLeftWidth: 1,
    borderLeftColor: colors.border,
    paddingLeft: spacing.sm,
    paddingBottom: spacing.md,
    gap: 3
  },
  eventHead: { flexDirection: "row", justifyContent: "space-between", gap: spacing.sm },
  eventType: { color: colors.textPrimary, fontSize: typography.fontSize.sm, fontWeight: "700", flex: 1 },
  eventTime: { color: colors.textMuted, fontSize: typography.fontSize.xs },
  eventMeta: { flexDirection: "row", alignItems: "center", gap: 6, flexWrap: "wrap" },
  eventActor: { color: colors.textSecondary, fontSize: typography.fontSize.xs },
  eventPayload: { color: colors.textMuted, fontSize: typography.fontSize.xs, lineHeight: typography.lineHeight.tight },
  subhead: {
    color: colors.textSecondary,
    fontSize: typography.fontSize.xs,
    fontWeight: "800",
    letterSpacing: 0.8,
    marginTop: spacing.sm
  },
  alertRow: {
    borderLeftWidth: 2,
    borderLeftColor: colors.amber,
    paddingLeft: spacing.sm,
    gap: 2,
    marginBottom: spacing.sm
  },
  alertHead: { flexDirection: "row", alignItems: "center", gap: 4, flexWrap: "wrap" },
  alertSli: { color: colors.textPrimary, fontWeight: "700" },
  alertMessage: { color: colors.textSecondary, fontSize: typography.fontSize.sm, lineHeight: typography.lineHeight.normal },
  alertAction: { color: colors.textMuted, fontSize: typography.fontSize.xs, fontFamily: typography.fontFamily.mono },
  sliRow: {
    borderTopWidth: 1,
    borderTopColor: colors.border,
    paddingTop: 4,
    paddingBottom: 4,
    gap: 2
  },
  sliHead: { flexDirection: "row", alignItems: "center", gap: 6 },
  sliName: { color: colors.textPrimary, fontSize: typography.fontSize.sm, fontWeight: "600", flex: 1 },
  sliMeta: { color: colors.textMuted, fontSize: typography.fontSize.xs },
  gaps: { gap: 4 },
  gapText: { color: colors.textSecondary, fontSize: typography.fontSize.xs, lineHeight: typography.lineHeight.normal, fontFamily: typography.fontFamily.mono }
});
