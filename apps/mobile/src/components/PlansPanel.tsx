import { useI18n } from "../i18n";
import React, { useEffect, useState } from "react";
import { StyleSheet, Text, View } from "react-native";
import { api, paths } from "../api/client";
import { useMutation } from "../api/hooks";
import type { Action, Incident, Plan, Replayable } from "../types";
import { spacing, typography, useThemedStyles, type ColorTokens, type Tone } from "../theme";
import { actionStateTone, blastTone } from "../utils/format";
import { Badge, Button, Card, EmptyState, ErrorNotice, Field, Mono } from "./ui";

type ApprovalDecision = "approve" | "reject" | "edit" | "escalate";
type ApprovalArg = { decision: ApprovalDecision; reason: string; edits?: unknown };

function planTone(status: string): Tone {
  if (status === "executed") return "green";
  if (status === "rejected" || status === "escalated") return "red";
  if (status === "awaiting_approval") return "amber";
  if (status === "approved") return "blue";
  return "gray";
}

function ActionCard({
  id,
  plan,
  action,
  onChange
}: {
  id: string;
  plan: Plan;
  action: Action;
  onChange: () => void;
}) {
  const { t, te } = useI18n();
  const styles = useThemedStyles(createStyles);
  const [reason, setReason] = useState("");
  const [edits, setEdits] = useState("");
  const [editsError, setEditsError] = useState<string | null>(null);

  const approval = useMutation<ApprovalArg, Replayable<Incident>>(
    (arg, key) =>
      api.post<Incident>(
        paths.approvals(id),
        { plan_id: plan.id, action_id: action.id, ...arg },
        key
      ),
    () => onChange()
  );

  const execution = useMutation<null, Replayable<Incident>>(
    (_arg, key) =>
      api.post<Incident>(
        paths.actions(id),
        { plan_id: plan.id, action_id: action.id, idempotency_key: key },
        key
      ),
    () => onChange()
  );

  const decide = (decision: ApprovalDecision) => {
    if (decision === "edit") {
      try {
        const parsed = JSON.parse(edits) as unknown;
        if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
          setEditsError(t("plan.editsObj"));
          return;
        }
        setEditsError(null);
        void approval.run({ decision, reason, edits: parsed });
      } catch {
        setEditsError(t("plan.editsValid"));
      }
      return;
    }
    void approval.run({ decision, reason });
  };

  const terminal = action.state === "executed" || action.state === "refused" || action.state === "queued";
  const busy = approval.pending || execution.pending;

  return (
    <View style={styles.actionCard}>
      <View style={styles.actionHead}>
        <Mono style={styles.actionKind}>{action.kind}</Mono>
        <Badge tone={actionStateTone(action.state)}>{te("act", action.state)}</Badge>
      </View>
      <Text style={styles.target}>{action.target}</Text>

      <View style={styles.badges}>
        <Badge tone={action.idempotent ? "green" : "amber"}>{action.idempotent ? "idempotent" : "non-idempotent"}</Badge>
        <Badge tone={action.reversible ? "green" : "red"}>{action.reversible ? "reversible" : "irreversible"}</Badge>
        <Badge tone={action.requires_approval ? "amber" : "gray"}>
          {action.requires_approval ? "needs approval" : "no approval"}
        </Badge>
        <Badge tone={blastTone(action.blast_radius)}>blast {action.blast_radius}</Badge>
      </View>

      {action.refusal ? (
        <View style={styles.refusal}>
          <Text style={styles.refusalText}>
            {t("tpl.guardBlocked", { guard: action.refusal.guard, reason: action.refusal.reason })}
          </Text>
        </View>
      ) : null}

      {execution.replayed ? (
        <View style={styles.replayed}>
          <Badge tone="violet">{t("plan.replayed")}</Badge>
          <Text style={styles.replayedText}>{t("plan.replayNote")}</Text>
        </View>
      ) : null}

      <Field
        label={t("plan.reason")}
        value={reason}
        onChangeText={setReason}
        placeholder={t("plan.reasonHint")}
      />
      <Field
        label={t("plan.editsJson")}
        value={edits}
        onChangeText={setEdits}
        placeholder='{"target":"..."}'
        multiline
        mono
      />
      {editsError ? <Text style={styles.localError}>{editsError}</Text> : null}

      <View style={styles.buttons}>
        <Button label={t("btn.approve")} variant="success" compact onPress={() => decide("approve")} disabled={!reason || terminal} pending={busy} />
        <Button label={t("btn.reject")} variant="danger" compact onPress={() => decide("reject")} disabled={!reason || terminal} pending={busy} />
        <Button label={t("btn.edit")} variant="subtle" compact onPress={() => decide("edit")} disabled={!reason || !edits || terminal} pending={busy} />
        <Button label={t("btn.escalate")} variant="warning" compact onPress={() => decide("escalate")} disabled={!reason || terminal} pending={busy} />
        <Button
          label={t("btn.execute")}
          variant="primary"
          compact
          onPress={() => void execution.run(null)}
          disabled={action.state === "executed" || action.state === "refused" || action.state === "queued"}
          pending={busy}
        />
      </View>

      <ErrorNotice error={approval.error} />
      <ErrorNotice error={execution.error} />
    </View>
  );
}

export function PlansPanel({ id, plans, onChange }: { id: string; plans: Plan[]; onChange: () => void }) {
  const { t } = useI18n();
  const styles = useThemedStyles(createStyles);
  const build = useMutation<null, Replayable<Incident>>(
    (_arg, key) => api.post<Incident>(paths.plans(id), {}, key),
    () => onChange()
  );
  // POST /actions answers 202 (queued for the outbox worker): poll fast until no action is queued.
  const queued = plans.some((p) => p.actions.some((a) => a.state === "queued"));
  useEffect(() => {
    if (!queued) return;
    const timer = setInterval(onChange, 1000);
    return () => clearInterval(timer);
  }, [queued, onChange]);

  return (
    <Card
      title={t("plan.title")}
      right={<Button label={t("btn.buildPlan")} compact variant="primary" onPress={() => void build.run(null)} pending={build.pending} />}
    >
      <ErrorNotice error={build.error} />
      {plans.length === 0 ? <EmptyState text={t("plan.none")} /> : null}
      {plans.map((plan) => (
        <View key={plan.id} style={styles.plan}>
          <View style={styles.planHead}>
            <View style={styles.planTitleBlock}>
              <Mono style={styles.planId} numberOfLines={1}>
                {plan.id}
              </Mono>
              <Text style={styles.planMeta}>by {plan.created_by}</Text>
            </View>
            <Badge tone={planTone(plan.status)}>{plan.status}</Badge>
          </View>
          {plan.actions.length === 0 ? <EmptyState text={t("plan.noActions")} /> : null}
          {plan.actions.map((action) => (
            <ActionCard key={action.id} id={id} plan={plan} action={action} onChange={onChange} />
          ))}
        </View>
      ))}
    </Card>
  );
}

const createStyles = (colors: ColorTokens) =>
  StyleSheet.create({
  plan: { gap: spacing.sm, marginTop: spacing.xs },
  planHead: { flexDirection: "row", alignItems: "flex-start", justifyContent: "space-between", gap: spacing.sm },
  planTitleBlock: { flex: 1, gap: 1 },
  planId: { color: colors.textPrimary, fontSize: typography.fontSize.xs },
  planMeta: { color: colors.textMuted, fontSize: typography.fontSize.xs },
  actionCard: {
    borderWidth: 1,
    borderColor: colors.border,
    borderRadius: spacing.borderRadiusSm,
    backgroundColor: colors.backgroundElevated,
    padding: spacing.sm,
    gap: spacing.sm
  },
  actionHead: { flexDirection: "row", alignItems: "center", justifyContent: "space-between", gap: spacing.sm },
  actionKind: { color: colors.textPrimary, fontSize: typography.fontSize.base, fontWeight: "700" },
  target: { color: colors.textSecondary, fontSize: typography.fontSize.sm, lineHeight: typography.lineHeight.normal },
  badges: { flexDirection: "row", flexWrap: "wrap", gap: 4 },
  refusal: {
    borderLeftWidth: 2,
    borderLeftColor: colors.red,
    paddingLeft: spacing.sm
  },
  refusalText: { color: colors.textSecondary, fontSize: typography.fontSize.sm, lineHeight: typography.lineHeight.normal },
  refusalGuard: { color: colors.red, fontWeight: "700" },
  replayed: { flexDirection: "row", alignItems: "center", gap: 6 },
  replayedText: { color: colors.textMuted, fontSize: typography.fontSize.xs, flex: 1 },
  buttons: { flexDirection: "row", flexWrap: "wrap", gap: 6 },
  localError: { color: colors.red, fontSize: typography.fontSize.sm }
});
