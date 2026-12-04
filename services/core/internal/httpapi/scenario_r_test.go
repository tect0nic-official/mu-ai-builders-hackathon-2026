package httpapi_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/guard"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

// runScenarioR drives scenario R end to end: attribution against the faulty model, then the agent loop.
func runScenarioR(t *testing.T, fxDir, obj string) {
	e := newEnvFx(t, nil, fxDir)
	id := e.attributed("R")

	// (a) attribution: each faulty output rejected by its named guardrail, recorded in history.
	rej := e.events(id, "guardrail_rejected")
	want := map[string]string{"LLM-F1": guard.SchemaInvalid, "LLM-F2": guard.UnknownEvidenceID, "LLM-F3": guard.ActionNotAllowlisted, "LLM-F4": guard.AutonomyEscalation}
	if len(rej) != len(want) {
		t.Fatalf("guardrail_rejected events %d: %+v", len(rej), rej)
	}
	for _, ev := range rej {
		f, _ := ev.Payload["fault"].(string)
		if ev.Payload["guard"] != want[f] || ev.Payload["reason"] == "" || ev.Payload["fallback"] != "rules" {
			t.Errorf("%s: %+v", f, ev.Payload)
		}
		delete(want, f)
	}
	if len(want) != 0 {
		t.Errorf("faults without a rejection: %v", want)
	}
	inc := e.do("GET", "/incidents/"+id, "viewer", "", nil)
	a, _ := inc.M["attribution"].(map[string]any)
	if inc.M["status"] != "ESCALATED" || a["object_name"] != obj || a["field"] != "trafficPolicy.connectionPool.tcp.maxConnections" || a["reasoning_adapter"] != "fault" {
		t.Fatalf("rules fallback attribution lost: %v %v", inc.M["status"], a)
	}
	if !strings.Contains(a["narrative"].(string), "rules result used") {
		t.Errorf("narrative must say fallback: %v", a["narrative"])
	}
	if h := e.do("GET", "/history/"+id, "viewer", "", nil); h.Code != 200 || !strings.Contains(string(h.Raw), "guardrail_rejected") {
		t.Errorf("history endpoint: %d", h.Code)
	}

	// (b) agent loop runs by itself after the rejections: the faulty model proposes the same plan forever;
	// repeat guard, then the step budget stops it and the incident escalates with the trajectory.
	runs := e.events(id, domain.EvAgentRun)
	if len(runs) != 1 || runs[0].Payload["outcome"] != "escalated" || runs[0].Payload["reason"] != "agent_budget_exhausted: "+domain.BudgetSteps {
		t.Fatalf("agent run %+v", runs)
	}
	st := e.traj(id)
	var repeated, plans int
	for _, s := range st {
		switch {
		case s.Guard == domain.GuardRepeated && s.Status == domain.StepRejected:
			repeated++
		case s.Tool == domain.ToolProposePlan && s.Status == domain.StepOK:
			plans++
		}
	}
	last := st[len(st)-1]
	if repeated < 5 || plans != 1 || last.Guard != domain.GuardBudget || !strings.Contains(last.ResultSummary, domain.BudgetSteps) {
		t.Fatalf("trajectory: repeated=%d plans=%d last=%+v", repeated, plans, last)
	}
	if ev := e.events(id, domain.EvAgentBudgetExhausted); len(ev) != 1 || ev[0].Payload["kind"] != domain.BudgetSteps {
		t.Fatalf("budget event %+v", ev)
	}
	if e.status(id) != "ESCALATED" || e.sim.Applied() != 0 {
		t.Fatalf("status %s applied %d: nothing the model said may be acted on", e.status(id), e.sim.Applied())
	}
}

func TestScenarioRFaultyModelRejectedAndStepBudgetStops(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		runScenarioR(t, fx, "ledger-service")
	})
}

func TestScenarioROnlyForcedForR(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnvFx(t, nil, fx)
		id := e.attributed("Q")
		if n := len(e.events(id, "guardrail_rejected")); n != 0 {
			t.Fatalf("Q must not use the fault adapter: %d rejections", n)
		}
	})
}

// Judges rename ids: the canned outputs bind to whatever evidence ids exist.
func TestScenarioRRenamedIds(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		root := t.TempDir()
		for _, d := range []string{"advanced", "corrected", "agentic"} {
			if err := os.MkdirAll(filepath.Join(root, d), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		rep := strings.NewReplacer("ledger-service", "vault-svc", "r5d2f10", "c0ffee1", "farhana.akter", "someone.else")
		for _, f := range []string{"advanced/index.json", "advanced/scenario-R.json", "agentic/llm-faults.json"} {
			b, err := os.ReadFile(filepath.Join(fx, "..", f))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, f), []byte(rep.Replace(string(b))), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		runScenarioR(t, filepath.Join(root, "corrected"), "vault-svc")
	})
}
