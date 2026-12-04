import { useI18n } from "../i18n";
import React from "react";
import { StyleSheet, Text, View } from "react-native";
import type { Indicator } from "../types";
import { spacing, typography, useThemedStyles, type ColorTokens } from "../theme";
import { num, pct, fmtTime } from "../utils/format";
import { Badge, Card, EmptyState, InfoRow, Mono } from "./ui";

function MetricTile({
  label,
  requests,
  errors,
  rate,
  emphasis = false
}: {
  label: string;
  requests: number;
  errors: number;
  rate: number;
  emphasis?: boolean;
}) {
  const styles = useThemedStyles(createStyles);
  return (
    <View style={[styles.tile, emphasis && styles.tileEmphasis]}>
      <Text style={styles.tileLabel}>{label}</Text>
      <Text style={[styles.tileRate, emphasis && styles.tileRateEmphasis]}>{pct(rate)}</Text>
      <Text style={styles.tileMeta}>
        {requests} req · {errors} err
      </Text>
    </View>
  );
}

export function IndicatorPanel({ indicator }: { indicator: Indicator }) {
  const { t } = useI18n();
  const styles = useThemedStyles(createStyles);
  return (
    <Card
      title={`${t("sec.indicator")} · ${indicator.service}`}
      right={<Text style={styles.measured}>{t("ind.measured")} {fmtTime(indicator.measured_at)}</Text>}
    >
      <View style={styles.metaGrid}>
        <InfoRow label={t("ind.window")}>
          <Text style={styles.value}>
            {fmtTime(indicator.window_start)} — {fmtTime(indicator.window_end)}
          </Text>
        </InfoRow>
        <InfoRow label={t("ind.objective")}>
          <Text style={styles.value}>{pct(indicator.objective, 3)}</Text>
        </InfoRow>
        <InfoRow label={t("ind.burnRate")}>
          <View style={styles.inline}>
            <Text style={[styles.burn, indicator.burn_rate >= 1 && styles.burnHot]}>{num(indicator.burn_rate)}x</Text>
            <Badge tone={indicator.burn_rate >= 14.4 ? "red" : indicator.burn_rate >= 1 ? "amber" : "green"}>
              {indicator.burn_rate >= 14.4 ? t("ind.critical") : indicator.burn_rate >= 1 ? t("ind.burning") : t("ind.within")}
            </Badge>
          </View>
        </InfoRow>
        <InfoRow label={t("ind.budgetUsed")}>
          <Text style={styles.value}>{pct(indicator.budget_consumed_fraction, 1)}</Text>
        </InfoRow>
      </View>

      <Text style={styles.subhead}>{t("ind.rawVsUser")}</Text>
      <View style={styles.tiles}>
        <MetricTile
          label={t("ind.rawTile")}
          requests={indicator.raw_requests}
          errors={indicator.raw_errors}
          rate={indicator.raw_error_rate}
        />
        <MetricTile
          label={t("ind.userTile")}
          requests={indicator.user_visible.requests}
          errors={indicator.user_visible.errors}
          rate={indicator.user_visible.error_rate}
          emphasis
        />
      </View>
      <Text style={styles.note}>{t("ind.userNote")}</Text>

      <Text style={styles.subhead}>{t("ind.exclusions")}</Text>
      {indicator.exclusions.length === 0 ? (
        <EmptyState text={t("ind.noExclusions")} />
      ) : (
        <View style={styles.table}>
          <View style={styles.tableHead}>
            <Text style={[styles.th, styles.ruleCol]}>{t("col.rule")}</Text>
            <Text style={styles.th}>{t("col.enabled")}</Text>
            <Text style={styles.thNum}>{t("col.removed")}</Text>
            <Text style={styles.thNum}>{t("col.withoutRule")}</Text>
          </View>
          {indicator.exclusions.map((rule) => (
            <View key={rule.id} style={styles.tableRow}>
              <Mono style={styles.ruleCol}>{rule.id}</Mono>
              <Badge tone={rule.enabled ? "green" : "gray"}>{rule.enabled ? t("common.yes") : t("common.no")}</Badge>
              <Text style={styles.tdNum}>{rule.removed}</Text>
              <Text style={styles.tdNum}>{pct(rule.error_rate_without_rule)}</Text>
            </View>
          ))}
        </View>
      )}

      <Text style={styles.subhead}>{t("ind.ladder")}</Text>
      {indicator.ladder.length === 0 ? (
        <EmptyState text={t("ind.noLadder")} />
      ) : (
        <View style={styles.ladder}>
          {indicator.ladder.map((tier) => {
            const state = tier.insufficient_data ? t("ind.insufficient") : tier.firing ? t("ind.firing") : t("ind.ok");
            const tone = tier.insufficient_data ? "gray" : tier.firing ? "red" : "green";
            return (
              <View key={tier.tier} style={[styles.ladderRow, tier.firing && styles.ladderRowFiring]}>
                <View style={styles.ladderHead}>
                  <Mono style={styles.ladderTier}>T{tier.tier}</Mono>
                  <Text style={styles.ladderFactor}>{tier.factor}x</Text>
                  <Badge tone={tone}>{state}</Badge>
                </View>
                <View style={styles.ladderWindows}>
                  <Text style={styles.ladderWindow}>
                    {t("ind.longWin")} {tier.long} · {tier.long_burn == null ? "n/a" : `${num(tier.long_burn)}x`}
                  </Text>
                  <Text style={styles.ladderWindow}>
                    {t("ind.shortWin")} {tier.short} · {tier.short_burn == null ? "n/a" : `${num(tier.short_burn)}x`}
                  </Text>
                </View>
              </View>
            );
          })}
        </View>
      )}
    </Card>
  );
}

const createStyles = (colors: ColorTokens) =>
  StyleSheet.create({
  measured: { color: colors.textMuted, fontSize: typography.fontSize.xs },
  metaGrid: { gap: 3 },
  value: { color: colors.textPrimary, fontSize: typography.fontSize.sm, lineHeight: typography.lineHeight.normal },
  inline: { flexDirection: "row", alignItems: "center", gap: spacing.sm, flexWrap: "wrap" },
  burn: { color: colors.green, fontSize: typography.fontSize.lg, fontWeight: "800" },
  burnHot: { color: colors.red },
  subhead: {
    color: colors.textSecondary,
    fontSize: typography.fontSize.xs,
    fontWeight: "800",
    letterSpacing: 0.8,
    marginTop: spacing.sm
  },
  tiles: { flexDirection: "row", gap: spacing.sm },
  tile: {
    flex: 1,
    backgroundColor: colors.backgroundElevated,
    borderWidth: 1,
    borderColor: colors.border,
    borderRadius: spacing.borderRadiusSm,
    padding: spacing.sm,
    gap: 2
  },
  tileEmphasis: { borderColor: colors.accent, backgroundColor: colors.accentSoft },
  tileLabel: { color: colors.textMuted, fontSize: typography.fontSize.micro, fontWeight: "700", letterSpacing: 0.5 },
  tileRate: { color: colors.textPrimary, fontSize: typography.fontSize.xl, fontWeight: "800" },
  tileRateEmphasis: { color: colors.accent },
  tileMeta: { color: colors.textSecondary, fontSize: typography.fontSize.xs },
  note: { color: colors.textMuted, fontSize: typography.fontSize.xs, lineHeight: typography.lineHeight.tight },
  table: { gap: 4 },
  tableHead: { flexDirection: "row", alignItems: "center", gap: 5 },
  tableRow: { flexDirection: "row", alignItems: "center", gap: 5, paddingVertical: 4, borderTopWidth: 1, borderTopColor: colors.border },
  th: { color: colors.textMuted, fontSize: typography.fontSize.micro, fontWeight: "700", flex: 1 },
  thNum: { color: colors.textMuted, fontSize: typography.fontSize.micro, fontWeight: "700", width: 68, textAlign: "right" },
  tdNum: { color: colors.textPrimary, fontSize: typography.fontSize.sm, width: 68, textAlign: "right" },
  ruleCol: { flex: 1.5 },
  ladder: { gap: spacing.sm },
  ladderRow: {
    borderWidth: 1,
    borderColor: colors.border,
    borderRadius: spacing.borderRadiusSm,
    padding: spacing.sm,
    gap: 4,
    backgroundColor: colors.backgroundElevated
  },
  ladderRowFiring: { borderColor: colors.red, backgroundColor: colors.redSoft },
  ladderHead: { flexDirection: "row", alignItems: "center", gap: spacing.sm },
  ladderTier: { color: colors.textPrimary, fontWeight: "700" },
  ladderFactor: { color: colors.textPrimary, fontSize: typography.fontSize.base, fontWeight: "800", flex: 1 },
  ladderWindows: { flexDirection: "row", flexWrap: "wrap", gap: spacing.md },
  ladderWindow: { color: colors.textSecondary, fontSize: typography.fontSize.xs, fontFamily: typography.fontFamily.mono }
});
