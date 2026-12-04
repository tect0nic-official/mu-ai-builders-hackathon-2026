package domain_test

import (
	"math"
	"testing"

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
		{"A burn 142", domain.SeverityInput{BurnRate: 142, PageThreshold: 14.4, UserVisible: true}, domain.Sev1},
		{"burn exactly threshold", domain.SeverityInput{BurnRate: 14.4, PageThreshold: 14.4}, domain.Sev1},
		{"B canary subset low burn", domain.SeverityInput{BurnRate: 0.7, PageThreshold: 14.4, Subset: true}, domain.Sev2},
		{"E pod crashloop no burn", domain.SeverityInput{BurnRate: 0.4, PageThreshold: 14.4, Subset: true}, domain.Sev2},
		{"subset but huge burn is SEV-1", domain.SeverityInput{BurnRate: 50, PageThreshold: 14.4, Subset: true}, domain.Sev1},
		{"needs review", domain.SeverityInput{NeedsReview: true}, domain.Unattributed},
		{"config anomaly", domain.SeverityInput{}, domain.Sev3},
		{"threshold unset never SEV-1", domain.SeverityInput{BurnRate: 1e9}, domain.Sev3},
	}
	for _, tc := range tests {
		if got := domain.ClassifySeverity(tc.in); got != tc.want {
			t.Errorf("%s: %s want %s", tc.name, got, tc.want)
		}
	}
}
