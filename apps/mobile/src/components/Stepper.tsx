import { useI18n } from "../i18n";
import React from "react";
import { ScrollView, StyleSheet, Text, View } from "react-native";
import type { Status } from "../types";
import { spacing, typography, useThemedStyles, type ColorTokens } from "../theme";

const STEPS: Status[] = [
  "DETECTED",
  "ATTRIBUTING",
  "ATTRIBUTED",
  "PLANNING",
  "AWAITING_APPROVAL",
  "EXECUTING",
  "VERIFYING",
  "RESOLVED"
];

export function Stepper({ status }: { status: Status }) {
  const { t, te } = useI18n();
  const styles = useThemedStyles(createStyles);
  const currentIndex = STEPS.indexOf(status);
  const offPath = status === "NEEDS_REVIEW" || status === "ESCALATED";
  return (
    <View style={styles.wrapper}>
      <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerStyle={styles.row}>
        {STEPS.map((step, index) => {
          const current = step === status;
          const done = currentIndex >= 0 && index < currentIndex;
          return (
            <View key={step} style={styles.step}>
              <View
                style={[
                  styles.dot,
                  current && styles.dotCurrent,
                  done && styles.dotDone
                ]}
              >
                <Text style={[styles.dotText, (current || done) && styles.dotTextActive]}>
                  {done ? "✓" : String(index + 1)}
                </Text>
              </View>
              <Text
                style={[
                  styles.label,
                  current && styles.labelCurrent,
                  done && styles.labelDone
                ]}
              >
                {te("status", step)}
              </Text>
              {index < STEPS.length - 1 ? <View style={[styles.rail, done && styles.railDone]} /> : null}
            </View>
          );
        })}
      </ScrollView>
      {offPath ? (
        <View style={styles.offPath}>
          <Text style={styles.offPathText}>{t("step.offPath")}: {te("status", status)}</Text>
        </View>
      ) : null}
    </View>
  );
}

const createStyles = (colors: ColorTokens) =>
  StyleSheet.create({
  wrapper: { gap: spacing.xs },
  row: { gap: 0, paddingVertical: 2, paddingRight: spacing.sm },
  step: { flexDirection: "row", alignItems: "center", gap: 5 },
  dot: {
    width: 20,
    height: 20,
    borderRadius: 10,
    borderWidth: 1,
    borderColor: colors.borderStrong,
    backgroundColor: colors.backgroundElevated,
    alignItems: "center",
    justifyContent: "center"
  },
  dotCurrent: { borderColor: colors.accent, backgroundColor: colors.accentSoft },
  dotDone: { borderColor: colors.green, backgroundColor: colors.greenSoft },
  dotText: { color: colors.textMuted, fontSize: typography.fontSize.micro, fontWeight: "700" },
  dotTextActive: { color: colors.textPrimary },
  label: {
    color: colors.textMuted,
    fontSize: typography.fontSize.micro,
    fontWeight: "600",
    marginRight: 5
  },
  labelCurrent: { color: colors.accent, fontWeight: "800" },
  labelDone: { color: colors.green },
  rail: { width: 10, height: 1, backgroundColor: colors.border, marginRight: 5, marginTop: 1 },
  railDone: { backgroundColor: colors.green },
  offPath: {
    alignSelf: "flex-start",
    borderWidth: 1,
    borderColor: colors.red,
    backgroundColor: colors.redSoft,
    borderRadius: spacing.borderRadiusFull,
    paddingHorizontal: spacing.sm,
    paddingVertical: 3
  },
  offPathText: { color: colors.red, fontSize: typography.fontSize.xs, fontWeight: "700" }
});
