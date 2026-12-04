import { useI18n } from "../i18n";
import React, { useState } from "react";
import { StyleSheet, Text, View } from "react-native";
import { api, paths } from "../api/client";
import { useMutation } from "../api/hooks";
import type { Attribution, EvidenceLabel, Incident, Replayable } from "../types";
import { spacing, typography, useThemedStyles, type ColorTokens, type Tone } from "../theme";
import { fmtTime } from "../utils/format";
import { Badge, Button, Card, EmptyState, ErrorNotice, Field, InfoRow, Mono } from "./ui";

const LABEL_TONE: Record<EvidenceLabel, Tone> = {
  implemented: "green",
  measured: "blue",
  simulated: "amber",
  proposed: "gray"
};

type AttributionArg = { decision: "confirm" | "decline" | "correct"; reason: string; correction?: unknown };

export function AttributionCard({
  id,
  attribution,
  onChange
}: {
  id: string;
  attribution: Attribution | null;
  onChange: () => void;
}) {
  const { t, te } = useI18n();
  const styles = useThemedStyles(createStyles);
  const [reason, setReason] = useState("");
  const [correction, setCorrection] = useState("");
  const [correctionError, setCorrectionError] = useState<string | null>(null);
  const mutation = useMutation<AttributionArg, Replayable<Incident>>(
    (arg, key) => api.post<Incident>(paths.attribution(id), arg, key),
    () => onChange()
  );

  if (!attribution) {
    return (
      <Card title={t("sec.attribution")}>
        <EmptyState text={t("empty.attributionPipeline")} />
      </Card>
    );
  }

  const send = (decision: AttributionArg["decision"]) => {
    if (decision === "correct") {
      try {
        const parsed = JSON.parse(correction) as unknown;
        if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
          setCorrectionError(t("attr.corrObj"));
          return;
        }
        setCorrectionError(null);
        void mutation.run({ decision, reason, correction: parsed });
      } catch {
        setCorrectionError(t("attr.corrJson"));
      }
      return;
    }
    void mutation.run({ decision, reason });
  };

  return (
    <Card
      title={t("sec.attribution")}
      right={
        <View style={styles.badges}>
          <Badge tone={attribution.confidence === "high" ? "green" : attribution.confidence === "insufficient_evidence" ? "red" : "amber"}>
            {t("tpl.attrConfidence", { level: te("conf", attribution.confidence) })}
          </Badge>
          <Badge tone={attribution.status === "confirmed" ? "green" : attribution.status === "declined" ? "red" : "gray"}>
            {attribution.status}
          </Badge>
          <Badge tone="violet">{attribution.reasoning_adapter}</Badge>
        </View>
      }
    >
      {attribution.injection_flags.length > 0 ? (
        <View style={styles.injection}>
          <Text style={styles.injectionTitle}>PROMPT INJECTION SUSPECTED — IGNORED AS INSTRUCTIONS</Text>
          {attribution.injection_flags.map((flag, index) => (
            <View key={`${flag.source}-${index}`} style={styles.injectionRow}>
              <Mono style={styles.injectionSource}>{flag.source}</Mono>
              <Text style={styles.injectionExcerpt}>“{flag.excerpt}”</Text>
            </View>
          ))}
        </View>
      ) : null}

      <View style={styles.details}>
        <InfoRow label={t("attr.object")}>
          <Text style={styles.value}>
            {attribution.object_kind}/{attribution.object_name}
          </Text>
        </InfoRow>
        <InfoRow label={t("attr.field")}>
          <Text style={styles.value}>{attribution.field}</Text>
          <View style={styles.changeValues}>
            <Mono style={styles.oldValue}>{attribution.previous_value}</Mono>
            <Text style={styles.arrow}>→</Text>
            <Mono style={styles.newValue}>{attribution.current_value}</Mono>
          </View>
        </InfoRow>
        <InfoRow label={t("attr.change")}>
          <Mono>{attribution.change_event}</Mono>
          <Text style={styles.meta}>via {attribution.change_source}</Text>
        </InfoRow>
        <InfoRow label={t("attr.authorTime")}>
          <Text style={styles.value}>{attribution.author}</Text>
          <Text style={styles.meta}>{fmtTime(attribution.changed_at)}</Text>
        </InfoRow>
      </View>

      <Text style={styles.narrative}>{attribution.narrative}</Text>

      <Text style={styles.subhead}>{t("attr.evidence")}</Text>
      {attribution.evidence.length === 0 ? (
        <EmptyState text={t("empty.noEvidence")} />
      ) : (
        <View style={styles.evidenceList}>
          {attribution.evidence.map((item) => (
            <View key={item.id} style={styles.evidenceRow}>
              <View style={styles.evidenceHead}>
                <Badge tone={LABEL_TONE[item.label]}>{te("ev", item.label)}</Badge>
                <Badge tone="gray">{item.kind}</Badge>
                <Mono style={styles.evidenceRef} numberOfLines={1}>
                  {item.ref}
                </Mono>
              </View>
              <Text style={styles.evidenceSummary}>{item.summary}</Text>
            </View>
          ))}
        </View>
      )}

      {attribution.ruled_out.length > 0 ? (
        <View style={styles.ruledOut}>
          <Text style={styles.subhead}>Ruled out</Text>
          {attribution.ruled_out.map((item, index) => (
            <Text key={`${item.candidate}-${index}`} style={styles.ruledOutItem}>
              <Text style={styles.ruledOutCandidate}>{item.candidate}: </Text>
              {item.reason}
            </Text>
          ))}
        </View>
      ) : null}

      <View style={styles.form}>
        <Field
          label={t("attr.reasonRequired")}
          value={reason}
          onChangeText={setReason}
          placeholder={t("attr.reasonHint")}
        />
        <Field
          label={t("attr.correctionJson")}
          value={correction}
          onChangeText={setCorrection}
          placeholder='{"field":"x","current_value":"y"}'
          multiline
          mono
        />
        {correctionError ? <Text style={styles.localError}>{correctionError}</Text> : null}
        <View style={styles.buttons}>
          <Button label={t("btn.confirm")} variant="success" compact onPress={() => send("confirm")} disabled={!reason} pending={mutation.pending} />
          <Button label={t("btn.decline")} variant="danger" compact onPress={() => send("decline")} disabled={!reason} pending={mutation.pending} />
          <Button
            label={t("btn.correct")}
            variant="subtle"
            compact
            onPress={() => send("correct")}
            disabled={!reason || !correction}
            pending={mutation.pending}
          />
        </View>
        <ErrorNotice error={mutation.error} />
      </View>
    </Card>
  );
}

const createStyles = (colors: ColorTokens) =>
  StyleSheet.create({
  badges: { flexDirection: "row", gap: 4, flexWrap: "wrap", justifyContent: "flex-end", maxWidth: "62%" },
  injection: {
    borderWidth: 1,
    borderColor: colors.red,
    backgroundColor: colors.redSoft,
    borderRadius: spacing.borderRadiusSm,
    padding: spacing.sm,
    gap: 4
  },
  injectionTitle: { color: colors.red, fontSize: typography.fontSize.xs, fontWeight: "800", letterSpacing: 0.4 },
  injectionRow: { gap: 1 },
  injectionSource: { color: colors.red, fontWeight: "700" },
  injectionExcerpt: { color: colors.textPrimary, fontSize: typography.fontSize.sm, lineHeight: typography.lineHeight.normal },
  details: { gap: 4 },
  value: { color: colors.textPrimary, fontSize: typography.fontSize.sm, lineHeight: typography.lineHeight.normal },
  changeValues: { flexDirection: "row", alignItems: "center", gap: 6, flexWrap: "wrap", marginTop: 2 },
  oldValue: { color: colors.red, textDecorationLine: "line-through" },
  newValue: { color: colors.green },
  arrow: { color: colors.textMuted, fontSize: typography.fontSize.sm },
  meta: { color: colors.textMuted, fontSize: typography.fontSize.xs },
  narrative: { color: colors.textPrimary, fontSize: typography.fontSize.sm, lineHeight: typography.lineHeight.relaxed, marginTop: 2 },
  subhead: {
    color: colors.textSecondary,
    fontSize: typography.fontSize.xs,
    fontWeight: "800",
    letterSpacing: 0.8,
    marginTop: spacing.sm
  },
  evidenceList: { gap: spacing.sm },
  evidenceRow: {
    borderLeftWidth: 2,
    borderLeftColor: colors.borderStrong,
    paddingLeft: spacing.sm,
    gap: 3
  },
  evidenceHead: { flexDirection: "row", alignItems: "center", gap: 4, flexWrap: "wrap" },
  evidenceRef: { flexShrink: 1 },
  evidenceSummary: { color: colors.textSecondary, fontSize: typography.fontSize.sm, lineHeight: typography.lineHeight.normal },
  ruledOut: { gap: 3 },
  ruledOutItem: { color: colors.textSecondary, fontSize: typography.fontSize.sm, lineHeight: typography.lineHeight.normal },
  ruledOutCandidate: { color: colors.textPrimary, fontWeight: "700" },
  form: { borderTopWidth: 1, borderTopColor: colors.border, paddingTop: spacing.sm, gap: spacing.sm, marginTop: spacing.sm },
  buttons: { flexDirection: "row", gap: spacing.sm, flexWrap: "wrap" },
  localError: { color: colors.red, fontSize: typography.fontSize.sm }
});
