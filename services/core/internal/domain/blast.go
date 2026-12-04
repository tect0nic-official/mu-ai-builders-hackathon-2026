package domain

import (
	"sort"
	"strconv"
)

// BlastInput is the measured evidence used for blast radius and severity.
type BlastInput struct {
	Indicator        Indicator
	AffectedServices []string
	AffectedPods     []string
	UpstreamTotal    int64 // upstream_rq_total (attempts incl. retries); 0 = unavailable
	UpstreamRetry    int64 // upstream_rq_retry
	AffectedRoutes   []string
}

// RetryAmplification is load amplification: total attempts / first attempts
// = total / (total - retry). 1 when no data or no retries (corrected D ~ 1.08).
func RetryAmplification(total, retry int64) float64 {
	if total <= 0 || retry <= 0 || retry >= total {
		return 1
	}
	return float64(total) / float64(total-retry)
}

// ComputeBlastRadius splits internal (raw) and user-visible error rates.
func ComputeBlastRadius(in BlastInput) BlastRadius {
	svc := append([]string(nil), in.AffectedServices...)
	sort.Strings(svc)
	pods := append([]string(nil), in.AffectedPods...)
	sort.Strings(pods)
	br := BlastRadius{
		AffectedServices:     svc,
		UserVisible:          in.Indicator.UserVisible.Errors > 0,
		InternalErrorRate:    in.Indicator.RawErrorRate,
		UserVisibleErrorRate: in.Indicator.UserVisible.ErrorRate,
		RetryAmplification:   RetryAmplification(in.UpstreamTotal, in.UpstreamRetry),
		UserVisibleRequests:  in.Indicator.UserVisible.Requests,
		UserVisibleErrors:    in.Indicator.UserVisible.Errors,
	}
	if rt := append([]string(nil), in.AffectedRoutes...); len(rt) > 0 {
		sort.Strings(rt)
		br.AffectedRoutes = rt
	}
	if in.UpstreamTotal > 0 && in.UpstreamRetry > 0 && in.UpstreamRetry < in.UpstreamTotal {
		br.RetryCounters = &RetryCounters{Attempts: in.UpstreamTotal, Retries: in.UpstreamRetry, Requests: in.UpstreamTotal - in.UpstreamRetry, Amplification: br.RetryAmplification}
	}
	if len(pods) > 0 {
		br.AffectedPods = pods
	}
	return br
}

// FailedAttemptRate = failed attempts / total attempts (corrected D: 3600/32400).
func FailedAttemptRate(failedAttempts, totalAttempts int64) float64 {
	return safeDiv(float64(failedAttempts), float64(totalAttempts))
}

// SeverityInput carries measured impact only; report counts never decide severity.
type SeverityInput struct {
	// PageFiring is set when a ladder tier with a page action fires on BOTH its windows
	// (statement lines 301-303 "burning a 30-day error budget above the page threshold",
	// 489-500 ladder, 548-549 "severity from measured impact and burn rate"). A single
	// window never makes SEV-1. FiringTier/Threshold are used for the reason text only.
	PageFiring  bool
	FiringTier  int
	Threshold   float64
	Subset      bool // confined to pod/canary/route/internal dependency (lines 304-306)
	NeedsReview bool // evidence does not support a specific cause
	UserVisible bool
}

// ClassifySeverity: SEV-1 when a page-action ladder tier fires (both windows); SEV-2 for a
// measured but confined degradation (no burn required); UNATTRIBUTED when review is
// requested with no supported cause; else SEV-3.
func ClassifySeverity(in SeverityInput) Severity {
	s, _ := ClassifySeverityReason(in)
	return s
}

// ClassifySeverityReason also returns the explanation recorded as severity_reason.
func ClassifySeverityReason(in SeverityInput) (Severity, string) {
	switch {
	case in.PageFiring:
		return Sev1, "ladder tier " + itoa(int64(in.FiringTier)) + " firing on both windows (factor " + ftoa(in.Threshold) + "x): page threshold crossed"
	case in.Subset:
		return Sev2, "degradation confined to a subset (canary, pod or dependency); no page-tier ladder firing"
	case in.NeedsReview:
		return Unattributed, "evidence does not support a specific cause; review requested"
	}
	return Sev3, "no page-tier ladder firing and no confined subset"
}

func ftoa(f float64) string {
	return strconv.FormatFloat(f, 'f', -1, 64)
}
