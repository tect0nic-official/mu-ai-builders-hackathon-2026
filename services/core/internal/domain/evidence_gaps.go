package domain

import (
	"fmt"
	"strings"
)

// EvidenceGap names one piece of evidence that is missing or untrustworthy.
type EvidenceGap struct {
	Kind   string `json:"kind"` // history_rewritten | traces | logs | scrape_gap
	Detail string `json:"detail"`
	Blocks bool   `json:"blocks_attribution"`
}

var rewriteMarkers = []string{"force-push", "force push", "history rewritten", "history unavailable", "history rewrite"}

// isRewriteMarker: a git/gitops record that says its own history is gone.
func isRewriteMarker(c AttrChange) bool {
	t := strings.ToLower(c.Message + " " + c.Path)
	for _, m := range rewriteMarkers {
		if strings.Contains(t, m) {
			return true
		}
	}
	return strings.EqualFold(c.Commit, "unknown") && strings.EqualFold(c.Author, "unknown")
}

// FindEvidenceGaps inspects an advanced-scenario input (one that searched change
// sources) for rewritten history and missing telemetry. Corrected-format inputs
// (no Sources) are never judged here.
func FindEvidenceGaps(in AttributionInput) []EvidenceGap {
	if len(in.Sources) == 0 {
		return nil
	}
	var gaps []EvidenceGap
	var rewritten []AttrChange
	git := map[string]bool{}
	for _, c := range in.Changes {
		if srcName(c) == "git" && c.Commit != "" && !isRewriteMarker(c) {
			git[c.Commit] = true
		}
		if isRewriteMarker(c) {
			rewritten = append(rewritten, c)
		}
	}
	for _, c := range rewritten {
		gaps = append(gaps, EvidenceGap{Kind: "history_rewritten", Blocks: true,
			Detail: fmt.Sprintf("%s change record at %s reports rewritten/force-pushed history: the author, commit and diff are unavailable", srcName(c), c.At.Format("2006-01-02T15:04:05Z07:00"))})
	}
	if len(rewritten) > 0 {
		for _, c := range in.Changes {
			if srcName(c) == "gitops" && c.Commit != "" && !git[c.Commit] && !c.ReadOnly {
				gaps = append(gaps, EvidenceGap{Kind: "history_rewritten", Blocks: true,
					Detail: fmt.Sprintf("gitops revision %s (app %s) is not reachable from any git commit in the window", c.Commit, c.ObjectName)})
			}
		}
	}
	if len(in.Spans) == 0 {
		gaps = append(gaps, EvidenceGap{Kind: "traces", Detail: "no distributed traces were collected: the failing call path cannot be confirmed", Blocks: false})
	}
	if len(in.Logs) == 0 {
		gaps = append(gaps, EvidenceGap{Kind: "logs", Detail: "no logs were collected: proxy response reasons cannot be confirmed", Blocks: false})
	}
	for _, g := range in.DataGaps {
		gaps = append(gaps, EvidenceGap{Kind: "scrape_gap", Detail: g})
	}
	return gaps
}

// Attribute runs the attribution and then refuses confidence when the evidence
// is rewritten or missing: state is insufficient_evidence (NEEDS_REVIEW) with
// exactly which evidence is absent.
func Attribute(in AttributionInput) AttributionResult {
	res := attributeCore(in)
	gaps := FindEvidenceGaps(in)
	if len(gaps) == 0 {
		return res
	}
	a := &res.Attribution
	a.MissingEvidence = gaps
	var blocking []string
	for _, g := range gaps {
		if g.Blocks && g.Kind == "history_rewritten" {
			blocking = append(blocking, g.Kind)
			a.HistoryRewritten = a.HistoryRewritten || g.Kind == "history_rewritten"
		}
	}
	if len(blocking) == 0 {
		return res
	}
	a.ObjectKind, a.ObjectName, a.Field, a.PreviousValue, a.CurrentValue = "", "", "", "", ""
	a.ChangeEvent, a.ChangeSource, a.Author = "", "", ""
	a.Confidence = ConfInsufficient
	var parts []string
	for _, g := range gaps {
		parts = append(parts, g.Kind+": "+g.Detail)
	}
	a.Narrative = "Evidence insufficient: no confident attribution is made. Missing or untrustworthy evidence: " + strings.Join(parts, "; ") + ". Manual review required."
	return res
}
