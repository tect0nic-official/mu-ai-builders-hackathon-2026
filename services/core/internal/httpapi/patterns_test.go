package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

// checkRebuild asserts GET /incidents/{id}/rebuild reports rebuilt == stored.
func (e *env) checkRebuild(id, step string) {
	e.t.Helper()
	r := e.expect(e.do("GET", "/incidents/"+id+"/rebuild", "viewer", "", nil), 200, "")
	if r.M["consistent"] != true {
		e.t.Fatalf("%s after %s: rebuilt != stored: diff=%v\nrebuilt=%v\nstored=%v", id, step, r.M["diff"], r.M["rebuilt"], r.M["stored"])
	}
}

// TestRebuildMatchesStoredStateAcrossAllScenarios replays the event history of every A-H incident
// after each lifecycle step and requires the rebuilt state to equal the stored state.
func TestRebuildMatchesStoredStateAcrossAllScenarios(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		for _, sc := range []string{"A", "B", "C", "D", "E", "F", "G", "H"} {
			t.Run(sc, func(t *testing.T) {
				e := newEnv(t, nil)
				id := e.attributed(sc)
				e.checkRebuild(id, "attribute")
				if e.do("GET", "/incidents/"+id, "viewer", "", nil).M["status"] == "NEEDS_REVIEW" {
					e.do("POST", "/incidents/"+id+"/attribution", "operator", e.key(), map[string]any{"decision": "correct", "reason": "operator found it",
						"correction": map[string]any{"object_kind": "DestinationRule", "object_name": "ledger-service", "field": "trafficPolicy.connectionPool.tcp.maxConnections", "confidence": "medium"}})
					e.checkRebuild(id, "human attribution")
				}
				pl := e.do("POST", "/incidents/"+id+"/plans", "operator", e.key(), nil)
				e.checkRebuild(id, "plan")
				if pl.Code != 201 {
					return
				}
				planID, actID := rollback(pl.M)
				e.do("POST", "/incidents/"+id+"/approvals", "approver", e.key(), map[string]any{"plan_id": planID, "action_id": actID, "decision": "approve", "reason": "ok"})
				e.checkRebuild(id, "approval")
				e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), map[string]any{"plan_id": planID, "action_id": actID})
				e.checkRebuild(id, "action")
				e.do("POST", "/incidents/"+id+"/verification", "operator", e.key(), map[string]any{"cause_removed": true, "symptom_resolved": true, "notes": "ok"})
				e.checkRebuild(id, "verification")
				e.do("POST", "/incidents/"+id+"/closure", "operator", e.key(), map[string]any{"summary": "done"})
				e.checkRebuild(id, "closure")
				e.do("POST", "/incidents/"+id+"/reopen", "operator", e.key(), map[string]any{"reason": "regressed"})
				e.checkRebuild(id, "reopen")
			})
		}
	})
}

func TestRebuildUnknownIncident404(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		e.expect(e.do("GET", "/incidents/INC-nope/rebuild", "viewer", "", nil), 404, "")
	})
}

type recNotifier struct {
	mu   sync.Mutex
	subj []string
}

func (r *recNotifier) Notify(_ context.Context, subject, _ string) error {
	r.mu.Lock()
	r.subj = append(r.subj, subject)
	r.mu.Unlock()
	return nil
}

// TestDomainEventsReachSubscribers drives a lifecycle and checks the bus delivered every event type
// to the notifier and that the app layer (not a stage) did the publishing.
func TestDomainEventsReachSubscribers(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		n := &recNotifier{}
		testNotifier = n
		defer func() { testNotifier = nil }()
		e := newEnv(t, nil)
		var mu sync.Mutex
		seen := map[string]int{}
		e.svc.Bus().Subscribe(func(_ context.Context, ev domain.Event) { mu.Lock(); seen[ev.EventName()]++; mu.Unlock() })
		id := e.attributed("D")
		planID, actID := approveAndPlan(e, id)
		e.approve(id, planID, actID)
		e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), map[string]any{"plan_id": planID, "action_id": actID}), 200, "")
		for _, k := range []string{"stage_completed", "state_changed", "human_decision", "action_executed"} {
			if seen[k] == 0 {
				t.Errorf("event %s never published: %v", k, seen)
			}
		}
		joined := strings.Join(n.subj, "|")
		if !strings.Contains(joined, "action executed") {
			t.Fatalf("notifier saw %v", n.subj)
		}
		if m := e.do("GET", "/metrics", "viewer", "", nil); !strings.Contains(string(m.Raw), `cha_domain_events_total{event="state_changed"}`) {
			t.Fatal("metrics subscriber did not count events")
		}
	})
}

// TestSafetyGateStopRecordsStageStopped: a refused action stops the chain at safety_gate with a reason.
func TestSafetyGateStopRecordsStageStopped(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		id := e.attributed("G")
		planID, actID := approveAndPlan(e, id)
		e.approve(id, planID, actID)
		e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), map[string]any{"plan_id": planID, "action_id": actID}), 409, "INVALID_TRANSITION")
		h := e.do("GET", "/history/"+id, "viewer", "", nil)
		var evs []domain.HistoryEvent
		_ = json.Unmarshal(h.Raw, &evs)
		for _, ev := range evs {
			if ev.Type == "stage_stopped" && ev.Payload["stage"] == "safety_gate" && fmt.Sprint(ev.Payload["reason"]) != "" {
				return
			}
		}
		t.Fatalf("no stage_stopped{safety_gate} in history: %s", h.Raw)
	})
}

// TestIndicatorExclusionExplanations: each exclusion carries a plain-text explanation (additive field).
func TestIndicatorExclusionExplanations(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		r := e.expect(e.do("GET", "/observations?scenario=A", "viewer", "", nil), 200, "")
		excl, _ := r.M["exclusions"].([]any)
		if len(excl) == 0 {
			t.Fatalf("no exclusions: %s", r.Raw)
		}
		var canary bool
		for _, x := range excl {
			m := x.(map[string]any)
			ex, _ := m["explanation"].(string)
			if ex == "" {
				t.Fatalf("exclusion without explanation: %v", m)
			}
			if strings.Contains(ex, "rollout = canary") && strings.HasPrefix(ex, "removed ") {
				canary = true
			}
		}
		if !canary {
			t.Fatalf("no canary explanation: %s", r.Raw)
		}
	})
}
