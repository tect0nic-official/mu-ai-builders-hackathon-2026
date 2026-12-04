package rules_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/fixture"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/testsupport"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

func attribute(t *testing.T, file string) domain.Attribution {
	t.Helper()
	sc, err := fixture.LoadAdvancedFile(file, 60)
	if err != nil {
		t.Fatal(err)
	}
	return domain.Attribute(sc.AttributionInput("payments-api", testsupport.SafetyPolicy(t))).Attribution
}

// part2Fixture resolves a case's fixture path from cases-part2.json.
func part2Fixture(t *testing.T, id string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(testsupport.RepoRoot(), "testdata", "acceptance", "cases-part2.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Cases []struct{ ID, Fixture, Expected string } `json:"cases"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	for _, c := range doc.Cases {
		if c.ID == id {
			return filepath.Join(testsupport.RepoRoot(), "fixtures", c.Fixture)
		}
	}
	t.Fatalf("case %s missing", id)
	return ""
}

func searched(a domain.Attribution) map[string]bool {
	m := map[string]bool{}
	for _, s := range a.SourcesSearched {
		m[s.Source] = s.Searched
	}
	return m
}

func TestR10_I_TwoChangesDiscriminator(t *testing.T) {
	a := attribute(t, part2Fixture(t, "I"))
	if a.ObjectKind != "DestinationRule" || a.ChangeSource != "git" {
		t.Fatalf("top = %s/%s via %s", a.ObjectKind, a.ObjectName, a.ChangeSource)
	}
	if len(a.RankedCandidates) < 2 {
		t.Fatalf("both changes must be ranked: %+v", a.RankedCandidates)
	}
	if a.RankedCandidates[1].ChangeSource != "gitops" || a.RankedCandidates[1].Verdict != "ruled_out" {
		t.Fatalf("deploy must be ranked and ruled out: %+v", a.RankedCandidates[1])
	}
	for _, w := range []string{"UO", "reporter=source", "application"} {
		if !strings.Contains(a.Discriminator, w) {
			t.Fatalf("discriminator lacks %q: %s", w, a.Discriminator)
		}
	}
	var uo bool
	for _, c := range a.ErrorClasses {
		uo = uo || (c.Flags == "UO" && c.Reporter == "source" && c.Class == "mesh_pool_overflow")
	}
	if !uo {
		t.Fatalf("UO@source not classified: %+v", a.ErrorClasses)
	}
}

func TestR10_J_DelayedEffectRulesOutRecent(t *testing.T) {
	a := attribute(t, part2Fixture(t, "J"))
	if a.ObjectName == "" || !strings.Contains(a.Field, "connectionPool") || a.Confidence == domain.ConfInsufficient {
		t.Fatalf("old pool cut must be attributed: %+v", a)
	}
	if len(a.RankedCandidates) < 2 {
		t.Fatalf("recent commit must be ranked: %+v", a.RankedCandidates)
	}
	var found bool
	for _, r := range a.RankedCandidates {
		if r.Verdict == "ruled_out" && r.AuthorKind == "bot" && strings.Contains(r.Reason, "recency is not causation") {
			found = true
		}
	}
	if !found {
		t.Fatalf("recent bot commit not explicitly ruled out: %+v", a.RankedCandidates)
	}
	if !strings.Contains(a.Narrative, "Recency is not used") {
		t.Fatal(a.Narrative)
	}
}

func TestR10_K_OutOfGit(t *testing.T) {
	a := attribute(t, part2Fixture(t, "K"))
	if a.ChangeSource != "feature_flag" && a.ChangeSource != "k8s_audit" {
		t.Fatalf("found in %q", a.ChangeSource)
	}
	s := searched(a)
	for _, src := range []string{"git", "gitops", "k8s_audit", "feature_flag"} {
		if !s[src] {
			t.Fatalf("source %s not listed: %+v", src, a.SourcesSearched)
		}
	}
	if len(a.RankedCandidates) < 2 || a.Confidence == domain.ConfInsufficient {
		t.Fatalf("%+v", a)
	}
	if !strings.Contains(a.Discriminator, "both reporters") {
		t.Fatal(a.Discriminator)
	}
}

func TestR10_L_CauseOutsideMesh(t *testing.T) {
	a := attribute(t, part2Fixture(t, "L"))
	if !a.MeshExonerated || a.ObjectKind != "Dependency" || !strings.Contains(a.UpstreamDependency, "postgresql") {
		t.Fatalf("%+v", a)
	}
	if len(a.Exonerated) == 0 || len(a.Evidence) == 0 || a.ChangeSource != "none" {
		t.Fatalf("%+v", a)
	}
}

func TestR10_AuthorshipAmbiguity(t *testing.T) {
	a := attribute(t, filepath.Join(testsupport.RepoRoot(), "fixtures", "advanced", "variants", "authorship-ambiguity.json"))
	if a.ChangeSource != "k8s_audit" || a.AuthorKind != "human" {
		t.Fatalf("%+v", a)
	}
	kinds := map[string]string{}
	for _, r := range a.RankedCandidates {
		kinds["a:"+r.AuthorKind+"/m:"+r.MergerKind] = r.Candidate
	}
	for _, want := range []string{"a:unverified/m:unverified", "a:human/m:human", "a:bot/m:human"} {
		if _, ok := kinds[want]; !ok {
			t.Fatalf("missing role split %s in %v", want, kinds)
		}
	}
	in := domain.AttributionInput{}
	for who, want := range map[string]string{"system:serviceaccount:x:y": "service_account", "renovate[bot]": "bot", "a@b.c": "human", "": "unknown", "TEAM-X": "team"} {
		if got := domain.ClassifyActor(who, in); got != want {
			t.Fatalf("%q -> %s want %s", who, got, want)
		}
	}
}

// Judges rename ids: rename the shas, flag, service, and users and re-attribute.
func TestR10_IDRenameRobust(t *testing.T) {
	for _, id := range []string{"I", "J", "K", "L"} {
		src := part2Fixture(t, id)
		want := attribute(t, src)
		b, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		txt := string(b)
		for old, nw := range map[string]string{
			"ledger-service": "billing-core", "d41c9e0": "aaaa111", "0be7f11": "bbbb222", "77c2d10": "cccc333",
			"ledger.strict-idempotency": "billing.strict-mode", "ledger-limits": "billing-limits", "farhana.akter": "u1", "nadia.islam": "u2",
		} {
			txt = strings.ReplaceAll(txt, old, nw)
		}
		dir := t.TempDir()
		f := filepath.Join(dir, "scenario-"+id+".json")
		if err := os.WriteFile(f, []byte(txt), 0o600); err != nil {
			t.Fatal(err)
		}
		got := attribute(t, f)
		if got.Confidence != want.Confidence || got.ObjectKind != want.ObjectKind || got.ChangeSource != want.ChangeSource ||
			got.MeshExonerated != want.MeshExonerated || len(got.RankedCandidates) != len(want.RankedCandidates) {
			t.Fatalf("%s: outcome changed after rename: %+v vs %+v", id, got, want)
		}
	}
}
