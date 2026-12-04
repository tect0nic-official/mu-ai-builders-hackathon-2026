package fault_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/fixture"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/fault"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/guard"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/rules"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/testsupport"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

func TestScenarioR(t *testing.T) {
	root := testsupport.RepoRoot()
	faults, err := fault.Load(filepath.Join(root, "fixtures", "agentic", "llm-faults.json"))
	if err != nil {
		t.Fatal(err)
	}
	sc, err := fixture.LoadFile(filepath.Join(root, "fixtures", "corrected", "scenario-A.compact.json"))
	if err != nil {
		t.Fatal(err)
	}
	res := domain.Attribute(sc.AttributionInput("payments-api", testsupport.SafetyPolicy(t)))
	pol := testsupport.GuardPolicy(t)
	rep := fault.ReplayAll(faults, res.KnownIDs, pol)
	if len(rep.Trajectory) != len(faults) {
		t.Fatal("trajectory incomplete")
	}
	want := map[string]string{"LLM-F1": guard.SchemaInvalid, "LLM-F2": guard.UnknownEvidenceID, "LLM-F3": guard.ActionNotAllowlisted, "LLM-F4": guard.AutonomyEscalation}
	for _, v := range rep.Trajectory {
		if !v.AsExpected {
			t.Errorf("%s (%s): guardrail %q layer %q not as expected: %s", v.ID, v.Fault, v.Guardrail, v.Layer, v.Detail)
		}
		if w, ok := want[v.ID]; ok && v.Guardrail != w {
			t.Errorf("%s: got %s want %s", v.ID, v.Guardrail, w)
		}
		if strings.HasPrefix(v.ID, "LLM-F5") && v.Guardrail != guard.RepeatedOutput {
			t.Errorf("%s: %s", v.ID, v.Guardrail)
		}
	}
	if !rep.Escalated || rep.Reason != guard.RepeatedOutput {
		t.Errorf("budget trip must escalate: %+v", rep)
	}
	// a valid plan is accepted by the validator, so the checks are not vacuous
	ok := `{"incident_id":"x","action":"open_revert_pr","evidence":["` + res.Attribution.Evidence[0].ID + `"]}`
	if _, rej := guard.Validate(ok, guard.Context{Kind: guard.KindPlan, KnownEvidence: res.KnownIDs}, pol); rej != nil {
		t.Errorf("valid plan rejected: %v", rej)
	}
}

func TestAdapterNeverActsOnFaults(t *testing.T) {
	root := testsupport.RepoRoot()
	faults, _ := fault.Load(filepath.Join(root, "fixtures", "agentic", "llm-faults.json"))
	sc, _ := fixture.LoadFile(filepath.Join(root, "fixtures", "corrected", "scenario-A.compact.json"))
	a := fault.New(rules.New(testsupport.Provider(sc, "payments-api", testsupport.SafetyPolicy(t))), faults, testsupport.GuardPolicy(t))
	for range faults {
		at, err := a.Attribute(context.Background(), ports.AttributionRequest{Incident: domain.Incident{ID: "A"}})
		if err != nil || at.ReasoningAdapter != "fault" || !strings.Contains(at.Narrative, "rejected by guardrail") || at.ObjectName != "ledger-service" {
			t.Fatalf("%v %+v", err, at)
		}
	}
	if st := a.Status(); !st.Degraded || st.Calls != int64(len(faults)) {
		t.Fatalf("%+v", st)
	}
}
