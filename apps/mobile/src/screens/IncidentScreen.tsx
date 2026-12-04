import React, { useState } from "react";
import { StyleSheet, Text, View } from "react-native";
import { api } from "../api/client";
import { usePoll } from "../api/hooks";
import { AttributionCard } from "../components/AttributionCard";
import { HistoryTimeline, BlastCard, SLOEvalPanel, VerificationCard } from "../components/LifecyclePanels";
import { IndicatorPanel } from "../components/IndicatorPanel";
import { PlansPanel } from "../components/PlansPanel";
import { Stepper } from "../components/Stepper";
import {
  Badge,
  Banner,
  Card,
  EmptyState,
  ErrorNotice,
  Mono,
  ScreenScroll
} from "../components/ui";
import { useI18n } from "../i18n";
import { useAppStore } from "../store/use-app-store";
import { spacing, typography, useThemedStyles, type ColorTokens } from "../theme";
import { fmtTime, hostLabel, sevTone, statusTone } from "../utils/format";
import { POLL_INTERVAL_MS } from "../utils/config";

export function IncidentScreen({ id }: { id: string }) {
  const { t } = useI18n();
  const styles = useThemedStyles(createStyles);
  const apiBaseUrl = useAppStore((state) => state.apiBaseUrl);
  const incident = usePoll(() => api.incident(id), POLL_INTERVAL_MS);
  const history = usePoll(() => api.history(id), POLL_INTERVAL_MS);
  const [refreshing, setRefreshing] = useState(false);

  const refreshAll = async () => {
    setRefreshing(true);
    try {
      await Promise.all([incident.refresh(), history.refresh()]);
    } finally {
      setRefreshing(false);
    }
  };

  const data = incident.data;

  return (
    <ScreenScroll refreshing={refreshing} onRefresh={() => void refreshAll()}>
      {incident.error ? (
        <Banner tone="amber" title={t("tpl.degraded")}>
          {`${incident.error.body.message} at ${hostLabel(apiBaseUrl)}. ${data ? "Showing last known data." : "No cached incident yet."}`}
        </Banner>
      ) : null}

      {!data ? (
        <Card title={t("sec.incidents")}>
          {incident.loaded ? <ErrorNotice error={incident.error} /> : <EmptyState text="Loading incident…" />}
          {incident.loaded && !incident.error ? <EmptyState text="Incident not found." /> : null}
        </Card>
      ) : (
        <>
          <Card>
            <View style={styles.headerTop}>
              <View style={styles.headerTitleBlock}>
                <Text style={styles.summary}>{data.summary}</Text>
                <Text style={styles.service}>{data.service}</Text>
              </View>
              <Badge tone={statusTone(data.status)}>{data.status}</Badge>
            </View>
            <View style={styles.badges}>
              <Badge tone={sevTone(data.severity)}>{data.severity}</Badge>
              <Badge tone={data.autonomy === "L0" ? "red" : "gray"}>autonomy {data.autonomy}</Badge>
              <Badge tone={data.processing_state === "failed" ? "red" : data.processing_state === "processing" ? "amber" : "gray"}>
                {data.processing_state}
              </Badge>
            </View>
            <View style={styles.identity}>
              <Mono style={styles.identityId}>{data.id}</Mono>
              <Text style={styles.identityMeta}>scenario {data.scenario}</Text>
              <Text style={styles.identityMeta}>created {fmtTime(data.created_at)}</Text>
            </View>
            <Stepper status={data.status} />
          </Card>

          <IndicatorPanel indicator={data.indicator} />
          <AttributionCard id={id} attribution={data.attribution} onChange={() => void refreshAll()} />
          <PlansPanel id={id} plans={data.plans} onChange={() => void refreshAll()} />
          <VerificationCard id={id} incident={data} onChange={() => void refreshAll()} />
          <BlastCard blast={data.blast_radius} />
          {data.slo_eval ? <SLOEvalPanel evaluation={data.slo_eval} /> : null}
          <HistoryTimeline events={history.data ?? []} />
        </>
      )}
    </ScreenScroll>
  );
}

const createStyles = (colors: ColorTokens) =>
  StyleSheet.create({
  headerTop: { flexDirection: "row", alignItems: "flex-start", justifyContent: "space-between", gap: spacing.sm },
  headerTitleBlock: { flex: 1, gap: 2 },
  summary: { color: colors.textPrimary, fontSize: typography.fontSize.lg, fontWeight: "800", lineHeight: typography.lineHeight.relaxed },
  service: { color: colors.textSecondary, fontSize: typography.fontSize.sm },
  badges: { flexDirection: "row", flexWrap: "wrap", gap: 4 },
  identity: { flexDirection: "row", flexWrap: "wrap", gap: spacing.sm, alignItems: "center" },
  identityId: { color: colors.textMuted, fontSize: typography.fontSize.xs },
  identityMeta: { color: colors.textMuted, fontSize: typography.fontSize.xs }
});
