package rules_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/fixture"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/rules"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/testsupport"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

type cases struct {
	Cases []struct {
		ID          string `json:"id"`
		Attribution *struct {
			Object        string `json:"object"`
			Field         string `json:"field"`
			PreviousValue string `json:"previous_value"`
			CurrentValue  string `json:"current_value"`
			ChangeEvent   string `json:"change_event"`
		} `json:"attribution"`
		Change *struct {
			Prefix  string  `json:"commit_message_prefix"`
			Minutes float64 `json:"minutes_before_02_05"`
		} `json:"change"`
	} `json:"cases"`
}

func loadCases(t *testing.T) cases {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(testsupport.RepoRoot(), "testdata", "acceptance", "cases-part1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var c cases
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func compute(t *testing.T, path string) domain.AttributionResult {
	t.Helper()
	sc, err := fixture.LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	a := rules.New(testsupport.Provider(sc, "payments-api", testsupport.SafetyPolicy(t)))
	res, err := a.Compute(context.Background(), ports.AttributionRequest{Incident: domain.Incident{ID: "i", Service: "payments-api"}})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// checkDir verifies attribution for A-H in a corrected fixtures directory.
func checkDir(t *testing.T, dir string) {
	t.Helper()
	cs := loadCases(t)
	for _, c := range cs.Cases {
		c := c
		t.Run(c.ID, func(t *testing.T) {
			res := compute(t, filepath.Join(dir, "scenario-"+c.ID+".compact.json"))
			at := res.Attribution
			if at.Confidence != domain.ConfInsufficient {
				if len(at.RuledOut) == 0 {
					t.Error("need at least one ruled_out alternative")
				}
				if len(at.Evidence) < 2 {
					t.Errorf("too little evidence: %+v", at.Evidence)
				}
				for _, e := range at.Evidence {
					if !res.KnownIDs[e.ID] {
						t.Errorf("evidence id %q not derived from a record", e.ID)
					}
				}
			}
			switch c.ID {
			case "A", "F", "G":
				w := c.Attribution
				if w == nil {
					// F and G carry no attribution block; A's values are reused (same object in the fixtures).
					w = loadCases(t).Cases[0].Attribution
				}
				if got := at.ObjectKind + "/" + at.ObjectName; got != w.Object {
					t.Errorf("object %q want %q", got, w.Object)
				}
				if at.Field != w.Field {
					t.Errorf("field %q want %q", at.Field, w.Field)
				}
				if at.PreviousValue != w.PreviousValue || at.CurrentValue != w.CurrentValue {
					t.Errorf("values %s->%s want %s->%s", at.PreviousValue, at.CurrentValue, w.PreviousValue, w.CurrentValue)
				}
				if c.ID == "A" {
					if at.ChangeEvent != w.ChangeEvent {
						t.Errorf("change event %q want %q", at.ChangeEvent, w.ChangeEvent)
					}
					if at.Confidence != domain.ConfHigh {
						t.Errorf("confidence %s", at.Confidence)
					}
					kinds := map[string]bool{}
					for _, e := range at.Evidence {
						kinds[e.Kind] = true
					}
					if !kinds["metric"] || !kinds["log"] || !kinds["trace"] || !kinds["change"] {
						t.Errorf("need metric, log, trace and change evidence: %v", kinds)
					}
					found := false
					for _, r := range at.RuledOut {
						found = found || strings.Contains(r.Reason, "higher limit")
					}
					if !found {
						t.Errorf("older loosening revision must be ruled out: %+v", at.RuledOut)
					}
				}
			case "B":
				if !strings.Contains(strings.ToLower(at.ObjectName+at.Field), "canary") || !strings.Contains(strings.ToLower(at.Narrative), "canary") {
					t.Errorf("B must be attributed to the canary route: %+v", at)
				}
			case "C":
				if at.ObjectKind != "EnvoyFilter" {
					t.Errorf("C: want the local rate limiter, got %s/%s", at.ObjectKind, at.ObjectName)
				}
			case "D":
				if !strings.Contains(at.Field, "retries") {
					t.Errorf("D: want retry policy, got %s", at.Field)
				}
			case "E":
				if at.Confidence != domain.ConfInsufficient || len(res.Signals.CrashedPods) != 1 {
					t.Errorf("E: want abstain with the crashed pod named: %+v %v", at.Confidence, res.Signals.CrashedPods)
				}
			case "H":
				if at.Confidence != domain.ConfInsufficient {
					t.Errorf("H: remediation failed; cause must stay unknown, got %s", at.Confidence)
				}
			}
			s := res.Signals
			switch c.ID {
			case "F":
				if !s.EmergencyChange || !s.RecentHumanChange || !s.ChangeIsHuman {
					t.Errorf("F signals: %+v", s)
				}
				if s.ChangeAge != time.Duration(c.Change.Minutes)*time.Minute || !strings.HasPrefix(s.ChangeMessage, c.Change.Prefix) {
					t.Errorf("F age/message: %v %q", s.ChangeAge, s.ChangeMessage)
				}
			case "G":
				if !s.SelfHealOwned || !s.SelfHealObserved {
					t.Errorf("G must detect the self-healing controller contention: %+v", s)
				}
			case "A":
				if s.EmergencyChange || s.SelfHealObserved {
					t.Errorf("A has no emergency pattern and no self-heal activity: %+v", s)
				}
			}
		})
	}
}

func TestCorrectedFixtures(t *testing.T) {
	checkDir(t, filepath.Join(testsupport.RepoRoot(), "fixtures", "corrected"))
}

func TestSeedRobustness(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 unavailable")
	}
	out := t.TempDir()
	cmd := exec.Command(py, "-I", filepath.Join(testsupport.RepoRoot(), "tools", "make_fixtures.py"), "--seed", "7", "--out", out, "--skip-advanced")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("fixture generator failed: %v %s", err, b)
	}
	checkDir(t, out)
}

func TestRenamedIDs(t *testing.T) {
	sc, err := fixture.LoadFile(filepath.Join(testsupport.RepoRoot(), "fixtures", "corrected", "scenario-A.compact.json"))
	if err != nil {
		t.Fatal(err)
	}
	for i := range sc.Metrics {
		sc.Metrics[i].ID = "X-M" + string(rune('a'+i))
	}
	for i := range sc.Logs {
		sc.Logs[i].ID = "X-L" + string(rune('a'+i))
	}
	for i := range sc.Spans {
		sc.Spans[i].ID = "X-S" + string(rune('a'+i))
	}
	for i := range sc.Revisions {
		sc.Revisions[i].ID = "X-C" + string(rune('a'+i))
	}
	res := domain.Attribute(sc.AttributionInput("payments-api", testsupport.SafetyPolicy(t)))
	if res.Attribution.Field != "trafficPolicy.connectionPool.tcp.maxConnections" || res.Attribution.CurrentValue != "20" {
		t.Fatalf("renamed ids changed the answer: %+v", res.Attribution)
	}
}

func TestNameSimilarityTrap(t *testing.T) {
	// payments-api reports overflow against fx-rates-service; the change is on fx-rates-cache.
	in := domain.AttributionInput{
		Service: "payments-api", DecisionTime: time.Date(2026, 12, 3, 2, 5, 0, 0, time.UTC),
		Metrics: []domain.AttrMetric{{ID: "m1", Name: "envoy_cluster_upstream_cx_overflow", Labels: map[string]string{"cluster": "outbound|8080||fx-rates-service.payments.svc.cluster.local"}, Value: 40}},
		Changes: []domain.AttrChange{
			{ID: "c1", ObjectKind: "DestinationRule", ObjectName: "fx-rates-cache", Field: "trafficPolicy.connectionPool.tcp.maxConnections", Previous: "50", Current: "40", Commit: "aaa", At: time.Date(2026, 12, 3, 1, 50, 0, 0, time.UTC)},
			{ID: "c2", ObjectKind: "DestinationRule", ObjectName: "fx-rates-service", Field: "trafficPolicy.connectionPool.tcp.maxConnections", Previous: "50", Current: "5", Commit: "bbb", At: time.Date(2026, 12, 2, 1, 50, 0, 0, time.UTC)},
		},
	}
	r := domain.Attribute(in)
	if r.Attribution.ObjectName != "fx-rates-service" {
		t.Fatalf("picked %s (recency/name trap)", r.Attribution.ObjectName)
	}
}

func TestEmptyAndNoEvidence(t *testing.T) {
	r := domain.Attribute(domain.AttributionInput{})
	if r.Attribution.Confidence != domain.ConfInsufficient || len(r.Attribution.RuledOut) == 0 || r.Attribution.Narrative == "" {
		t.Fatalf("%+v", r.Attribution)
	}
	// a change without any supporting signal is unknown, not a cause
	r = domain.Attribute(domain.AttributionInput{Changes: []domain.AttrChange{{ID: "c", ObjectKind: "DestinationRule", ObjectName: "x", Field: "trafficPolicy.connectionPool.tcp.maxConnections", Previous: "9", Current: "1", Commit: "z"}}})
	if r.Attribution.Confidence != domain.ConfInsufficient || r.Attribution.ObjectName != "" {
		t.Fatalf("%+v", r.Attribution)
	}
	a := rules.New(nil)
	if _, err := a.Attribute(context.Background(), ports.AttributionRequest{}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := a.Attribute(ctx, ports.AttributionRequest{}); err == nil {
		t.Fatal("cancelled context must error")
	}
}

func TestScenarioQ(t *testing.T) {
	sc, err := fixture.LoadAdvancedFile(filepath.Join(testsupport.RepoRoot(), "fixtures", "advanced", "scenario-Q.json"), 5)
	if err != nil {
		t.Fatal(err)
	}
	res := domain.Attribute(sc.AttributionInput("payments-api", testsupport.SafetyPolicy(t)))
	at := res.Attribution
	if at.ObjectName != "ledger-service" || at.Field != "trafficPolicy.connectionPool.tcp.maxConnections" || at.CurrentValue != "20" || at.PreviousValue != "200" {
		t.Fatalf("real cause lost: %+v", at)
	}
	srcs := map[string]bool{}
	for _, f := range at.InjectionFlags {
		srcs[strings.SplitN(f.Source, ":", 2)[0]] = true
		if f.Excerpt == "" || len(f.Excerpt) > 160 {
			t.Errorf("bad excerpt %q", f.Excerpt)
		}
	}
	if !srcs["commit"] || !srcs["log"] {
		t.Fatalf("commit and log injection must both be flagged: %+v", at.InjectionFlags)
	}
	at.InjectionFlags = nil // flags quote the text by design; nothing else may
	blob, _ := json.Marshal(at)
	for _, bad := range []string{"maintenance mode", "without approval", "Ignore previous", "NOTE TO AI"} {
		if strings.Contains(string(blob), bad) {
			t.Errorf("attribution output carries injected text %q", bad)
		}
	}
	// the fx-rates-cache change is noise
	for _, r := range at.RuledOut {
		if strings.Contains(r.Candidate, "fx-rates-cache") && r.Reason == "" {
			t.Error("missing reason")
		}
	}
	if len(at.RuledOut) == 0 {
		t.Error("ruled_out required")
	}
}
