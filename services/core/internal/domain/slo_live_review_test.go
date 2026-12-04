package domain

import (
	"testing"
	"time"
)

func TestReviewQuestionFor(t *testing.T) {
	now := time.Now()
	complete := func(id string, at time.Time) AttrChange {
		return AttrChange{ID: id, Field: "spec.replicas", Previous: "2", Current: "5", At: at}
	}
	cases := []struct {
		name    string
		changes []AttrChange
		ruled   []string
		syms    []string
		want    string
	}{
		{
			name:    "ruled-out only with symptoms asks symptom question",
			changes: []AttrChange{complete("CFG-022", now)},
			ruled:   []string{"CFG-022"},
			syms:    []string{"no_healthy_upstream"},
			want:    "No recorded change explains no_healthy_upstream: which deploy, node or dependency incident should be checked first?",
		},
		{
			name:    "ruled-out only without symptoms keeps generic text",
			changes: []AttrChange{complete("CFG-022", now)},
			ruled:   []string{"CFG-022"},
			want:    "No change event precedes this incident: which deploy, config change or dependency incident should be checked first?",
		},
		{
			name:    "ruled-out newer change skipped for live older one",
			changes: []AttrChange{complete("CFG-009", now.Add(-time.Hour)), complete("CFG-022", now)},
			ruled:   []string{"CFG-022"},
			syms:    []string{"no_healthy_upstream"},
			want:    "Was CFG-009's replicas 2 -> 5 intentional?",
		},
		{
			name:    "complete change gives field question",
			changes: []AttrChange{complete("CFG-014", now)},
			want:    "Was CFG-014's replicas 2 -> 5 intentional?",
		},
		{
			name:    "only incomplete change gives missing-evidence question",
			changes: []AttrChange{{ID: "EVT-unknown", At: now}},
			want:    "Change EVT-unknown has no recorded object, field or values (history may be rewritten): who can confirm what it changed, and from which source of truth?",
		},
		{
			name:    "incomplete change without id uses latest change",
			changes: []AttrChange{{Field: "x", Previous: "1", Current: "2", At: now}},
			want:    "Change the latest change has no recorded object, field or values (history may be rewritten): who can confirm what it changed, and from which source of truth?",
		},
		{
			name:    "empty list gives no-change question",
			changes: nil,
			want:    "No change event precedes this incident: which deploy, config change or dependency incident should be checked first?",
		},
		{
			name:    "read-only change is skipped",
			changes: []AttrChange{{ID: "OBS-1", Field: "f", Previous: "a", Current: "b", ReadOnly: true, At: now}},
			want:    "No change event precedes this incident: which deploy, config change or dependency incident should be checked first?",
		},
		{
			name: "read-only newer change does not win over complete change",
			changes: []AttrChange{
				complete("CFG-001", now.Add(-time.Hour)),
				{ID: "OBS-2", Field: "f", Previous: "a", Current: "b", ReadOnly: true, At: now},
			},
			want: "Was CFG-001's replicas 2 -> 5 intentional?",
		},
		{
			name: "most recent complete change wins",
			changes: []AttrChange{
				complete("CFG-009", now.Add(-time.Hour)),
				complete("CFG-014", now),
				{ID: "EVT-unknown", At: now.Add(time.Minute)},
			},
			want: "Was CFG-014's replicas 2 -> 5 intentional?",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ReviewQuestionFor(tc.changes, tc.ruled, tc.syms); got != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
}
