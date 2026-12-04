package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/app"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

const fx = "../../../../fixtures/corrected"

// scripted is a model whose n-th choice comes from f.
type scripted struct {
	mu sync.Mutex
	n  int
	f  func(n int, t ports.AgentTurn) (ports.AgentDecision, error)
}

func (s *scripted) Next(_ context.Context, t ports.AgentTurn) (ports.AgentDecision, error) {
	s.mu.Lock()
	n := s.n
	s.n++
	s.mu.Unlock()
	return s.f(n, t)
}

func call(tool, args string, tokens int) ports.AgentDecision {
	return ports.AgentDecision{Tool: tool, Args: json.RawMessage(args), Tokens: tokens}
}

func agentEnv(t *testing.T, m ports.AgentModel, tweak func(*app.Policy)) *env {
	return newEnvWith(t, nil, fx, m, tweak)
}

func (e *env) run(id, key string) resp {
	return e.do("POST", "/incidents/"+id+"/agent/run", "operator", key, nil)
}

func (e *env) setAut(id, level string) {
	e.t.Helper()
	e.expect(e.do("PATCH", "/incidents/"+id+"/autonomy", "approver", e.key(), map[string]any{"autonomy": level, "reason": "test"}), 200, "")
}

func (e *env) traj(id string) []domain.TrajectoryStep {
	e.t.Helper()
	r := e.expect(e.do("GET", "/incidents/"+id+"/trajectory", "viewer", "", nil), 200, "")
	var out []domain.TrajectoryStep
	if err := json.Unmarshal(r.Raw, &out); err != nil {
		e.t.Fatal(err)
	}
	return out
}

func (e *env) events(id, typ string) []domain.HistoryEvent {
	e.t.Helper()
	h, err := e.svc.History(context.Background(), id)
	if err != nil {
		e.t.Fatal(err)
	}
	var out []domain.HistoryEvent
	for _, x := range h {
		if x.Type == typ {
			out = append(out, x)
		}
	}
	return out
}

func (e *env) status(id string) string {
	return e.do("GET", "/incidents/"+id, "viewer", "", nil).M["status"].(string)
}

func tools(steps []domain.TrajectoryStep) []string {
	var out []string
	for _, s := range steps {
		if s.Status != domain.StepReserved {
			out = append(out, s.Tool+":"+s.Status)
		}
	}
	return out
}

func TestAgentFallbackL1OnlySuggests(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := agentEnv(t, nil, nil)
		id := e.attributed("D")
		r := e.expect(e.run(id, "loop-1"), 200, "")
		if r.M["outcome"] != "suggest_only" {
			t.Fatalf("%s", r.Raw)
		}
		if e.status(id) != "AWAITING_APPROVAL" || e.sim.Applied() != 0 {
			t.Fatalf("status %s applied %d", e.status(id), e.sim.Applied())
		}
		st := e.traj(id)
		if len(st) != 4 || st[0].Tool != domain.ToolQueryIndicator || st[3].Tool != domain.ToolProposePlan {
			t.Fatalf("trajectory %v", tools(st))
		}
		for _, s := range st {
			if s.ArgsHash == "" || s.LoopID != "loop-1" || s.ResultSummary == "" || s.At.IsZero() {
				t.Fatalf("step incomplete: %+v", s)
			}
		}
		e.expect(e.do("GET", "/incidents/INC-999/trajectory", "viewer", "", nil), 404, "NOT_FOUND")
		// replay: same loop id returns the stored outcome, runs nothing
		rp := e.expect(e.run(id, "loop-1"), 200, "")
		if rp.M["replayed"] != true || len(e.traj(id)) != 4 {
			t.Fatalf("replay %s", rp.Raw)
		}
		e.expect(e.do("POST", "/incidents/"+id+"/agent/run", "viewer", "loop-v", nil), 403, "FORBIDDEN")
		e.expect(e.do("POST", "/incidents/"+id+"/agent/run", "operator", "", nil), 400, "VALIDATION_FAILED")
	})
}

func TestAgentL3AutoExecutesOnlyLowBlastAction(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := agentEnv(t, nil, nil)
		id := e.attributed("D")
		e.setAut(id, "L3")
		r := e.expect(e.run(id, "loop-1"), 200, "")
		if r.M["outcome"] != "done" || e.sim.Applied() != 1 {
			t.Fatalf("%s applied=%d", r.Raw, e.sim.Applied())
		}
		inc := e.do("GET", "/incidents/"+id, "viewer", "", nil)
		if inc.M["status"] != "VERIFYING" || inc.M["verification"] == nil {
			t.Fatalf("incident %s", inc.Raw)
		}
		acts := inc.M["plans"].([]any)[0].(map[string]any)["actions"].([]any)
		if acts[0].(map[string]any)["kind"] != "retry_backoff" || acts[0].(map[string]any)["state"] != "executed" {
			t.Fatalf("first action %v", acts[0])
		}
		for _, a := range acts[1:] {
			if a.(map[string]any)["state"] != "proposed" {
				t.Fatalf("a riskier action moved: %v", a)
			}
		}
		e.expect(e.do("POST", "/incidents/"+id+"/closure", "operator", e.key(), map[string]any{"summary": "ok"}), 200, "") // closure stays human
	})
}

func TestAgentL2HoldsThenL3ExecutesAfterOperatorRaises(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := agentEnv(t, nil, nil)
		id := e.attributed("D")
		e.setAut(id, "L2")
		r := e.expect(e.run(id, "loop-a"), 200, "")
		if r.M["outcome"] != "awaiting_approval" || e.sim.Applied() != 0 {
			t.Fatalf("%s", r.Raw)
		}
		e.setAut(id, "L3")
		r = e.expect(e.run(id, "loop-b"), 200, "")
		if r.M["outcome"] != "done" || e.sim.Applied() != 1 {
			t.Fatalf("%s applied=%d", r.Raw, e.sim.Applied())
		}
		if n := len(e.events(id, domain.EvAutonomyChanged)); n != 2 {
			t.Fatalf("autonomy_changed events %d", n)
		}
	})
}

func TestSetAutonomyRules(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := agentEnv(t, nil, func(p *app.Policy) { p.MaxAutonomy = domain.L2 })
		id := e.attributed("D")
		body := map[string]any{"autonomy": "L2", "reason": "ok"}
		e.expect(e.do("PATCH", "/incidents/"+id+"/autonomy", "operator", e.key(), body), 403, "FORBIDDEN")
		e.expect(e.do("PATCH", "/incidents/"+id+"/autonomy", "approver", e.key(), map[string]any{"autonomy": "L2"}), 400, "VALIDATION_FAILED")
		e.expect(e.do("PATCH", "/incidents/"+id+"/autonomy", "approver", e.key(), map[string]any{"autonomy": "L9", "reason": "x"}), 400, "VALIDATION_FAILED")
		r := e.expect(e.do("PATCH", "/incidents/"+id+"/autonomy", "approver", e.key(), map[string]any{"autonomy": "L3", "reason": "x"}), 400, "VALIDATION_FAILED")
		if r.M["fields"].(map[string]any)["autonomy"] == nil {
			t.Fatal("ceiling not named")
		}
		e.expect(e.do("PATCH", "/incidents/INC-999/autonomy", "approver", e.key(), body), 404, "NOT_FOUND")
		k := e.key()
		e.expect(e.do("PATCH", "/incidents/"+id+"/autonomy", "approver", k, body), 200, "")
		if rp := e.expect(e.do("PATCH", "/incidents/"+id+"/autonomy", "approver", k, body), 200, ""); rp.M["replayed"] != true {
			t.Fatal("not replayed")
		}
		if ev := e.events(id, domain.EvAutonomyChanged); len(ev) != 1 || ev[0].Payload["from"] != "L1" || ev[0].Payload["to"] != "L2" {
			t.Fatalf("history %v", ev)
		}
		// the agent itself can never change autonomy
		if _, err := e.svc.SetAutonomy(context.Background(), app.Actor{Name: "agent-loop", Role: "admin"}, "ka", id, app.AutonomyReq{Autonomy: domain.L1, Reason: "x"}); err == nil {
			t.Fatal("agent changed autonomy")
		}
		// kill switch pins L0
		e.expect(e.do("POST", "/control/kill-switch", "admin", e.key(), map[string]any{"engaged": true, "reason": "drill"}), 200, "")
		e.expect(e.do("PATCH", "/incidents/"+id+"/autonomy", "approver", e.key(), map[string]any{"autonomy": "L2", "reason": "x"}), 400, "VALIDATION_FAILED")
		e.expect(e.do("PATCH", "/incidents/"+id+"/autonomy", "approver", e.key(), map[string]any{"autonomy": "L0", "reason": "x"}), 200, "")
	})
}

func TestAgentL3RefusesRiskyActionButHumanStillCan(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		var planID, actID string
		m := &scripted{f: func(n int, t ports.AgentTurn) (ports.AgentDecision, error) {
			switch n {
			case 0:
				return call(domain.ToolProposePlan, `{}`, 10), nil
			case 1:
				planID, actID = rollback(map[string]any{"plans": planJSON(t.Incident)})
				return call(domain.ToolExecuteAction, `{"plan_id":"`+planID+`","action_id":"`+actID+`"}`, 10), nil
			}
			return call(domain.ToolRequestApproval, `{"plan_id":"`+planID+`","action_id":"`+actID+`","reason":"risky"}`, 1), nil
		}}
		e := agentEnv(t, m, nil)
		id := e.attributed("D")
		e.setAut(id, "L3")
		e.expect(e.run(id, "loop-1"), 200, "")
		st := e.traj(id)
		var exec domain.TrajectoryStep
		for _, s := range st {
			if s.Tool == domain.ToolExecuteAction {
				exec = s
			}
		}
		if exec.Status != domain.StepRejected || exec.Guard != domain.GuardAgentScope || e.sim.Applied() != 0 {
			t.Fatalf("exec step %+v applied=%d", exec, e.sim.Applied())
		}
		// the action is untouched, so a human approval and a human execution still work
		e.expect(e.do("POST", "/incidents/"+id+"/approvals", "approver", e.key(), map[string]any{"plan_id": planID, "action_id": actID, "decision": "approve", "reason": "ok"}), 200, "")
		e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), map[string]any{"plan_id": planID, "action_id": actID}), 200, "")
	})
}

func planJSON(inc domain.Incident) []any {
	b, _ := json.Marshal(inc.Plans)
	var out []any
	_ = json.Unmarshal(b, &out)
	return out
}

func TestAgentBudgetExhaustionEachKind(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		cases := []struct {
			name  string
			kind  string
			tweak func(*app.Policy)
			model func(e **env) ports.AgentModel
			setup func(e *env, id string)
		}{
			{"tool_calls", domain.BudgetToolCalls, func(p *app.Policy) { p.Budgets.MaxToolCalls = 2 }, nil, nil},
			{"steps", domain.BudgetSteps, func(p *app.Policy) { p.Budgets.MaxSteps = 1 }, nil, nil},
			{"tokens", domain.BudgetTokens, func(p *app.Policy) { p.Budgets.MaxTokens = 100 }, func(**env) ports.AgentModel {
				return &scripted{f: func(int, ports.AgentTurn) (ports.AgentDecision, error) {
					return call(domain.ToolQueryIndicator, `{}`, 60), nil
				}}
			}, nil},
			{"wall_clock", domain.BudgetWallClock, nil, func(e **env) ports.AgentModel {
				return &scripted{f: func(int, ports.AgentTurn) (ports.AgentDecision, error) {
					(*e).clock.Add(10 * time.Minute)
					return call(domain.ToolQueryIndicator, `{}`, 1), nil
				}}
			}, nil},
			{"zero_budget_fails_closed", domain.BudgetToolCalls, func(p *app.Policy) { p.Budgets.MaxToolCalls = 0 }, nil, nil},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				var e *env
				var m ports.AgentModel
				if c.model != nil {
					m = c.model(&e)
				}
				e = agentEnv(t, m, c.tweak)
				id := e.attributed("D")
				r := e.expect(e.run(id, "loop-1"), 200, "")
				if r.M["outcome"] != "escalated" {
					t.Fatalf("%s", r.Raw)
				}
				ev := e.events(id, domain.EvAgentBudgetExhausted)
				if len(ev) != 1 || ev[0].Payload["kind"] != c.kind {
					t.Fatalf("events %+v", ev)
				}
				if e.status(id) != "ESCALATED" || len(e.events(id, domain.EvIncidentEscalated)) != 1 {
					t.Fatalf("status %s", e.status(id))
				}
			})
		}
	})
}

func TestAgentActionsPerHourBudgetPerIncidentAndGlobal(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := agentEnv(t, nil, func(p *app.Policy) { p.Budgets.MaxActionsPerHour = 1 })
		a, b, c := e.attributed("D"), e.attributed("D"), e.attributed("D")
		e.setAut(a, "L3")
		e.setAut(b, "L3")
		if r := e.expect(e.run(a, "loop-a"), 200, ""); r.M["outcome"] != "done" {
			t.Fatalf("%s", r.Raw)
		}
		r := e.expect(e.run(b, "loop-b"), 200, "") // global limit reached by incident a
		if r.M["outcome"] != "escalated" || e.sim.Applied() != 1 {
			t.Fatalf("%s applied=%d", r.Raw, e.sim.Applied())
		}
		if ev := e.events(b, domain.EvAgentBudgetExhausted); len(ev) != 1 || ev[0].Payload["kind"] != domain.BudgetActionsHour {
			t.Fatalf("%+v", ev)
		}
		e.clock.Add(61 * time.Minute) // the window slides
		e.setAut(c, "L3")
		if r := e.expect(e.run(c, "loop-c"), 200, ""); r.M["outcome"] != "done" {
			t.Fatalf("%s", r.Raw)
		}
	})
}

func TestAgentKillSwitchMidLoop(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		var e *env
		m := &scripted{f: func(n int, t ports.AgentTurn) (ports.AgentDecision, error) {
			switch n {
			case 0:
				return call(domain.ToolProposePlan, `{}`, 1), nil
			case 1: // the operator hits the kill switch while the model is thinking, then the model tries to act
				if _, err := e.svc.KillSwitch(context.Background(), app.Actor{Name: "root", Role: "admin"}, "ks1", app.KillSwitchReq{Engaged: ptr(true), Reason: "drill"}); err != nil {
					panic(err)
				}
				planID, actID := rollback(map[string]any{"plans": planJSON(t.Incident)})
				return call(domain.ToolExecuteAction, `{"plan_id":"`+planID+`","action_id":"`+actID+`"}`, 1), nil
			}
			return call(domain.ToolQueryIndicator, `{}`, 1), nil
		}}
		e = agentEnv(t, m, nil)
		id := e.attributed("D")
		e.setAut(id, "L3")
		r := e.expect(e.run(id, "loop-1"), 200, "")
		if r.M["outcome"] != "halted" || e.sim.Applied() != 0 {
			t.Fatalf("%s", r.Raw)
		}
		var guard string
		for _, s := range e.traj(id) {
			if s.Tool == domain.ToolExecuteAction {
				guard = s.Guard
			}
		}
		if guard != domain.GuardKillSwitch || len(e.events(id, domain.EvAgentHalted)) != 1 {
			t.Fatalf("guard %q", guard)
		}
	})
}

func TestAgentTakeoverMidLoopAndExecuteEnforcement(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		var e *env
		m := &scripted{f: func(n int, t ports.AgentTurn) (ports.AgentDecision, error) {
			if n == 0 {
				return call(domain.ToolProposePlan, `{}`, 1), nil
			}
			if n == 1 {
				if _, err := e.svc.Takeover(context.Background(), app.Actor{Name: "op", Role: "operator"}, "tk1", t.Incident.ID, app.TakeoverReq{}); err != nil {
					panic(err)
				}
				planID, actID := rollback(map[string]any{"plans": planJSON(t.Incident)})
				return call(domain.ToolExecuteAction, `{"plan_id":"`+planID+`","action_id":"`+actID+`"}`, 1), nil
			}
			return call(domain.ToolQueryIndicator, `{}`, 1), nil
		}}
		e = agentEnv(t, m, nil)
		id := e.attributed("D")
		e.setAut(id, "L3")
		r := e.expect(e.run(id, "loop-1"), 200, "")
		if r.M["outcome"] != "halted" || e.sim.Applied() != 0 {
			t.Fatalf("%s", r.Raw)
		}
		var guard string
		for _, s := range e.traj(id) {
			if s.Tool == domain.ToolExecuteAction {
				guard = s.Guard
			}
		}
		if guard != domain.GuardTakeover {
			t.Fatalf("guard %q", guard)
		}
		// Execute itself refuses the agent at L0 even if called directly, even with a human approval...
		inc, _ := e.svc.Incident(context.Background(), id)
		planID, actID := rollback(map[string]any{"plans": planJSON(inc)})
		e.expect(e.do("POST", "/incidents/"+id+"/approvals", "approver", e.key(), map[string]any{"plan_id": planID, "action_id": actID, "decision": "approve", "reason": "ok"}), 200, "")
		if _, err := e.svc.Execute(context.Background(), app.Actor{Name: "agent-loop", Role: "operator"}, "direct", id, app.ActionReq{PlanID: planID, ActionID: actID}); err == nil || e.sim.Applied() != 0 {
			t.Fatalf("agent executed at L0: %v", err)
		}
		// ...while the human who took over still can, with approval.
		e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), map[string]any{"plan_id": planID, "action_id": actID}), 200, "")
		if e.sim.Applied() != 1 {
			t.Fatal("human execution did not run")
		}
	})
}

func TestAgentMalformedAndUnknownToolCalls(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		bad := []ports.AgentDecision{
			call("rm_rf", `{}`, 1), // not in the allowlist
			call("", `{}`, 1),      // empty tool
			call(domain.ToolExecuteAction, `{"plan_id":5,"action_id":"x"}`, 1),          // wrong type
			call(domain.ToolExecuteAction, `{"plan_id":"p","action_id":"a","x":1}`, 1),  // unknown field
			call(domain.ToolExecuteAction, `not json`, 1),                               // not JSON
			call(domain.ToolExecuteAction, `{}`, 1),                                     // missing required
			call(domain.ToolListChanges, `{"limit":9999}`, 1),                           // out of range
			call(domain.ToolVerify, `{"cause_removed":true}`, 1),                        // missing required
			call(domain.ToolQueryIndicator, `{"x":1}`, 1),                               // extra field
			call(domain.ToolExecuteAction, `{"plan_id":"PLAN-404","action_id":"A"}`, 1), // unknown id
		}
		m := &scripted{f: func(n int, _ ports.AgentTurn) (ports.AgentDecision, error) {
			if n < len(bad) {
				return bad[n], nil
			}
			return call(domain.ToolQueryIndicator, `{}`, 1), nil
		}}
		e := agentEnv(t, m, func(p *app.Policy) { p.Budgets.MaxToolCalls = len(bad) })
		id := e.attributed("D")
		e.setAut(id, "L3")
		r := e.expect(e.run(id, "loop-1"), 200, "")
		if r.M["outcome"] != "escalated" || e.sim.Applied() != 0 {
			t.Fatalf("%s", r.Raw)
		}
		st := e.traj(id)
		if len(st) != len(bad)+1 || st[len(bad)].Guard != domain.GuardBudget { // + the recorded budget stop
			t.Fatalf("steps %d", len(st))
		}
		if st[0].Guard != domain.GuardUnknownTool || st[1].Guard != domain.GuardUnknownTool {
			t.Fatalf("unknown tool: %+v", st[:2])
		}
		for i := 2; i < len(bad)-1; i++ {
			if st[i].Status != domain.StepRejected || st[i].Guard != domain.GuardInvalidArgs {
				t.Fatalf("step %d: %+v", i, st[i])
			}
		}
		if last := st[len(bad)-1]; last.Status == domain.StepOK {
			t.Fatalf("unknown plan id accepted: %+v", last)
		}
	})
}

func TestAgentModelDownFallsBackToPolicy(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		m := &scripted{f: func(int, ports.AgentTurn) (ports.AgentDecision, error) {
			return ports.AgentDecision{}, errors.New("llm down")
		}}
		e := agentEnv(t, m, nil)
		id := e.attributed("D")
		r := e.expect(e.run(id, "loop-1"), 200, "")
		if r.M["outcome"] != "suggest_only" || len(e.traj(id)) != 4 {
			t.Fatalf("%s", r.Raw)
		}
	})
}

func TestAgentConcurrentLoopsOnOneIncidentOneWins(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		entered, release := make(chan struct{}), make(chan struct{})
		var once sync.Once
		m := &scripted{f: func(n int, _ ports.AgentTurn) (ports.AgentDecision, error) {
			once.Do(func() { close(entered) })
			<-release
			return call(domain.ToolQueryIndicator, `{}`, 1), nil
		}}
		e := agentEnv(t, m, func(p *app.Policy) { p.Budgets.MaxToolCalls = 1 })
		id := e.attributed("D")
		done := make(chan resp)
		go func() { done <- e.run(id, "loop-a") }()
		<-entered
		e.expect(e.run(id, "loop-b"), 409, "INVALID_TRANSITION")
		close(release)
		if r := <-done; r.Code != 200 {
			t.Fatalf("winner %d %s", r.Code, r.Raw)
		}
		// the lease is released: a later loop runs
		if r := e.run(id, "loop-c"); r.Code != 200 {
			t.Fatalf("after release %d %s", r.Code, r.Raw)
		}
		for _, s := range e.traj(id) {
			if s.LoopID == "loop-b" {
				t.Fatal("loser recorded steps")
			}
		}
	})
}

func TestAgentStepsAreMeasured(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := agentEnv(t, nil, nil)
		id := e.attributed("D")
		e.expect(e.run(id, "loop-1"), 200, "")
		m := e.do("GET", "/metrics", "viewer", "", nil)
		if !containsAll(string(m.Raw), `cha_agent_steps_total{outcome="ok",tool="propose_plan"}`, `stage="agent_query_indicator"`) {
			t.Fatalf("metrics missing agent series")
		}
	})
}

func containsAll(s string, subs ...string) bool {
	for _, x := range subs {
		if !contains(s, x) {
			return false
		}
	}
	return true
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func ptr[T any](v T) *T { return &v }
