package httpapi_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/remediation/sim"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

const (
	advFx     = "../../../../fixtures/advanced"
	correctFx = "../../../../fixtures/corrected" // the source resolves advanced scenarios via ../advanced
)

// execRollback drives plan -> approve -> execute of the roll_back rung; the incident ends VERIFYING.
func execRollback(e *env, id string) {
	e.t.Helper()
	planID, actID := approveAndPlan(e, id)
	e.approve(id, planID, actID)
	e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), map[string]any{"plan_id": planID, "action_id": actID}), 200, "")
}

func measure(m map[string]any) map[string]any {
	v, _ := m["verification"].(map[string]any)
	return v
}

func TestVerifyBeforeExecuteIs409(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		id := e.attributed("A")
		e.expect(e.do("POST", "/incidents/"+id+"/verification", "operator", e.key(), map[string]any{}), 409, "INVALID_TRANSITION")
		e.expect(e.do("POST", "/incidents/"+id+"/verification", "operator", e.key(), map[string]any{"cause_removed": true, "symptom_resolved": true}), 409, "INVALID_TRANSITION")
	})
}

func TestVerificationMeasuresRecovery(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		for _, sc := range []string{"A", "D", "F"} {
			e := newEnv(t, nil)
			id := e.attributed(sc)
			execRollback(e, id)
			r := e.expect(e.do("POST", "/incidents/"+id+"/verification", "operator", e.key(), map[string]any{"notes": "checked"}), 200, "")
			v := measure(r.M)
			ms, _ := v["measured"].(map[string]any)
			if v["cause_removed"] != true || v["symptom_resolved"] != true || v["source"] != "measured" || ms == nil || ms["requests"].(float64) <= 0 || ms["evaluator"] != "observations" {
				t.Fatalf("%s: %v", sc, v)
			}
			if r.M["status"] != "VERIFYING" {
				t.Fatalf("%s status %v", sc, r.M["status"])
			}
			e.expect(e.do("POST", "/incidents/"+id+"/closure", "operator", e.key(), map[string]any{"summary": "recovered"}), 200, "")
		}
	})
}

func TestWrongActionLeavesSymptom(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		id := e.attributed("A")
		pl := e.expect(e.do("POST", "/incidents/"+id+"/plans", "operator", e.key(), nil), 201, "")
		planID := pl.M["plans"].([]any)[0].(map[string]any)["id"].(string)
		var wrong string
		for _, a := range pl.M["plans"].([]any)[0].(map[string]any)["actions"].([]any) {
			am := a.(map[string]any)
			if am["kind"] != "roll_back" && am["kind"] != "escalate" && am["requires_approval"] == false {
				wrong = am["id"].(string)
			}
		}
		if wrong == "" {
			t.Skip("no unattended rung configured")
		}
		e.approve(id, planID, wrong) // a named approval satisfies the recency guard; the wrong rung is not a fix
		e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), map[string]any{"plan_id": planID, "action_id": wrong}), 200, "")
		r := e.expect(e.do("POST", "/incidents/"+id+"/verification", "operator", e.key(), nil), 200, "")
		v := measure(r.M)
		if v["cause_removed"] != false || v["symptom_resolved"] != false || r.M["status"] != "PLANNING" {
			t.Fatalf("wrong action must not heal: %v status=%v", v, r.M["status"])
		}
		e.expect(e.do("POST", "/incidents/"+id+"/closure", "operator", e.key(), map[string]any{"summary": "x"}), 409, "VERIFICATION_MISSING")
	})
}

func TestOperatorOverrideIsLabelled(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		id := e.attributed("A")
		execRollback(e, id)
		r := e.expect(e.do("POST", "/incidents/"+id+"/verification", "operator", e.key(), map[string]any{"symptom_resolved": false, "notes": "customers still report"}), 200, "")
		v := measure(r.M)
		ov, _ := v["overrides"].([]any)
		if v["source"] != "override" || len(ov) != 1 || ov[0] != "symptom_resolved" || v["measured"] == nil {
			t.Fatalf("override not labelled: %v", v)
		}
		h := e.do("GET", "/history/"+id, "viewer", "", nil)
		if !strings.Contains(string(h.Raw), `"overrides"`) {
			t.Fatalf("history lacks override label: %s", h.Raw)
		}
	})
}

type emptyPost struct{ *sim.Sim }

func (e emptyPost) Real() *sim.Sim { return e.Sim }
func (e emptyPost) PostAction(ctx context.Context, q ports.PostActionQuery) (ports.PostAction, error) {
	pa, err := e.Sim.PostAction(ctx, q)
	pa.Observations, pa.Counters = nil, nil
	return pa, err
}

func TestZeroTrafficWindowStaysVerifying(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		wrapRemediation = func(s *sim.Sim) ports.Remediation { return emptyPost{s} }
		defer func() { wrapRemediation = nil }()
		e := newEnv(t, nil)
		id := e.attributed("A")
		execRollback(e, id)
		r := e.expect(e.do("POST", "/incidents/"+id+"/verification", "operator", e.key(), nil), 200, "")
		v := measure(r.M)
		if r.M["status"] != "VERIFYING" || v["symptom_resolved"] != false || v["measured"].(map[string]any)["no_data"] != true || v["metastable"] != nil {
			t.Fatalf("zero traffic: %v status=%v", v, r.M["status"])
		}
		if n := len(r.M["plans"].([]any)); n != 1 {
			t.Fatalf("zero traffic must not propose load shedding, plans=%d", n)
		}
		e.expect(e.do("POST", "/incidents/"+id+"/closure", "operator", e.key(), map[string]any{"summary": "x"}), 409, "VERIFICATION_MISSING")
	})
}

func TestVerificationReplayIsIdempotent(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		id := e.attributed("A")
		execRollback(e, id)
		key := e.key()
		e.expect(e.do("POST", "/incidents/"+id+"/verification", "operator", key, nil), 200, "")
		rp := e.expect(e.do("POST", "/incidents/"+id+"/verification", "operator", key, nil), 200, "")
		if rp.M["replayed"] != true {
			t.Fatalf("replay not flagged: %s", rp.Raw)
		}
		h := e.do("GET", "/history/"+id, "viewer", "", nil)
		if c := strings.Count(string(h.Raw), `"type":"recovery_verified"`); c != 1 {
			t.Fatalf("recovery_verified recorded %d times", c)
		}
	})
}

func shedPlan(t *testing.T, inc map[string]any) (planID, actID string) {
	t.Helper()
	for _, p := range inc["plans"].([]any) {
		pm := p.(map[string]any)
		if pm["hold"] == true {
			a := pm["actions"].([]any)[0].(map[string]any)
			if a["kind"] != "shed_load" || a["requires_approval"] != true || a["reversible"] != true || pm["status"] != "awaiting_approval" {
				t.Fatalf("held plan: %v", pm)
			}
			return pm["id"].(string), a["id"].(string)
		}
	}
	t.Fatal("no held load-shedding plan")
	return "", ""
}

func runScenarioM(t *testing.T, fx string) {
	e := newEnvFx(t, nil, fx)
	id := e.attributed("M")
	execRollback(e, id)
	r := e.expect(e.do("POST", "/incidents/"+id+"/verification", "operator", e.key(), nil), 200, "")
	v := measure(r.M)
	if r.M["status"] != "VERIFYING" || v["cause_removed"] != true || v["symptom_resolved"] != false || v["metastable"] != true {
		t.Fatalf("M: cause removed, symptom persists expected: %v status=%v", v, r.M["status"])
	}
	if len(v["measured"].(map[string]any)["breached_slis"].([]any)) == 0 {
		t.Fatalf("breach evidence missing: %v", v)
	}
	// closure blocked while the symptom persists
	c := e.expect(e.do("POST", "/incidents/"+id+"/closure", "operator", e.key(), map[string]any{"summary": "x"}), 409, "VERIFICATION_MISSING")
	if !strings.Contains(string(c.Raw), "symptom persists") {
		t.Fatalf("closure reason: %s", c.Raw)
	}
	planID, actID := shedPlan(t, r.M)
	act := map[string]any{"plan_id": planID, "action_id": actID}
	e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), act), 409, "APPROVAL_MISSING")
	// verifying again before shedding does not loop: still one held plan
	r2 := e.expect(e.do("POST", "/incidents/"+id+"/verification", "operator", e.key(), nil), 200, "")
	if r2.M["status"] != "VERIFYING" || len(r2.M["plans"].([]any)) != len(r.M["plans"].([]any)) {
		t.Fatalf("re-verify must not add plans: %v", r2.M["status"])
	}
	e.approve(id, planID, actID)
	ex := e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), act), 200, "")
	if ex.M["status"] != "VERIFYING" {
		t.Fatalf("status after shed: %v", ex.M["status"])
	}
	r3 := e.expect(e.do("POST", "/incidents/"+id+"/verification", "operator", e.key(), nil), 200, "")
	v = measure(r3.M)
	if v["cause_removed"] != true || v["symptom_resolved"] != true || v["metastable"] != nil {
		t.Fatalf("symptom must clear after shedding: %v", v)
	}
	done := e.expect(e.do("POST", "/incidents/"+id+"/closure", "operator", e.key(), map[string]any{"summary": "shed load, recovered"}), 200, "")
	if done.M["status"] != "RESOLVED" {
		t.Fatal(done.M["status"])
	}
}

func TestScenarioMHeldLoadShedding(t *testing.T) { runScenarioM(t, correctFx) }

// Judges regenerate fixtures with renamed ids: nothing may be keyed on names or shas.
func TestScenarioMRenamedIds(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "advanced")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "corrected"), 0o700); err != nil {
		t.Fatal(err)
	}
	rep := strings.NewReplacer("ledger-service", "vault-svc", "aa31b77", "c0ffee1", "aa31b78", "c0ffee2", "farhana.akter", "someone.else", "cha-bagan-ops-bot", "revert-robot")
	for _, f := range []string{"index.json", "scenario-M.json"} {
		b, err := os.ReadFile(filepath.Join(advFx, f))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, f), []byte(rep.Replace(string(b))), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	runScenarioM(t, filepath.Join(root, "corrected"))
}
