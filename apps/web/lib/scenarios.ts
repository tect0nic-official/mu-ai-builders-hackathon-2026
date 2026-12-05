import type { Key } from "./i18n-dict";
import type { IconName } from "@/components/Icon";

export const BASELINE_IDS = "ABCDEFGH".split("");
export const ADVANCED_IDS = "IJKLMNOPQR".split("");
export const SCENARIO_GROUPS = [{ label: "scn.baseline", id: "baseline", ids: BASELINE_IDS }, { label: "scn.advanced", id: "advanced", ids: ADVANCED_IDS }] as const;

export const CATEGORIES: { key: Key; icon: IconName; ids: string[] }[] = [
  { key: "cat.detection", icon: "gauge", ids: ["A", "B", "C", "D", "N"] },
  { key: "cat.attribution", icon: "branch", ids: ["I", "J", "K", "L", "F"] },
  { key: "cat.remediation", icon: "shield", ids: ["G", "H", "M"] },
  { key: "cat.noise", icon: "search", ids: ["E", "O", "P"] },
  { key: "cat.guardrails", icon: "brain", ids: ["Q", "R"] },
];

/** Dashboard ?status= filter values shared by the sidebar, chips and table. */
export const STATUS_FILTERS = ["all", "active", "review", "attributed", "verifying", "escalated", "resolved"] as const;
export type StatusFilter = (typeof STATUS_FILTERS)[number];
export const FILTER_KEY: Record<StatusFilter, Key> = { all: "nav.all", active: "nav.activeInc", review: "nav.needsReview", attributed: "nav.attributed", verifying: "nav.verifying", escalated: "nav.escalated", resolved: "nav.resolved" };
export const matchesFilter = (status: string, f: StatusFilter): boolean =>
  f === "all" ? true : f === "active" ? status !== "RESOLVED" : f === "review" ? status === "NEEDS_REVIEW" : f === "attributed" ? status === "ATTRIBUTED" : f === "verifying" ? status === "VERIFYING" : f === "escalated" ? status === "ESCALATED" : status === "RESOLVED";
