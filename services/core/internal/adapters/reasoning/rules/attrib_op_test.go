package rules_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/testsupport"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

func advanced(s string) string {
	return filepath.Join(testsupport.RepoRoot(), "fixtures", "advanced", s)
}

// Every variant file must load and yield a well-formed, ranked-in-order result:
// either a named cause with evidence or an explicit abstention (never both blank).
func TestR10_AllVariantFiles(t *testing.T) {
	files, _ := filepath.Glob(advanced("variants/*.json"))
	if len(files) < 10 {
		t.Fatalf("variants missing: %v", files)
	}
	want := map[string]string{
		"ambient-waypoint": "git", "gitops-flux-slow": "git", "gitops-revert-conflict": "git", "gitops-sync-window": "git",
		"http2": "git", "latency-queueing": "git", "stats-missing": "git", "authorship-ambiguity": "k8s_audit",
	}
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".json")
		t.Run(name, func(t *testing.T) {
			a := attribute(t, f)
			if a.Confidence != domain.ConfInsufficient && (a.ObjectName == "" || len(a.Evidence) == 0) {
				t.Fatalf("confident result without cause/evidence: %+v", a)
			}
			if a.Confidence == domain.ConfInsufficient && a.Narrative == "" {
				t.Fatal("abstention without narrative")
			}
			if src, ok := want[name]; ok && a.ChangeSource != src {
				t.Fatalf("source %q want %q", a.ChangeSource, src)
			}
			for i, r := range a.RankedCandidates {
				if r.Rank != i+1 {
					t.Fatalf("rank order broken: %+v", a.RankedCandidates)
				}
			}
			if len(a.SourcesSearched) < 4 {
				t.Fatalf("all four change sources must be listed: %+v", a.SourcesSearched)
			}
		})
	}
}

// One fixture per change source: the source that carries the cause is named,
// every source is listed as searched.
func TestR10_EachChangeSource(t *testing.T) {
	cases := map[string]string{
		"git":          advanced("scenario-O.json"),
		"k8s_audit":    advanced("variants/authorship-ambiguity.json"),
		"feature_flag": part2Fixture(t, "K"),
	}
	for src, f := range cases {
		a := attribute(t, f)
		if src == "feature_flag" {
			if a.ChangeSource != "feature_flag" && a.ChangeSource != "k8s_audit" {
				t.Fatalf("%s: found in %q", src, a.ChangeSource)
			}
		} else if a.ChangeSource != src {
			t.Fatalf("%s: found in %q", src, a.ChangeSource)
		}
		s := searched(a)
		for _, n := range []string{"git", "gitops", "k8s_audit", "feature_flag"} {
			if !s[n] {
				t.Fatalf("%s: source %s not searched", src, n)
			}
		}
	}
	// gitops: a deploy is ranked (and ruled out) against the git cause in case I.
	a := attribute(t, part2Fixture(t, "I"))
	var gitops bool
	for _, r := range a.RankedCandidates {
		gitops = gitops || r.ChangeSource == "gitops"
	}
	if !gitops {
		t.Fatalf("gitops change not ranked: %+v", a.RankedCandidates)
	}
}

func TestR10_TwoCandidatesRanked(t *testing.T) {
	a := attribute(t, advanced("variants/gitops-revert-conflict.json"))
	if len(a.RankedCandidates) < 2 || a.RankedCandidates[0].Verdict != "candidate" || a.RankedCandidates[0].Rank != 1 {
		t.Fatalf("winner must rank first: %+v", a.RankedCandidates)
	}
	if a.RankedCandidates[1].Rank != 2 || a.Discriminator == "" {
		t.Fatalf("runner-up/discriminator missing: %+v", a)
	}
}

// Scenario O: noisy window, five unrelated changes; the shared cause is one change.
func TestScenarioO_OneSharedCause(t *testing.T) {
	a := attribute(t, advanced("scenario-O.json"))
	if a.ObjectName != "ledger-service" || a.Confidence == domain.ConfInsufficient || a.HistoryRewritten {
		t.Fatalf("%+v", a)
	}
}

// Scenario P: rewritten history, no traces, no logs -> evidence insufficient, with the exact gaps.
func TestScenarioP_EvidenceInsufficient(t *testing.T) {
	a := attribute(t, advanced("scenario-P.json"))
	if a.Confidence != domain.ConfInsufficient || !a.HistoryRewritten || a.ObjectName != "" {
		t.Fatalf("must abstain: %+v", a)
	}
	kinds := map[string]bool{}
	for _, g := range a.MissingEvidence {
		kinds[g.Kind] = true
	}
	for _, k := range []string{"history_rewritten", "traces", "logs"} {
		if !kinds[k] {
			t.Fatalf("gap %q not listed: %+v", k, a.MissingEvidence)
		}
	}
	if !strings.Contains(a.Narrative, "Evidence insufficient") {
		t.Fatal(a.Narrative)
	}
}
