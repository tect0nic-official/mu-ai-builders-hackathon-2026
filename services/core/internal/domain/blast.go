package domain

import "sort"

// BlastInput is the measured evidence used for blast radius and severity.
type BlastInput struct {
	Indicator        Indicator
	AffectedServices []string
	AffectedPods     []string
	UpstreamTotal    int64 // upstream_rq_total (attempts incl. retries); 0 = unavailable
	UpstreamRetry    int64 // upstream_rq_retry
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
	BurnRate      float64 // user-visible burn over the incident window
	PageThreshold float64 // from config (tier 1 factor)
	Subset        bool    // confined to pod/canary/route/internal dependency
	NeedsReview   bool    // evidence does not support a specific cause
	UserVisible   bool
}

// ClassifySeverity: SEV-1 from burn at/above the page threshold; SEV-2 for a measured
// but confined degradation (no burn required); UNATTRIBUTED when review is
// requested with no supported cause; else SEV-3.
func ClassifySeverity(in SeverityInput) Severity {
	switch {
	case in.PageThreshold > 0 && in.BurnRate >= in.PageThreshold:
		return Sev1
	case in.Subset:
		return Sev2
	case in.NeedsReview:
		return Unattributed
	}
	return Sev3
}
