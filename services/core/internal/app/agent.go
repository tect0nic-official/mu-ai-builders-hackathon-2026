package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// agentActor is the identity the loop acts under. isAgent() recognises the prefix, so the loop can
// never approve, close or change autonomy, and Execute applies the agent-only gate to it.
var agentActor = Actor{Name: "agent-loop", Role: "operator"}

// AgentInstrument is the optional metrics hook for loop steps (telemetry.Instr implements it).
type AgentInstrument interface {
	AgentStep(tool, outcome string)
	AgentExhausted(kind string)
}

// AgentRunReq is the body of POST /incidents/{id}/agent/run. The Idempotency-Key is the loop id.
type AgentRunReq struct{ Keyed }

// AgentRun is the outcome of one bounded loop.
type AgentRun struct {
	LoopID    string `json:"loop_id"`
	Outcome   string `json:"outcome"` // done | awaiting_approval | suggest_only | escalated | halted | nothing_to_do
	Reason    string `json:"reason"`
	Steps     int    `json:"steps"`
	ToolCalls int    `json:"tool_calls"`
	Tokens    int    `json:"tokens"`
}

var loopSeq atomic.Int64

// Trajectory returns every recorded agent step of an incident.
func (s *Service) Trajectory(ctx context.Context, id string) ([]domain.TrajectoryStep, error) {
	if err := s.prep(ctx, id); err != nil {
		return nil, err
	}
	return s.d.Store.Trajectory(ctx, id)
}

func argsHash(raw []byte) string {
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:8])
}

func (s *Service) agentStep(tool, outcome string) {
	if ai, ok := s.d.Instrument.(AgentInstrument); ok {
		ai.AgentStep(tool, outcome)
	}
}

// RunAgent runs the bounded agent loop once for an incident. The Idempotency-Key names the loop:
// replaying it returns the stored outcome without running anything. Only one loop may own an incident.
func (s *Service) RunAgent(ctx context.Context, a Actor, key, id string, req AgentRunReq) (Result, error) {
	f := map[string]string{}
	if key == "" {
		key = req.IdempotencyKey
	}
	validKey(key, f)
	if len(f) > 0 {
		return Result{}, &domain.ValidationError{Fields: f}
	}
	if err := s.prep(ctx, id); err != nil {
		return Result{}, err
	}
	if err := need(a, "operator"); err != nil {
		return Result{}, err
	}
	hist, err := s.d.Store.History(ctx, id)
	if err != nil {
		return Result{}, err
	}
	for _, e := range hist { // replay: the loop id is the idempotency key
		if e.Type == domain.EvAgentRun && e.Payload["loop_id"] == key {
			b, _ := json.Marshal(e.Payload)
			return Result{Status: 200, Body: b, Replayed: true}, nil
		}
	}
	holder := fmt.Sprintf("%s#%d", key, loopSeq.Add(1))
	ttl := s.d.Policy.Budgets.MaxWallClock + 10*time.Second
	got, err := s.d.Store.AcquireLease(ctx, "agent:"+id, holder, ttl)
	if err != nil {
		return Result{}, err
	}
	if !got {
		return Result{}, &Detailed{Err: &domain.InvalidTransitionError{}, Detail: "another agent loop is already running on this incident"}
	}
	defer func() { _, _ = s.d.Store.AcquireLease(context.WithoutCancel(ctx), "agent:"+id, holder, -time.Second) }()
	run, err := s.loop(ctx, id, key)
	if err != nil {
		return Result{}, err
	}
	b, _ := json.Marshal(run)
	return Result{Status: 200, Body: b}, nil
}

type loopState struct {
	id, loop         string
	seq, calls, toks int
	start            time.Time
	steps            []domain.TrajectoryStep
	planned          int
	asked            map[string]bool
}

func (s *Service) loop(ctx context.Context, id, loopID string) (AgentRun, error) {
	b := s.d.Policy.Budgets
	ls := &loopState{id: id, loop: loopID, start: s.now(), asked: map[string]bool{}}
	finish := func(outcome, reason string) (AgentRun, error) {
		r := AgentRun{LoopID: loopID, Outcome: outcome, Reason: reason, Steps: ls.seq, ToolCalls: ls.calls, Tokens: ls.toks}
		err := s.withRetry(ctx, id, func() error {
			return s.d.Store.InTx(ctx, func(tx ports.Tx) error {
				return s.hist(tx, id, domain.EvAgentRun, agentActor.Name, map[string]any{"loop_id": loopID, "outcome": outcome, "reason": reason, "steps": r.Steps, "tool_calls": r.ToolCalls, "tokens": r.Tokens})
			})
		})
		return r, err
	}
	exhaust := func(kind string, limit, used int64) (AgentRun, error) {
		if ai, ok := s.d.Instrument.(AgentInstrument); ok {
			ai.AgentExhausted(kind)
		}
		if err := s.saveStep(ctx, ls, domain.TrajectoryStep{Tool: "loop", Guard: domain.GuardBudget, Status: domain.StepRejected,
			ResultSummary: fmt.Sprintf("%s exhausted (limit %d, used %d); agent stopped and escalated", kind, limit, used)}); err != nil {
			return AgentRun{}, err
		}
		err := s.withRetry(ctx, id, func() error {
			return s.d.Store.InTx(ctx, func(tx ports.Tx) error {
				inc, err := tx.Incident(id)
				if err != nil {
					return err
				}
				if err := s.hist(tx, id, domain.EvAgentBudgetExhausted, agentActor.Name, map[string]any{"kind": kind, "limit": limit, "used": used, "loop_id": loopID}); err != nil {
					return err
				}
				if inc.Status != domain.StatusEscalated && domain.CanTransition(inc.Status, domain.StatusEscalated) {
					inc.Status = domain.StatusEscalated
					for pi := range inc.Plans {
						if inc.Plans[pi].Status == domain.PlanAwaitingApproval || inc.Plans[pi].Status == domain.PlanDraft || inc.Plans[pi].Status == domain.PlanApproved {
							inc.Plans[pi].Status = domain.PlanEscalated
						}
					}
					if err := s.hist(tx, id, domain.EvIncidentEscalated, "platform", map[string]any{"reason": "agent_budget_exhausted: " + kind, "loop_id": loopID}); err != nil {
						return err
					}
					if err := tx.Enqueue(ports.OutboxMessage{Aggregate: id, Topic: TopicEscalated, Payload: marshalJSON(map[string]string{"incident_id": id})}); err != nil {
						return err
					}
					return tx.SaveIncident(normalize(inc))
				}
				return nil
			})
		})
		if err != nil {
			return AgentRun{}, err
		}
		return finish("escalated", "agent_budget_exhausted: "+kind)
	}
	halt := func(reason string) (AgentRun, error) {
		if err := s.withRetry(ctx, id, func() error {
			return s.d.Store.InTx(ctx, func(tx ports.Tx) error {
				return s.hist(tx, id, domain.EvAgentHalted, agentActor.Name, map[string]any{"reason": reason, "loop_id": loopID})
			})
		}); err != nil {
			return AgentRun{}, err
		}
		return finish("halted", reason)
	}
	lctx, cancelAll := context.WithTimeout(ctx, max(b.MaxWallClock, time.Nanosecond))
	defer cancelAll()
	for {
		if b.MaxWallClock <= 0 || s.now().Sub(ls.start) >= b.MaxWallClock || lctx.Err() != nil {
			return exhaust(domain.BudgetWallClock, int64(b.MaxWallClock/time.Second), int64(s.now().Sub(ls.start)/time.Second))
		}
		if ls.seq >= b.MaxSteps {
			return exhaust(domain.BudgetSteps, int64(b.MaxSteps), int64(ls.seq))
		}
		inc, err := s.d.Store.Incident(ctx, id)
		if err != nil {
			return AgentRun{}, err
		}
		ctl, err := s.d.Store.Control(ctx)
		if err != nil {
			return AgentRun{}, err
		}
		if ctl.KillSwitch {
			return halt("kill_switch")
		}
		if domain.EffectiveAutonomy(inc.Autonomy, false) == domain.L0 {
			return halt("takeover: incident autonomy is L0")
		}
		if ls.calls >= b.MaxToolCalls {
			return exhaust(domain.BudgetToolCalls, int64(b.MaxToolCalls), int64(ls.calls))
		}
		if ls.toks >= b.MaxTokens {
			return exhaust(domain.BudgetTokens, int64(b.MaxTokens), int64(ls.toks))
		}
		tool, args, tokens, note, outcome, why := s.decide(lctx, inc, ls)
		if outcome != "" {
			return finish(outcome, why)
		}
		ls.toks += tokens
		if ls.toks > b.MaxTokens {
			return exhaust(domain.BudgetTokens, int64(b.MaxTokens), int64(ls.toks))
		}
		if n := b.MaxIdentical; n > 0 && ls.repeats(tool, args) >= n {
			// repeat guard: the same call again is a loop, not progress. Refused without running; steps still count.
			if err := s.saveStep(ctx, ls, domain.TrajectoryStep{Tool: tool, ArgsHash: argsHash(args), Tokens: tokens, Guard: domain.GuardRepeated, Status: domain.StepRejected,
				ResultSummary: fmt.Sprintf("identical call repeated %d times (max %d)", ls.repeats(tool, args)+1, n)}); err != nil {
				return AgentRun{}, err
			}
			s.agentStep(tool, domain.StepRejected)
			continue
		}
		ls.calls++
		step := s.runTool(lctx, inc, ls, tool, args)
		step.Tokens = tokens
		if note != "" {
			step.ResultSummary = note + step.ResultSummary
		}
		if step.Guard == domain.GuardAgentBudget { // action slot budget
			if err := s.saveStep(ctx, ls, step); err != nil {
				return AgentRun{}, err
			}
			return exhaust(domain.BudgetActionsHour, int64(b.MaxActionsPerHour), int64(b.MaxActionsPerHour))
		}
		if err := s.saveStep(ctx, ls, step); err != nil {
			return AgentRun{}, err
		}
		if step.Tool == domain.ToolRequestApproval && step.Status == domain.StepOK {
			return finish("awaiting_approval", "approval requested; the agent waits for a named human")
		}
		if step.Tool == domain.ToolVerify && step.Status == domain.StepOK {
			return finish("done", "verification recorded; closure is a human decision")
		}
	}
}

func (s *Service) saveStep(ctx context.Context, ls *loopState, st domain.TrajectoryStep) error {
	ls.seq++
	st.IncidentID, st.LoopID, st.Seq, st.At = ls.id, ls.loop, ls.seq, s.now()
	ls.steps = append(ls.steps, st)
	return s.d.Store.InTx(ctx, func(tx ports.Tx) error { return tx.AppendTrajectory(st) })
}

// decide asks the model (when configured) or the deterministic policy for the next tool.
// A non-empty outcome ends the loop without a tool call.
func (s *Service) decide(ctx context.Context, inc domain.Incident, ls *loopState) (tool string, args json.RawMessage, tokens int, note, outcome, why string) {
	model := s.d.AgentModel
	if s.d.FaultAgent != nil && inc.Scenario != "" {
		if sc, err := s.d.Scenarios.Scenario(ctx, inc.Scenario); err == nil && sc.ReasoningAdapter == "fault" {
			model = s.d.FaultAgent
		}
	}
	if model != nil {
		d, err := model.Next(ctx, ports.AgentTurn{Incident: inc, Steps: ls.steps, Tools: domain.AgentTools})
		if err == nil {
			return d.Tool, d.Args, d.Tokens, "", "", ""
		}
		note = "model unavailable, fallback policy: "
	}
	tool, args, outcome, why = s.fallback(inc, ls)
	return tool, args, 0, note, outcome, why
}

func (ls *loopState) repeats(tool string, args []byte) int {
	n, h := 0, argsHash(args)
	for _, st := range ls.steps {
		if st.Tool == tool && st.ArgsHash == h {
			n++
		}
	}
	return n
}

func (ls *loopState) called(tool string) bool {
	for _, st := range ls.steps {
		if st.Tool == tool && st.Status == domain.StepOK {
			return true
		}
	}
	return false
}

// fallback is the deterministic policy used when reasoning is rules/replay or the model is down.
func (s *Service) fallback(inc domain.Incident, ls *loopState) (tool string, args json.RawMessage, outcome, why string) {
	switch {
	case !ls.called(domain.ToolQueryIndicator):
		return domain.ToolQueryIndicator, nil, "", ""
	case !ls.called(domain.ToolListChanges):
		return domain.ToolListChanges, nil, "", ""
	case inc.Attribution != nil && !ls.called(domain.ToolGetEvidence):
		return domain.ToolGetEvidence, nil, "", ""
	}
	usable := inc.Attribution != nil && inc.Attribution.Status != "declined" && inc.Attribution.Confidence != "insufficient_evidence"
	switch inc.Status {
	case domain.StatusAttributed:
		if !usable {
			return "", nil, "nothing_to_do", "no usable attribution"
		}
		return domain.ToolProposePlan, nil, "", ""
	case domain.StatusPlanning, domain.StatusAwaitingApproval:
		pi := openPlan(inc)
		if pi < 0 {
			if inc.Status == domain.StatusPlanning && usable && ls.planned < 1 {
				ls.planned++
				return domain.ToolProposePlan, nil, "", ""
			}
			return "", nil, "nothing_to_do", "no open plan"
		}
		if domain.EffectiveAutonomy(inc.Autonomy, false) == domain.L1 {
			return "", nil, "suggest_only", "autonomy L1 may only suggest; plan awaits a human"
		}
		for _, act := range inc.Plans[pi].Actions {
			if act.State != domain.ActionProposed && act.State != domain.ActionApproved {
				continue
			}
			auto := !act.RequiresApproval && domain.L3Eligible(act) && inc.Autonomy.AtLeast(s.d.Policy.Recovery.RequiredAutonomy(act.Kind))
			if act.State == domain.ActionApproved || auto {
				return domain.ToolExecuteAction, marshalJSON(domain.ExecuteActionArgs{PlanID: inc.Plans[pi].ID, ActionID: act.ID}), "", ""
			}
			if ls.asked[act.ID] {
				return "", nil, "awaiting_approval", "action " + act.ID + " waits for a named human approval"
			}
			ls.asked[act.ID] = true
			return domain.ToolRequestApproval, marshalJSON(domain.RequestApprovalArgs{PlanID: inc.Plans[pi].ID, ActionID: act.ID, Reason: "action needs a named human approval"}), "", ""
		}
		return "", nil, "nothing_to_do", "plan has no actionable step"
	case domain.StatusVerifying:
		yes := true
		return domain.ToolVerify, marshalJSON(domain.VerifyArgs{CauseRemoved: &yes, SymptomResolved: &yes, Notes: "agent-asserted from the simulated remediation result; a human closes"}), "", ""
	}
	return "", nil, "nothing_to_do", "incident is " + string(inc.Status)
}

func openPlan(inc domain.Incident) int {
	for i := len(inc.Plans) - 1; i >= 0; i-- {
		switch inc.Plans[i].Status {
		case domain.PlanDraft, domain.PlanAwaitingApproval, domain.PlanApproved:
			return i
		}
	}
	return -1
}

// runTool validates one model-chosen call (allowlist + strict schema) and runs it. Never panics on bad input.
func (s *Service) runTool(ctx context.Context, inc domain.Incident, ls *loopState, tool string, raw json.RawMessage) domain.TrajectoryStep {
	st := domain.TrajectoryStep{Tool: tool, ArgsHash: argsHash(raw)}
	label := tool
	known := false
	for _, t := range domain.AgentTools {
		known = known || t == tool
	}
	if !known {
		label = "invalid"
	}
	_, end := s.d.Instrument.Stage(ctx, "agent_"+label)
	start := time.Now()
	var err error
	defer func() {
		st.LatencyMs = time.Since(start).Milliseconds()
		end(err)
		s.agentStep(label, st.Status)
	}()
	if !known {
		st.Status, st.Guard, st.ResultSummary = domain.StepRejected, domain.GuardUnknownTool, "tool is not in the allowlist"
		return st
	}
	sum, guard, err := s.callTool(ctx, inc, ls, tool, raw)
	st.ResultSummary, st.Guard = sum, guard
	switch {
	case err == nil:
		st.Status = domain.StepOK
	case guard != "":
		st.Status, st.ResultSummary = domain.StepRejected, sum+err.Error()
	default:
		st.Status, st.ResultSummary = domain.StepError, sum+err.Error()
	}
	return st
}

var errBudgetActions = errors.New("max_actions_per_hour reached")

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func (s *Service) callTool(ctx context.Context, inc domain.Incident, ls *loopState, tool string, raw json.RawMessage) (sum, guard string, err error) {
	bad := func(e error) (string, string, error) { return "", domain.GuardInvalidArgs, e }
	switch tool {
	case domain.ToolQueryIndicator:
		var a domain.QueryIndicatorArgs
		if e := domain.DecodeArgs(raw, &a); e != nil {
			return bad(e)
		}
		i := inc.Indicator
		return fmt.Sprintf("burn_rate=%.2f raw_error_rate=%.4f user_visible_error_rate=%.4f budget_consumed=%.3f", i.BurnRate, i.RawErrorRate, i.UserVisible.ErrorRate, i.BudgetConsumed), "", nil
	case domain.ToolListChanges:
		var a domain.ListChangesArgs
		if e := domain.DecodeArgs(raw, &a); e != nil {
			return bad(e)
		}
		if a.Limit < 0 || a.Limit > 50 {
			return bad(errors.New("args: limit must be 0..50"))
		}
		if a.Limit == 0 {
			a.Limit = 10
		}
		if inc.Scenario == "" {
			return "0 changes", "", nil
		}
		sc, e := s.d.Scenarios.Scenario(ctx, inc.Scenario)
		if e != nil {
			return "", "", e
		}
		ids := []string{}
		for _, c := range sc.Changes { // ids only: commit text is untrusted data, never fed back as instructions
			if !c.At.After(sc.WindowEnd) && len(ids) < a.Limit {
				ids = append(ids, c.ID)
			}
		}
		return fmt.Sprintf("%d changes: %v", len(ids), ids), "", nil
	case domain.ToolGetEvidence:
		var a domain.GetEvidenceArgs
		if e := domain.DecodeArgs(raw, &a); e != nil {
			return bad(e)
		}
		if inc.Attribution == nil {
			return "", "", errors.New("no attribution yet")
		}
		if a.ID == "" {
			ids := []string{}
			for _, ev := range inc.Attribution.Evidence {
				ids = append(ids, ev.ID)
			}
			return fmt.Sprintf("%d evidence items: %v", len(ids), ids), "", nil
		}
		for _, ev := range inc.Attribution.Evidence {
			if ev.ID == a.ID {
				return fmt.Sprintf("%s kind=%s label=%s", ev.ID, ev.Kind, ev.Label), "", nil
			}
		}
		return "", "", &domain.NotFoundError{Kind: "evidence", ID: clip(a.ID, 64)}
	case domain.ToolProposePlan:
		var a domain.ProposePlanArgs
		if e := domain.DecodeArgs(raw, &a); e != nil {
			return bad(e)
		}
		res, e := s.CreatePlan(ctx, agentActor, fmt.Sprintf("%s.plan.%d", ls.loop, ls.seq+1), ls.id, PlanReq{})
		if e != nil {
			return "", "", e
		}
		var out domain.Incident
		_ = json.Unmarshal(res.Body, &out)
		if n := len(out.Plans); n > 0 {
			return fmt.Sprintf("plan %s with %d actions; incident %s", out.Plans[n-1].ID, len(out.Plans[n-1].Actions), out.Status), "", nil
		}
		return "plan proposed", "", nil
	case domain.ToolRequestApproval:
		var a domain.RequestApprovalArgs
		if e := domain.DecodeArgs(raw, &a); e != nil {
			return bad(e)
		}
		if a.PlanID == "" || a.ActionID == "" {
			return bad(errors.New("args: plan_id and action_id are required"))
		}
		pi, ai, e := findPlan(inc, a.PlanID, a.ActionID)
		if e != nil {
			return "", "", e
		}
		if inc.Status != domain.StatusAwaitingApproval {
			return "", "", fmt.Errorf("incident is %s, not AWAITING_APPROVAL", inc.Status)
		}
		act := inc.Plans[pi].Actions[ai]
		e = s.withRetry(ctx, ls.id, func() error {
			return s.d.Store.InTx(ctx, func(tx ports.Tx) error {
				return s.hist(tx, ls.id, domain.EvApprovalRequested, agentActor.Name, map[string]any{"plan_id": a.PlanID, "action_id": act.ID, "kind": string(act.Kind), "reason": clip(a.Reason, 500), "loop_id": ls.loop})
			})
		})
		if e != nil {
			return "", "", e
		}
		return "approval requested for " + act.ID + " (" + string(act.Kind) + ")", "", nil
	case domain.ToolExecuteAction:
		var a domain.ExecuteActionArgs
		if e := domain.DecodeArgs(raw, &a); e != nil {
			return bad(e)
		}
		if a.PlanID == "" || a.ActionID == "" {
			return bad(errors.New("args: plan_id and action_id are required"))
		}
		return s.agentExecute(ctx, inc, ls, a)
	case domain.ToolVerify:
		var a domain.VerifyArgs
		if e := domain.DecodeArgs(raw, &a); e != nil {
			return bad(e)
		}
		if a.CauseRemoved == nil || a.SymptomResolved == nil {
			return bad(errors.New("args: cause_removed and symptom_resolved are required"))
		}
		if len(a.Notes) > 4000 {
			return bad(errors.New("args: notes too long"))
		}
		if _, e := s.Verify(ctx, agentActor, fmt.Sprintf("%s.verify.%d", ls.loop, ls.seq+1), ls.id, VerificationReq{CauseRemoved: a.CauseRemoved, SymptomResolved: a.SymptomResolved, Notes: a.Notes}); e != nil {
			return "", "", e
		}
		return fmt.Sprintf("verification recorded cause_removed=%t symptom_resolved=%t", *a.CauseRemoved, *a.SymptomResolved), "", nil
	}
	return "", domain.GuardUnknownTool, errors.New("unreachable")
}

// agentExecute reserves an action slot (atomically, platform-wide and per incident) then runs Execute.
func (s *Service) agentExecute(ctx context.Context, _ domain.Incident, ls *loopState, a domain.ExecuteActionArgs) (string, string, error) {
	inc, err := s.d.Store.Incident(ctx, ls.id) // fresh: a takeover or approval may have landed while the model thought
	if err != nil {
		return "", "", err
	}
	pi, ai, err := findPlan(inc, a.PlanID, a.ActionID)
	if err != nil {
		return "", "", err
	}
	act := inc.Plans[pi].Actions[ai]
	ctl, err := s.d.Store.Control(ctx)
	if err != nil {
		return "", "", err
	}
	hist, err := s.d.Store.History(ctx, ls.id)
	if err != nil {
		return "", "", err
	}
	if gerr := s.agentMayExecute(inc, act, ctl.KillSwitch, hist); gerr != nil {
		var d *Detailed
		errors.As(gerr, &d)
		_ = s.withRetry(ctx, ls.id, func() error {
			return s.d.Store.InTx(ctx, func(tx ports.Tx) error {
				return s.hist(tx, ls.id, domain.EvActionRefused, agentActor.Name, map[string]any{"guard": d.Guard, "reason": d.Detail, "plan_id": a.PlanID, "action_id": a.ActionID, "loop_id": ls.loop})
			})
		})
		return "refused before execution: ", d.Guard, errors.New(d.Detail)
	}
	since := s.now().Add(-time.Hour)
	limit := s.d.Policy.Budgets.MaxActionsPerHour
	over := false
	if err := s.d.Store.InTx(ctx, func(tx ports.Tx) error {
		over = false
		if err := tx.LockGlobal("agent_actions"); err != nil {
			return err
		}
		global, err := tx.CountTrajectory(domain.ToolExecuteAction, domain.StepReserved, "", since)
		if err != nil {
			return err
		}
		per, err := tx.CountTrajectory(domain.ToolExecuteAction, domain.StepReserved, ls.id, since)
		if err != nil {
			return err
		}
		if global >= limit || per >= limit {
			over = true
			return nil
		}
		return tx.AppendTrajectory(domain.TrajectoryStep{IncidentID: ls.id, LoopID: ls.loop, Seq: ls.seq + 1, Tool: domain.ToolExecuteAction, Status: domain.StepReserved,
			ResultSummary: "action slot reserved for " + act.ID, At: s.now()})
	}); err != nil {
		return "", "", err
	}
	if over {
		return "", domain.GuardAgentBudget, errBudgetActions
	}
	res, err := s.Execute(ctx, agentActor, fmt.Sprintf("%s.exec.%d", ls.loop, ls.seq+1), ls.id, ActionReq{PlanID: a.PlanID, ActionID: a.ActionID})
	if err != nil {
		var d *Detailed
		guard := ""
		if errors.As(err, &d) {
			guard = d.Guard
		}
		if guard == "" {
			guard = "refused"
		}
		return "execute refused: ", guard, err
	}
	var out domain.Incident
	_ = json.Unmarshal(res.Body, &out)
	verb := "executed"
	if res.Status == 202 {
		verb = "queued"
	}
	return fmt.Sprintf("action %s %s; incident %s", a.ActionID, verb, out.Status), "", nil
}
