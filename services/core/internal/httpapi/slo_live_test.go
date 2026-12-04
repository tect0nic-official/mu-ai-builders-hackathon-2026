package httpapi_test

import (
	"context"
	"math"
	"strings"
	"testing"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/fixture"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/remediation/sim"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/app"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/bootstrap"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/config"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

func burnOf(t *testing.T, m map[string]any) float64 {
	t.Helper()
	ind, ok := m["indicator"].(map[string]any)
	if !ok {
		ind = m
	}
	return ind["burn_rate"].(float64)
}

func TestPutSLORecomputesOpenIncidentScenarioA(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		id := e.attributed("A")
		inc := e.expect(e.do("GET", "/incidents/"+id, "viewer", "", nil), 200, "")
		if b := burnOf(t, inc.M); math.Abs(b-142) > 0.5 {
			t.Fatalf("burn at 99.9: %v", b)
		}
		s0 := e.expect(e.do("GET", "/slo", "viewer", "", nil), 200, "")
		if s0.M["version"] != float64(0) || s0.M["objective"] != 0.999 {
			t.Fatalf("baseline %s", s0.Raw)
		}
		// authorisation, validation, idempotency-key
		e.expect(e.do("PUT", "/slo", "operator", e.key(), map[string]any{"objective": 0.99}), 403, "FORBIDDEN")
		e.expect(e.do("PUT", "/slo", "approver", "", map[string]any{"objective": 0.99}), 400, "VALIDATION_FAILED")
		for _, body := range []map[string]any{{"objective": 1.5}, {"objective": 0}, {"window_days": 0}, {}, {"ladder": []any{}}, {"ladder": []map[string]any{{"tier": 1, "long": "5m", "short": "1h", "factor": 14.4, "action": "page"}}}} {
			r := e.expect(e.do("PUT", "/slo", "approver", e.key(), body), 400, "VALIDATION_FAILED")
			if r.M["fields"] == nil {
				t.Fatalf("no fields: %s", r.Raw)
			}
		}
		key := e.key()
		r := e.expect(e.do("PUT", "/slo", "approver", key, map[string]any{"objective": 0.99}), 200, "")
		if r.M["version"] != float64(1) || r.M["changed"] != true || r.M["recomputed_incidents"] != float64(1) {
			t.Fatalf("put: %s", r.Raw)
		}
		inc = e.expect(e.do("GET", "/incidents/"+id, "viewer", "", nil), 200, "")
		if b := burnOf(t, inc.M); math.Abs(b-14.2) > 0.05 {
			t.Fatalf("burn at 99: %v", b)
		}
		if o := inc.M["indicator"].(map[string]any)["objective"]; o != 0.99 {
			t.Fatalf("objective %v", o)
		}
		for _, l := range inc.M["indicator"].(map[string]any)["ladder"].([]any) {
			if l.(map[string]any)["firing"] == true && l.(map[string]any)["tier"] == float64(1) && l.(map[string]any)["factor"] == 14.4 && l.(map[string]any)["long_burn"].(float64) < 14.4 {
				t.Fatalf("tier 1 must not fire below its factor: %v", l)
			}
		}
		obs := e.expect(e.do("GET", "/observations?scenario=A", "viewer", "", nil), 200, "")
		if b := burnOf(t, obs.M); math.Abs(b-14.2) > 0.05 {
			t.Fatalf("observations burn: %v", b)
		}
		// replay: same key + body does not bump the version; different body -> 422
		if rp := e.expect(e.do("PUT", "/slo", "approver", key, map[string]any{"objective": 0.99}), 200, ""); rp.M["version"] != float64(1) {
			t.Fatalf("replay %s", rp.Raw)
		}
		e.expect(e.do("PUT", "/slo", "approver", key, map[string]any{"objective": 0.9}), 422, "IDEMPOTENCY_MISMATCH")
		// no-op change keeps the version
		if r := e.expect(e.do("PUT", "/slo", "approver", e.key(), map[string]any{"objective": 0.99}), 200, ""); r.M["changed"] != false || r.M["version"] != float64(1) {
			t.Fatalf("noop %s", r.Raw)
		}
		s1 := e.expect(e.do("GET", "/slo", "viewer", "", nil), 200, "")
		if s1.M["version"] != float64(1) || s1.M["objective"] != 0.99 || s1.M["updated_by"] != "approver-user" {
			t.Fatalf("slo %s", s1.Raw)
		}
		h := e.do("GET", "/history/slo", "viewer", "", nil)
		if !strings.Contains(string(h.Raw), domain.EvSLOChanged) || !strings.Contains(string(h.Raw), `"old"`) || !strings.Contains(string(h.Raw), `"actor"`) {
			t.Fatalf("history %s", h.Raw)
		}
		ih := e.do("GET", "/history/"+id, "viewer", "", nil)
		if !strings.Contains(string(ih.Raw), "previous_burn_rate") {
			t.Fatalf("incident history lacks the recompute: %s", ih.Raw)
		}
		// ladder change applies too
		e.expect(e.do("PUT", "/slo", "admin", e.key(), map[string]any{"ladder": []map[string]any{{"tier": 1, "long": "1h", "short": "5m", "factor": 10, "action": "page"}}}), 200, "")
		inc = e.expect(e.do("GET", "/incidents/"+id, "viewer", "", nil), 200, "")
		if n := len(inc.M["indicator"].(map[string]any)["ladder"].([]any)); n != 1 {
			t.Fatalf("ladder tiers %d", n)
		}
	})
}

func TestRestartKeepsLiveObjective(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		e.attributed("A")
		e.expect(e.do("PUT", "/slo", "approver", e.key(), map[string]any{"objective": 0.99, "window_days": 7}), 200, "")
		// a second replica / restarted process on the same store starts from config but adopts the stored SLO
		slo, _ := config.LoadSLO("../../config/slo.yaml")
		rules, _ := slo.ExclusionRules()
		pol := app.Policy{Services: map[string]domain.ServiceSLO{}, Rules: rules, Tiers: slo.Tiers(), Safety: slo.SafetyPolicy(), DefaultAutonomy: domain.L1}
		for n := range slo.Services {
			pol.Services[n], _ = slo.Service(n)
		}
		src := fixture.NewSource("../../../../fixtures/corrected")
		ra, err := bootstrap.NewReasoning(config.Env{ConfigDir: "../../config", FixturesDir: "../../../../fixtures/corrected"}, "rules", src, slo.SafetyPolicy())
		if err != nil {
			t.Fatal(err)
		}
		svc2, err := app.New(app.Deps{Store: e.store, Scenarios: src, Reasoning: ra, Remediation: sim.New(src), Clock: e.clock, Policy: pol, InstanceID: "api-2"})
		if err != nil {
			t.Fatal(err)
		}
		got := svc2.ActiveSLO(context.Background())
		if got.Objective != 0.99 || got.WindowDays != 7 || got.Version != 1 {
			t.Fatalf("restart lost the objective: %+v", got)
		}
		ind, err := svc2.Observe(context.Background(), "A")
		if err != nil || math.Abs(ind.BurnRate-14.2) > 0.05 {
			t.Fatalf("burn %v err %v", ind.BurnRate, err)
		}
	})
}

func TestIndicatorReportsCanaryAndShedSeparately(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		for _, sc := range []string{"A", "B", "G"} {
			r := e.expect(e.do("GET", "/observations?scenario="+sc, "viewer", "", nil), 200, "")
			if r.M["canary_health"] == nil || r.M["shed"] == nil {
				t.Fatalf("%s: missing canary_health/shed: %s", sc, r.Raw)
			}
		}
		b := e.expect(e.do("GET", "/observations?scenario=B", "viewer", "", nil), 200, "")
		ch := b.M["canary_health"].(map[string]any)
		if ch["requests"].(float64) == 0 || ch["error_rate"].(float64) < 0.5 {
			t.Fatalf("canary health on the canary fault scenario: %v", ch)
		}
		if b.M["user_visible"].(map[string]any)["error_rate"].(float64) >= ch["error_rate"].(float64) {
			t.Fatal("edge SLI must stay separate from canary health")
		}
	})
}

func TestNeedsReviewAsksOneQuestion(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		id := e.attributed("H")
		inc := e.expect(e.do("GET", "/incidents/"+id, "viewer", "", nil), 200, "")
		if inc.M["status"] != "NEEDS_REVIEW" {
			t.Skipf("scenario H not NEEDS_REVIEW with this adapter: %v", inc.M["status"])
		}
		q, _ := inc.M["review_question"].(string)
		if q == "" || strings.Count(q, "?") != 1 || strings.Contains(q, "CFG-022") {
			t.Fatalf("question must not name the ruled-out change: %q", q)
		}
	})
}

func TestChangeEvidenceCarriesCommitMergeSyncTimes(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		id := e.attributed("A")
		inc := e.expect(e.do("GET", "/incidents/"+id, "viewer", "", nil), 200, "")
		if !strings.Contains(string(inc.Raw), "committed 2026-12-02T19:55:00Z, merged 2026-12-02T19:55:30Z, synced 2026-12-02T19:56:00Z") {
			t.Fatalf("evidence lacks separate commit/merge/sync times: %s", inc.Raw)
		}
	})
}

func TestEditedPlanRunsEndToEnd(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		id := e.attributed("D")
		pl := e.expect(e.do("POST", "/incidents/"+id+"/plans", "operator", e.key(), nil), 201, "")
		planID, actID := rollback(pl.M)
		e.expect(e.do("POST", "/incidents/"+id+"/approvals", "operator", e.key(), map[string]any{"plan_id": planID, "action_id": actID, "decision": "edit", "edits": map[string]any{"kind": "roll_back"}, "reason": "x"}), 403, "FORBIDDEN")
		e.expect(e.do("POST", "/incidents/"+id+"/approvals", "approver", e.key(), map[string]any{"plan_id": planID, "action_id": actID, "decision": "edit", "edits": map[string]any{"bogus": 1}, "reason": "x"}), 400, "VALIDATION_FAILED")
		e.expect(e.do("POST", "/incidents/"+id+"/approvals", "approver", e.key(), map[string]any{"plan_id": planID, "action_id": actID, "decision": "edit", "edits": map[string]any{"kind": "roll_back"}, "reason": "re-authored by approver"}), 200, "")
		h := e.do("GET", "/history/"+id, "viewer", "", nil)
		if !strings.Contains(string(h.Raw), "plan_edited") {
			t.Fatalf("no plan_edited: %s", h.Raw)
		}
		ok := e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), map[string]any{"plan_id": planID, "action_id": actID}), 200, "")
		if ok.M["status"] != "VERIFYING" || e.sim.Applied() != 1 {
			t.Fatalf("edited action did not execute: %v applied=%d", ok.M["status"], e.sim.Applied())
		}
		e.expect(e.do("POST", "/incidents/"+id+"/verification", "operator", e.key(), nil), 200, "")
		got := e.expect(e.do("GET", "/incidents/"+id, "viewer", "", nil), 200, "")
		if got.M["status"] != "RESOLVED" && got.M["status"] != "VERIFYING" {
			t.Fatalf("status %v", got.M["status"])
		}
	})
}
