import React, { type ReactNode } from "react";
import {
  ActivityIndicator,
  Pressable,
  RefreshControl,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  View,
  type KeyboardTypeOptions,
  type StyleProp,
  type TextStyle,
  type ViewStyle
} from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import { ApiError, remedy } from "../api/client";
import { colors, spacing, typography, type Tone } from "../theme";
import { fmtTime } from "../utils/format";

const TONE_STYLES: Record<Tone, { background: string; border: string; text: string }> = {
  red: { background: colors.redSoft, border: colors.red, text: colors.red },
  amber: { background: colors.amberSoft, border: colors.amber, text: colors.amber },
  green: { background: colors.greenSoft, border: colors.green, text: colors.green },
  blue: { background: colors.accentSoft, border: colors.accent, text: colors.accent },
  violet: { background: colors.violetSoft, border: colors.violet, text: colors.violet },
  gray: { background: colors.graySoft, border: colors.gray, text: colors.gray }
};

export function Badge({ tone = "gray", children }: { tone?: Tone; children: ReactNode }) {
  const palette = TONE_STYLES[tone];
  return (
    <View style={[styles.badge, { backgroundColor: palette.background, borderColor: palette.border }]}>
      <Text style={[styles.badgeText, { color: palette.text }]}>{children}</Text>
    </View>
  );
}

export function Mono({ children, style, numberOfLines }: { children: ReactNode; style?: StyleProp<TextStyle>; numberOfLines?: number }) {
  return (
    <Text style={[styles.mono, style]} numberOfLines={numberOfLines}>
      {children}
    </Text>
  );
}

export function Card({
  title,
  right,
  children,
  style
}: {
  title?: string;
  right?: ReactNode;
  children: ReactNode;
  style?: StyleProp<ViewStyle>;
}) {
  return (
    <View style={[styles.card, style]}>
      {(title || right) && (
        <View style={styles.cardHeader}>
          {title ? <Text style={styles.cardTitle}>{title.toUpperCase()}</Text> : <View />}
          {right}
        </View>
      )}
      {children}
    </View>
  );
}

type ButtonVariant = "primary" | "danger" | "success" | "warning" | "subtle" | "ghost";

const BUTTON_BG: Record<ButtonVariant, string> = {
  primary: colors.accentStrong,
  danger: "#B91C1C",
  success: "#047857",
  warning: "#B45309",
  subtle: colors.cardAlt,
  ghost: "transparent"
};

const BUTTON_BORDER: Record<ButtonVariant, string> = {
  primary: colors.accent,
  danger: colors.red,
  success: colors.green,
  warning: colors.amber,
  subtle: colors.borderStrong,
  ghost: colors.border
};

const BUTTON_TEXT: Record<ButtonVariant, string> = {
  primary: colors.white,
  danger: colors.white,
  success: colors.white,
  warning: colors.white,
  subtle: colors.textPrimary,
  ghost: colors.textSecondary
};

export function Button({
  label,
  onPress,
  pending = false,
  disabled = false,
  variant = "subtle",
  compact = false,
  style
}: {
  label: string;
  onPress: () => void;
  pending?: boolean;
  disabled?: boolean;
  variant?: ButtonVariant;
  compact?: boolean;
  style?: StyleProp<ViewStyle>;
}) {
  const blocked = disabled || pending;
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityState={{ disabled: blocked, busy: pending }}
      disabled={blocked}
      onPress={onPress}
      style={({ pressed }) => [
        styles.button,
        compact && styles.buttonCompact,
        {
          backgroundColor: BUTTON_BG[variant],
          borderColor: BUTTON_BORDER[variant],
          opacity: blocked ? 0.42 : pressed ? 0.78 : 1
        },
        style
      ]}
    >
      {pending ? (
        <ActivityIndicator size="small" color={BUTTON_TEXT[variant]} />
      ) : (
        <Text style={[styles.buttonText, compact && styles.buttonTextCompact, { color: BUTTON_TEXT[variant] }]}>{label}</Text>
      )}
    </Pressable>
  );
}

export function Field({
  label,
  value,
  onChangeText,
  placeholder,
  multiline = false,
  keyboardType,
  autoCapitalize = "none",
  mono = false,
  hint
}: {
  label?: string;
  value: string;
  onChangeText: (value: string) => void;
  placeholder?: string;
  multiline?: boolean;
  keyboardType?: KeyboardTypeOptions;
  autoCapitalize?: "none" | "sentences" | "words" | "characters";
  mono?: boolean;
  hint?: string;
}) {
  return (
    <View style={styles.field}>
      {label ? <Text style={styles.fieldLabel}>{label}</Text> : null}
      <TextInput
        value={value}
        onChangeText={onChangeText}
        placeholder={placeholder}
        placeholderTextColor={colors.textMuted}
        multiline={multiline}
        keyboardType={keyboardType}
        autoCapitalize={autoCapitalize}
        autoCorrect={false}
        style={[styles.input, multiline && styles.inputMultiline, mono && styles.inputMono]}
      />
      {hint ? <Text style={styles.fieldHint}>{hint}</Text> : null}
    </View>
  );
}

export function InfoRow({ label, children }: { label: string; children: ReactNode }) {
  return (
    <View style={styles.infoRow}>
      <Text style={styles.infoLabel}>{label}</Text>
      <View style={styles.infoValue}>{typeof children === "string" ? <Text style={styles.infoText}>{children}</Text> : children}</View>
    </View>
  );
}

const ERROR_KIND: Record<string, { tone: Tone; label: string }> = {
  APPROVAL_MISSING: { tone: "amber", label: "Approval required" },
  INVALID_TRANSITION: { tone: "violet", label: "Invalid transition" },
  RECENT_HUMAN_CHANGE: { tone: "blue", label: "Recent human change" },
  VERIFICATION_MISSING: { tone: "red", label: "Verification missing" },
  IDEMPOTENCY_MISMATCH: { tone: "amber", label: "Idempotency mismatch" },
  FORBIDDEN: { tone: "violet", label: "Role not allowed" },
  DEPENDENCY_UNAVAILABLE: { tone: "red", label: "Dependency unavailable" },
  VALIDATION_FAILED: { tone: "amber", label: "Validation failed" },
  NOT_FOUND: { tone: "gray", label: "Not found" },
  UNREACHABLE: { tone: "red", label: "API unreachable" }
};

export function ErrorNotice({ error }: { error: ApiError | null }) {
  if (!error) return null;
  const kind = ERROR_KIND[error.code] ?? { tone: "red" as Tone, label: "Request failed" };
  const palette = TONE_STYLES[kind.tone];
  const detail = remedy(error);
  return (
    <View
      accessibilityRole="alert"
      style={[styles.errorBox, { backgroundColor: palette.background, borderColor: palette.border }]}
    >
      <View style={styles.errorHeader}>
        <Badge tone={kind.tone}>{error.code}</Badge>
        <Text style={[styles.errorKind, { color: palette.text }]}>{kind.label}</Text>
        {error.status ? <Text style={styles.errorStatus}>HTTP {error.status}</Text> : null}
      </View>
      <Text style={styles.errorMessage}>{error.body.message}</Text>
      {detail ? (
        <Text style={styles.errorRemedy}>
          <Text style={styles.errorRemedyLabel}>Remedy: </Text>
          {detail}
        </Text>
      ) : null}
      {error.body.current_status ? (
        <Text style={styles.errorMeta}>current status: {error.body.current_status}</Text>
      ) : null}
      {error.body.required_role ? (
        <Text style={styles.errorMeta}>required role: {error.body.required_role}</Text>
      ) : null}
      {error.body.human ? (
        <Text style={styles.errorMeta}>
          changed by {error.body.human}
          {error.body.changed_at ? ` at ${fmtTime(error.body.changed_at)}` : ""}
        </Text>
      ) : null}
      {error.body.manual_review ? <Text style={styles.errorMeta}>Manual review required.</Text> : null}
      {error.body.fields ? (
        <Text style={styles.errorMeta}>{JSON.stringify(error.body.fields)}</Text>
      ) : null}
    </View>
  );
}

export function Banner({
  tone,
  title,
  children
}: {
  tone: Tone;
  title: string;
  children: ReactNode;
}) {
  const palette = TONE_STYLES[tone];
  return (
    <View style={[styles.banner, { backgroundColor: palette.background, borderColor: palette.border }]}>
      <View style={[styles.bannerRail, { backgroundColor: palette.border }]} />
      <View style={styles.bannerContent}>
        <Text style={[styles.bannerTitle, { color: palette.text }]}>{title}</Text>
        {typeof children === "string" ? <Text style={styles.bannerText}>{children}</Text> : children}
      </View>
    </View>
  );
}

export function ScreenScroll({
  children,
  refreshing,
  onRefresh
}: {
  children: ReactNode;
  refreshing?: boolean;
  onRefresh?: () => void;
}) {
  const insets = useSafeAreaInsets();
  return (
    <ScrollView
      style={styles.scroll}
      contentContainerStyle={[styles.scrollContent, { paddingBottom: spacing.xxl + insets.bottom }]}
      keyboardShouldPersistTaps="handled"
      automaticallyAdjustKeyboardInsets
      refreshControl={
        onRefresh ? (
          <RefreshControl
            refreshing={Boolean(refreshing)}
            onRefresh={onRefresh}
            tintColor={colors.accent}
            colors={[colors.accent]}
            progressBackgroundColor={colors.card}
          />
        ) : undefined
      }
    >
      {children}
    </ScrollView>
  );
}

export function EmptyState({ text }: { text: string }) {
  return <Text style={styles.empty}>{text}</Text>;
}

export function ScreenTitle({ title, subtitle, right }: { title: string; subtitle: string; right?: ReactNode }) {
  return (
    <View style={styles.screenTitleRow}>
      <View style={styles.screenTitleText}>
        <Text style={styles.screenTitle}>{title}</Text>
        <Text style={styles.screenSubtitle}>{subtitle}</Text>
      </View>
      {right}
    </View>
  );
}

const styles = StyleSheet.create({
  scroll: { flex: 1 },
  scrollContent: {
    padding: spacing.screenGutter,
    paddingBottom: spacing.xxl,
    gap: spacing.md
  },
  card: {
    backgroundColor: colors.card,
    borderColor: colors.border,
    borderWidth: StyleSheet.hairlineWidth * 2,
    borderRadius: spacing.borderRadiusMd,
    padding: spacing.md,
    gap: spacing.sm
  },
  cardHeader: {
    flexDirection: "row",
    alignItems: "center",
    justifyContent: "space-between",
    gap: spacing.sm,
    minHeight: 20
  },
  cardTitle: {
    color: colors.textSecondary,
    fontSize: typography.fontSize.xs,
    fontWeight: "700",
    letterSpacing: 1.1
  },
  badge: {
    borderWidth: StyleSheet.hairlineWidth * 2,
    borderRadius: spacing.borderRadiusFull,
    paddingHorizontal: 7,
    paddingVertical: 2,
    alignSelf: "flex-start"
  },
  badgeText: {
    fontSize: typography.fontSize.xs,
    fontWeight: "700",
    letterSpacing: 0.2
  },
  mono: {
    fontFamily: typography.fontFamily.mono,
    fontSize: typography.fontSize.sm,
    color: colors.textSecondary
  },
  button: {
    minHeight: 40,
    borderWidth: 1,
    borderRadius: spacing.borderRadiusSm,
    paddingHorizontal: spacing.md,
    paddingVertical: spacing.sm,
    alignItems: "center",
    justifyContent: "center"
  },
  buttonCompact: {
    minHeight: 32,
    paddingHorizontal: spacing.sm,
    paddingVertical: 5
  },
  buttonText: {
    fontSize: typography.fontSize.base,
    fontWeight: "700"
  },
  buttonTextCompact: {
    fontSize: typography.fontSize.xs
  },
  field: { gap: 5 },
  fieldLabel: {
    color: colors.textSecondary,
    fontSize: typography.fontSize.xs,
    fontWeight: "700",
    letterSpacing: 0.8
  },
  input: {
    backgroundColor: colors.backgroundElevated,
    borderColor: colors.borderStrong,
    borderWidth: 1,
    borderRadius: spacing.borderRadiusSm,
    color: colors.textPrimary,
    fontSize: typography.fontSize.base,
    paddingHorizontal: spacing.sm + 2,
    paddingVertical: 9,
    minHeight: 40
  },
  inputMultiline: { minHeight: 70, textAlignVertical: "top" },
  inputMono: { fontFamily: typography.fontFamily.mono, fontSize: typography.fontSize.sm },
  fieldHint: { color: colors.textMuted, fontSize: typography.fontSize.xs, lineHeight: typography.lineHeight.tight },
  infoRow: { flexDirection: "row", gap: spacing.sm, alignItems: "flex-start" },
  infoLabel: {
    width: 96,
    color: colors.textMuted,
    fontSize: typography.fontSize.sm,
    lineHeight: typography.lineHeight.normal
  },
  infoValue: { flex: 1 },
  infoText: {
    color: colors.textPrimary,
    fontSize: typography.fontSize.sm,
    lineHeight: typography.lineHeight.normal
  },
  errorBox: {
    borderWidth: 1,
    borderRadius: spacing.borderRadiusSm,
    padding: spacing.sm,
    gap: 5,
    marginTop: spacing.sm
  },
  errorHeader: { flexDirection: "row", alignItems: "center", gap: spacing.sm, flexWrap: "wrap" },
  errorKind: { fontSize: typography.fontSize.sm, fontWeight: "700" },
  errorStatus: { color: colors.textMuted, fontSize: typography.fontSize.xs },
  errorMessage: { color: colors.textPrimary, fontSize: typography.fontSize.base, fontWeight: "600" },
  errorRemedy: { color: colors.textSecondary, fontSize: typography.fontSize.sm, lineHeight: typography.lineHeight.normal },
  errorRemedyLabel: { color: colors.textPrimary, fontWeight: "700" },
  errorMeta: { color: colors.textMuted, fontSize: typography.fontSize.xs, lineHeight: typography.lineHeight.tight },
  banner: {
    flexDirection: "row",
    borderWidth: 1,
    borderRadius: spacing.borderRadiusMd,
    overflow: "hidden"
  },
  bannerRail: { width: 4 },
  bannerContent: { flex: 1, padding: spacing.sm, gap: 3 },
  bannerTitle: { fontSize: typography.fontSize.sm, fontWeight: "800", letterSpacing: 0.6 },
  bannerText: {
    color: colors.textSecondary,
    fontSize: typography.fontSize.sm,
    lineHeight: typography.lineHeight.normal
  },
  empty: {
    color: colors.textMuted,
    fontSize: typography.fontSize.sm,
    paddingVertical: spacing.sm
  },
  screenTitleRow: { flexDirection: "row", alignItems: "flex-end", justifyContent: "space-between", gap: spacing.sm },
  screenTitleText: { flex: 1 },
  screenTitle: {
    color: colors.textPrimary,
    fontSize: typography.fontSize.xxl,
    fontWeight: "800",
    letterSpacing: -0.4
  },
  screenSubtitle: { color: colors.textMuted, fontSize: typography.fontSize.sm, marginTop: 2 }
});
