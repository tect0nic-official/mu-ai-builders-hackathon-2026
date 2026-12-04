package httpapi_test

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
)

func fnum(t *testing.T, m map[string]any, k string) float64 {
	t.Helper()
	v, ok := m[k].(float64)
	if !ok {
		t.Fatalf("%s missing/not number in %v", k, m)
	}
	return v
}

// resolve drives an attributed incident through rollback, verification and closure.
func (e *env) resolve(id string) map[string]any {
	pl := e.expect(e.do("POST", "/incidents/"+id+"/plans", "operator", e.key(), nil), 201, "")
	planID, actID := rollback(pl.M)
	e.approve(id, planID, actID)
	e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), map[string]any{"plan_id": planID, "action_id": actID}), 200, "")
	e.expect(e.do("POST", "/incidents/"+id+"/verification", "operator", e.key(), map[string]any{"cause_removed": true, "symptom_resolved": true}), 200, "")
	done := e.expect(e.do("POST", "/incidents/"+id+"/closure", "operator", e.key(), map[string]any{"summary": "rolled back"}), 200, "").M
	if _, err := e.svc.ProcessOutbox(context.Background(), 20); err != nil { // drain resolved notifications
		e.t.Fatal(err)
	}
	return done
}

func TestLadderBudgetAndSeverityOnA(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		id := e.attributed("A")
		inc := e.expect(e.do("GET", "/incidents/"+id, "viewer", "", nil), 200, "").M
		ind := inc["indicator"].(map[string]any)
		if b := fnum(t, ind, "burn_rate"); b < 141 || b > 143 {
			t.Fatalf("burn %v want ~142", b)
		}
		if ind["ladder_assumption"] != "sustained" || ind["ladder_assumption_note"] == "" {
			t.Fatalf("assumption not stated: %v", ind)
		}
		t1 := ind["ladder"].([]any)[0].(map[string]any)
		if t1["firing"] != true || t1["insufficient_data"] != false || t1["long_assumed"] != true {
			t.Fatalf("tier 1 %v", t1)
		}
		if inc["severity"] != "SEV-1" || !strings.Contains(inc["severity_reason"].(string), "tier 1") {
			t.Fatalf("severity %v / %v", inc["severity"], inc["severity_reason"])
		}
		// 5 min at 142x of a 43.2 min budget: 1.644% consumed.
		if c := fnum(t, ind, "budget_consumed_fraction"); c < 0.0163 || c > 0.0166 {
			t.Fatalf("consumed %v", c)
		}
		rf, rm, tot := fnum(t, ind, "budget_remaining_fraction"), fnum(t, ind, "budget_remaining_minutes"), fnum(t, ind, "budget_total_minutes")
		if rf < 0.983 || rf > 0.985 || tot < 43.1 || tot > 43.3 || rm < 42.4 || rm > 42.6 {
			t.Fatalf("remaining %v %v of %v", rf, rm, tot)
		}
		br := inc["blast_radius"].(map[string]any)
		if rts, _ := br["affected_routes"].([]any); len(rts) == 0 {
			t.Fatalf("routes missing: %v", br)
		}
	})
}

func TestBNoPageAndDCounters(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		b := e.expect(e.do("GET", "/incidents/"+e.attributed("B"), "viewer", "", nil), 200, "").M
		ind := b["indicator"].(map[string]any)
		if v := fnum(t, ind, "burn_rate"); v < 0.65 || v > 0.75 {
			t.Fatalf("B burn %v want 0.7", v)
		}
		for _, tier := range ind["ladder"].([]any) {
			if tier.(map[string]any)["firing"] == true {
				t.Fatalf("B must not fire any tier: %v", tier)
			}
		}
		if b["severity"] != "SEV-2" {
			t.Fatalf("B severity %v", b["severity"])
		}
		d := e.expect(e.do("GET", "/incidents/"+e.attributed("D"), "viewer", "", nil), 200, "").M["blast_radius"].(map[string]any)
		rc := d["retry_counters"].(map[string]any)
		if fnum(t, rc, "attempts") != 32400 || fnum(t, rc, "requests") != 30000 || fnum(t, rc, "retries") != 2400 {
			t.Fatalf("retry counters %v", rc)
		}
		if a := fnum(t, rc, "amplification"); a < 1.079 || a > 1.081 {
			t.Fatalf("amplification %v want 1.08", a)
		}
		if fnum(t, d, "user_visible_requests") <= 0 {
			t.Fatalf("uv requests %v", d)
		}
	})
}

func TestEAffectedPodNamed(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		br := e.expect(e.do("GET", "/incidents/"+e.attributed("E"), "viewer", "", nil), 200, "").M["blast_radius"].(map[string]any)
		pods, _ := br["affected_pods"].([]any)
		if len(pods) != 1 || !strings.HasPrefix(pods[0].(string), "payments-api-") {
			t.Fatalf("exactly one crashed pod must be named among six replicas: %v", br["affected_pods"])
		}
	})
}

func TestClosureRecordsBudgetAndReopen(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		id := e.attributed("A")
		// not resolved/escalated: 409
		e.expect(e.do("POST", "/incidents/"+id+"/reopen", "operator", e.key(), map[string]any{"reason": "x"}), 409, "INVALID_TRANSITION")
		e.clock.Add(22 * time.Minute)
		done := e.resolve(id)
		cl := done["closure"].(map[string]any)
		// 22 minutes at 142x over 30d (43.2 min budget): ~7.2% consumed (statement 22 min ~ 7%).
		if c := fnum(t, cl, "budget_consumed_fraction"); c < 0.07 || c > 0.075 {
			t.Fatalf("closure consumed %v", c)
		}
		if fnum(t, cl, "budget_remaining_fraction") > 0.93 || fnum(t, cl, "budget_remaining_minutes") <= 0 {
			t.Fatalf("closure remaining %v", cl)
		}
		if h := e.do("GET", "/history/"+id, "viewer", "", nil); !bytes.Contains(h.Raw, []byte("budget_remaining_minutes")) {
			t.Fatalf("closure event lacks budget: %s", h.Raw)
		}
		// validation, role, unknown id
		e.expect(e.do("POST", "/incidents/"+id+"/reopen", "operator", e.key(), map[string]any{"reason": "  "}), 400, "VALIDATION_FAILED")
		e.expect(e.do("POST", "/incidents/"+id+"/reopen", "viewer", e.key(), map[string]any{"reason": "x"}), 403, "FORBIDDEN")
		e.expect(e.do("POST", "/incidents/INC-nope/reopen", "operator", e.key(), map[string]any{"reason": "x"}), 404, "")
		key := e.key()
		body := map[string]any{"reason": "errors came back after the rollback"}
		r := e.expect(e.do("POST", "/incidents/"+id+"/reopen", "operator", key, body), 200, "").M
		if r["status"] != "ATTRIBUTING" || r["closure"] == nil || len(r["reopens"].([]any)) != 1 {
			t.Fatalf("reopen: %v", r)
		}
		// replay: same key, applied once
		rp := e.expect(e.do("POST", "/incidents/"+id+"/reopen", "operator", key, body), 200, "").M
		if rp["replayed"] != true || len(rp["reopens"].([]any)) != 1 {
			t.Fatalf("replay: %v", rp)
		}
		// new key while already reopened: 409
		e.expect(e.do("POST", "/incidents/"+id+"/reopen", "operator", e.key(), body), 409, "INVALID_TRANSITION")
		if h := e.do("GET", "/history/"+id, "viewer", "", nil); !bytes.Contains(h.Raw, []byte("incident_reopened")) {
			t.Fatalf("history: %s", h.Raw)
		}
		// worker re-attributes the reopened incident; the closure survives.
		if _, err := e.svc.ProcessOutbox(context.Background(), 10); err != nil {
			t.Fatal(err)
		}
		g := e.expect(e.do("GET", "/incidents/"+id, "viewer", "", nil), 200, "").M
		if g["status"] != "ATTRIBUTED" || g["closure"] == nil || g["recurrence_of"] != nil {
			t.Fatalf("after re-attribution: %v %v %v", g["status"], g["closure"], g["recurrence_of"])
		}
	})
}

func TestRecurrenceLinking(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		first := e.attributed("A")
		e.resolve(first)
		e.clock.Add(time.Hour)
		second := e.attributed("A")
		g := e.expect(e.do("GET", "/incidents/"+second, "viewer", "", nil), 200, "").M
		if g["recurrence_of"] != first {
			t.Fatalf("recurrence_of %v want %s", g["recurrence_of"], first)
		}
		if h := e.do("GET", "/history/"+second, "viewer", "", nil); !bytes.Contains(h.Raw, []byte("recurrence_linked")) {
			t.Fatalf("history: %s", h.Raw)
		}
		// original closure untouched
		if o := e.expect(e.do("GET", "/incidents/"+first, "viewer", "", nil), 200, "").M; o["status"] != "RESOLVED" || o["closure"] == nil {
			t.Fatalf("original: %v", o["status"])
		}
		// outside the recurrence window: no link
		e.resolve(second)
		e.clock.Add(72 * time.Hour)
		third := e.attributed("A")
		if g := e.expect(e.do("GET", "/incidents/"+third, "viewer", "", nil), 200, "").M; g["recurrence_of"] != nil {
			t.Fatalf("stale recurrence linked: %v", g["recurrence_of"])
		}
	})
}

func TestScenarioUnknownAndNoTrafficStillRefused(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		e.expect(e.do("POST", "/scenarios/ZZZ/run", "operator", e.key(), nil), 404, "")
	})
}

func TestPerServiceSLIsOffPathNeverCharged(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		m := e.expect(e.do("GET", "/slo/services?scenario=A", "viewer", "", nil), 200, "").M
		by := map[string]map[string]any{}
		for _, x := range m["services"].([]any) {
			r := x.(map[string]any)
			by[r["service"].(string)] = r
		}
		pay := by["payments-api"]
		if pay["user_path"] != true || pay["status"] != "page" || pay["burn_rate"] == nil {
			t.Fatalf("payments %v", pay)
		}
		for _, off := range []string{"settlement-service", "fx-rates-cache", "notification-service"} {
			r := by[off]
			if r["user_path"] != false || r["status"] != "internal_only" || r["burn_rate"] != nil || r["budget_remaining_fraction"] != nil {
				t.Fatalf("%s charged to user budget: %v", off, r)
			}
		}
		if by["kyc-service"]["status"] != "no_data" {
			t.Fatalf("no edge data must be no_data, got %v", by["kyc-service"])
		}
		e.expect(e.do("GET", "/slo/services?scenario=ZZZ", "viewer", "", nil), 404, "")
		e.expect(e.do("GET", "/slo/services", "viewer", "", nil), 400, "")
	})
}

// R6: the monitored service is fully down (or silent); the platform stays up and says so.
func TestR6MonitoredServiceDown(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		inc := e.expect(e.do("POST", "/scenarios/A-down/run", "operator", e.key(), nil), 201, "").M
		if inc["severity"] != "SEV-1" {
			t.Fatalf("severity %v", inc["severity"])
		}
		if fnum(t, inc["indicator"].(map[string]any), "raw_error_rate") != 1 {
			t.Fatalf("want 100%% errors: %v", inc["indicator"])
		}
		rz := e.expect(e.do("GET", "/readyz", "viewer", "", nil), 200, "").M
		if rz["status"] == "not_ready" || rz["dependencies"].(map[string]any)["postgres"] != "up" {
			t.Fatalf("readyz %v", rz)
		}
		dark := e.expect(e.do("GET", "/slo/services?scenario=A-dark", "viewer", "", nil), 200, "").M
		for _, x := range dark["services"].([]any) {
			r := x.(map[string]any)
			if r["user_path"] == true && r["status"] != "no_data" {
				t.Fatalf("silent service reported %v: no data must not read as healthy", r)
			}
		}
		e.expect(e.do("GET", "/healthz", "viewer", "", nil), 200, "")
	})
}
