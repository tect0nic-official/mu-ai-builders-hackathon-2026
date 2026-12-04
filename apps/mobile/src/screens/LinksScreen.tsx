import React from "react";
import { Alert, Linking, Pressable, StyleSheet, Text, View } from "react-native";
import { ExternalLink, Link2, Server } from "lucide-react-native";
import { Badge, Card, Mono, ScreenScroll, ScreenTitle } from "../components/ui";
import { useI18n } from "../i18n";
import { useAppStore } from "../store/use-app-store";
import { spacing, typography, useThemeColors, useThemedStyles, type ColorTokens } from "../theme";
import { buildLinkGroups, deriveHosts } from "../utils/links";
import { GITHUB_REPO_URL } from "../utils/config";

export function LinksScreen() {
  const { t } = useI18n();
  const colors = useThemeColors();
  const styles = useThemedStyles(createStyles);
  const apiBaseUrl = useAppStore((state) => state.apiBaseUrl);
  const groups = buildLinkGroups(apiBaseUrl);
  const hosts = deriveHosts(apiBaseUrl);

  const open = async (url: string) => {
    try {
      await Linking.openURL(url);
    } catch {
      Alert.alert("Could not open link", url);
    }
  };

  return (
    <ScreenScroll>
      <ScreenTitle title={t("nav.links")} subtitle="Observability and platform entry points" right={<Badge tone="blue">derived</Badge>} />

      <Card title="Environment" right={<Server size={14} color={colors.textMuted} />}>
        <View style={styles.environment}>
          <Text style={styles.envLabel}>API base URL</Text>
          <Mono style={styles.envValue}>{apiBaseUrl}</Mono>
          <Text style={styles.envLabel}>Derived host</Text>
          <Mono style={styles.envValue}>
            {hosts.protocol}://{hosts.host}
          </Mono>
        </View>
        <Text style={styles.note}>
          Hosts come from the API base URL. Local stack ports: Grafana 3000, Prometheus 9090, Tempo 3200,
          API 8001/8002 behind nginx 8080, worker 8003.
        </Text>
        {hosts.host === "10.0.2.2" ? (
          <Text style={styles.warning}>
            10.0.2.2 is the Android emulator alias for the host machine. On a physical device, set the
            API base URL to the machine's LAN IP.
          </Text>
        ) : null}
      </Card>

      {groups.map((group) => (
        <Card key={group.title} title={group.title}>
          <View style={styles.linkList}>
            {group.links.map((item) => (
              <Pressable
                key={item.key}
                accessibilityRole="link"
                accessibilityLabel={`${item.label}: ${item.url}`}
                onPress={() => void open(item.url)}
                style={({ pressed }) => [styles.linkRow, pressed && styles.linkPressed]}
              >
                <View style={styles.linkIcon}>
                  {item.key === "api" ? <Server size={15} color={colors.accent} /> : <Link2 size={15} color={colors.accent} />}
                </View>
                <View style={styles.linkText}>
                  <Text style={styles.linkLabel}>{item.label}</Text>
                  <Text style={styles.linkDescription}>{item.description}</Text>
                  <Mono style={styles.linkUrl} numberOfLines={2}>
                    {item.url}
                  </Mono>
                </View>
                <ExternalLink size={15} color={colors.textMuted} />
              </Pressable>
            ))}
          </View>
        </Card>
      ))}

      <Card title="Repository">
        <Text style={styles.note}>
          Source, issues and CI run at {GITHUB_REPO_URL}. Links open in the system browser via
          Linking.openURL.
        </Text>
      </Card>
    </ScreenScroll>
  );
}

const createStyles = (colors: ColorTokens) =>
  StyleSheet.create({
  environment: { gap: 2 },
  envLabel: { color: colors.textMuted, fontSize: typography.fontSize.xs, fontWeight: "700", letterSpacing: 0.5 },
  envValue: { color: colors.textPrimary, fontSize: typography.fontSize.sm, marginBottom: 4 },
  note: { color: colors.textMuted, fontSize: typography.fontSize.xs, lineHeight: typography.lineHeight.normal },
  warning: {
    color: colors.amber,
    fontSize: typography.fontSize.xs,
    lineHeight: typography.lineHeight.normal,
    backgroundColor: colors.amberSoft,
    borderRadius: spacing.borderRadiusSm,
    padding: spacing.sm
  },
  linkList: { gap: spacing.sm },
  linkRow: {
    flexDirection: "row",
    alignItems: "center",
    gap: spacing.sm,
    borderWidth: 1,
    borderColor: colors.border,
    backgroundColor: colors.backgroundElevated,
    borderRadius: spacing.borderRadiusSm,
    padding: spacing.sm
  },
  linkPressed: { backgroundColor: colors.cardPressed, borderColor: colors.accent },
  linkIcon: {
    width: 28,
    height: 28,
    borderRadius: spacing.borderRadiusSm,
    backgroundColor: colors.accentSoft,
    alignItems: "center",
    justifyContent: "center"
  },
  linkText: { flex: 1, gap: 1 },
  linkLabel: { color: colors.textPrimary, fontSize: typography.fontSize.base, fontWeight: "700" },
  linkDescription: { color: colors.textSecondary, fontSize: typography.fontSize.xs },
  linkUrl: { color: colors.textMuted, fontSize: typography.fontSize.xs, marginTop: 2 }
});
