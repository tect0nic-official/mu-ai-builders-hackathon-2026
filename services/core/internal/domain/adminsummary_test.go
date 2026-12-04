package domain

import (
	"strings"
	"testing"
)

func TestComposeAdminSummaryNeverEmpty(t *testing.T) {
	for _, in := range []*Incident{nil, {}, {Service: "checkout", Severity: Sev1, Status: StatusAttributed,
		Indicator:   Indicator{BurnRate: 14.4, UserVisible: UserVisible{Requests: 1000, Errors: 50, ErrorRate: 0.05}},
		Attribution: &Attribution{ObjectKind: "VirtualService", ObjectName: "checkout", Field: "timeout", PreviousValue: "5s", CurrentValue: "50ms", Confidence: "high"}}} {
		if strings.TrimSpace(ComposeAdminSummary(in)) == "" {
			t.Fatalf("empty summary for %+v", in)
		}
	}
	s := ComposeAdminSummary(&Incident{Service: "checkout", Indicator: Indicator{BurnRate: 14.4, UserVisible: UserVisible{Requests: 1000, Errors: 50, ErrorRate: 0.05}}, Attribution: &Attribution{ObjectKind: "VirtualService", ObjectName: "checkout", Field: "timeout", PreviousValue: "5s", CurrentValue: "50ms"}})
	for _, w := range []string{"5.0%", "14.4x", "5s -> 50ms"} {
		if !strings.Contains(s, w) {
			t.Fatalf("missing %q in %q", w, s)
		}
	}
}
