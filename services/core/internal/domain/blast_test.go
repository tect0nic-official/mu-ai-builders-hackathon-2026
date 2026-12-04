package domain_test

import (
	"math"
	"testing"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

func TestRetryAmplification(t *testing.T) {
	tests := []struct {
		total, retry int64
		want         float64
	}{{32400, 2400, 1.08}, {0, 0, 1}, {100, 0, 1}, {100, 100, 1}, {100, 150, 1}, {-5, 2, 1}}
	for _, tc := range tests {
		if got := domain.RetryAmplification(tc.total, tc.retry); math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("%d/%d = %v want %v", tc.total, tc.retry, got, tc.want)
		}
	}
	if got := domain.FailedAttemptRate(3600, 32400); math.Abs(got-0.1111) > 1e-3 {
		t.Fatal(got)
	}
	if domain.FailedAttemptRate(1, 0) != 0 {
		t.Fatal("zero guard")
	}
}

func TestBlastRadiusSplit(t *testing.T) {
	ind := domain.Indicator{RawErrorRate: 0.12, UserVisible: domain.UserVisible{Errors: 1200, ErrorRate: 0.04}}
	br := domain.ComputeBlastRadius(domain.BlastInput{Indicator: ind, AffectedServices: []string{"z", "a"}, UpstreamTotal: 32400, UpstreamRetry: 2400})
	if br.InternalErrorRate != 0.12 || br.UserVisibleErrorRate != 0.04 || !br.UserVisible || br.AffectedServices[0] != "a" {
		t.Fatalf("%+v", br)
	}
	if math.Abs(br.RetryAmplification-1.08) > 1e-9 || br.AffectedPods != nil {
		t.Fatalf("%+v", br)
	}
	noUser := domain.ComputeBlastRadius(domain.BlastInput{AffectedPods: []string{"p"}})
	if noUser.UserVisible || len(noUser.AffectedPods) != 1 || noUser.RetryAmplification != 1 {
		t.Fatalf("%+v", noUser)
	}
}

func TestSeverity(t *testing.T) {
	tests := []struct {
		name string
		in   domain.SeverityInput
		want domain.Severity
	}{
		{"A ladder tier 1 firing", domain.SeverityInput{PageFiring: true, FiringTier: 1, Threshold: 14.4, UserVisible: true}, domain.Sev1},
		{"B canary subset, no ladder", domain.SeverityInput{Subset: true}, domain.Sev2},
		{"E pod crashloop", domain.SeverityInput{Subset: true}, domain.Sev2},
		{"subset but page tier firing is SEV-1", domain.SeverityInput{PageFiring: true, FiringTier: 1, Threshold: 14.4, Subset: true}, domain.Sev1},
		{"needs review", domain.SeverityInput{NeedsReview: true}, domain.Unattributed},
		{"config anomaly", domain.SeverityInput{}, domain.Sev3},
	}
	for _, tc := range tests {
		got, reason := domain.ClassifySeverityReason(tc.in)
		if got != tc.want || reason == "" {
			t.Errorf("%s: %s (%q) want %s", tc.name, got, reason, tc.want)
		}
	}
}

func TestBlastRetryCountersAndRoutes(t *testing.T) {
	br := domain.ComputeBlastRadius(domain.BlastInput{Indicator: domain.Indicator{UserVisible: domain.UserVisible{Requests: 30000, Errors: 1200}},
		AffectedServices: []string{"ledger-service"}, AffectedRoutes: []string{"/b", "/a"}, UpstreamTotal: 32400, UpstreamRetry: 2400})
	if br.RetryCounters == nil || br.RetryCounters.Requests != 30000 || br.RetryCounters.Attempts != 32400 {
		t.Fatalf("counters %+v", br.RetryCounters)
	}
	if a := br.RetryCounters.Amplification; a < 1.079 || a > 1.081 {
		t.Fatalf("amplification %v", a)
	}
	if br.AffectedRoutes[0] != "/a" || br.UserVisibleRequests != 30000 {
		t.Fatalf("%+v", br)
	}
	if none := domain.ComputeBlastRadius(domain.BlastInput{}); none.RetryCounters != nil || none.RetryAmplification != 1 {
		t.Fatalf("no counters: %+v", none)
	}
}

func TestBudgetRemaining(t *testing.T) {
	ind := domain.Indicator{Objective: 0.999, BudgetConsumed: 5.0 / (30 * 24 * 60) * 142}
	domain.ApplyBudget(&ind, 30*24*time.Hour)
	if ind.BudgetTotalMinutes < 43.19 || ind.BudgetTotalMinutes > 43.21 {
		t.Fatalf("total %v", ind.BudgetTotalMinutes)
	}
	if ind.BudgetRemainingFraction < 0.9835 || ind.BudgetRemainingFraction > 0.9837 {
		t.Fatalf("remaining %v", ind.BudgetRemainingFraction)
	}
	if got := ind.BudgetRemainingMinutes + ind.BudgetConsumedMinutes; got < 43.19 || got > 43.21 {
		t.Fatalf("sum %v", got)
	}
	over := domain.Indicator{Objective: 0.999, BudgetConsumed: 2}
	domain.ApplyBudget(&over, 30*24*time.Hour)
	if over.BudgetRemainingFraction != 0 {
		t.Fatalf("exhausted budget must floor at 0: %v", over.BudgetRemainingFraction)
	}
	var zero domain.Indicator
	domain.ApplyBudget(&zero, 0)
	if zero.BudgetTotalMinutes != 0 {
		t.Fatal("zero period must not compute")
	}
}
