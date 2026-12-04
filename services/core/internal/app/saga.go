package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// SagaConfig is the policy of the R11 Git remediation Saga (config/saga.yaml).
type SagaConfig struct {
	Windows      []domain.SyncWindow // deny windows of the GitOps controller
	VerifyWindow time.Duration       // the symptom must stay away this long after sync
	SyncInterval time.Duration       // controller reconcile interval; verification covers at least one
}

// SagaReq drives the Saga. Op is open | approve | reject | advance | abort.
type SagaReq struct {
	Keyed
	Op     string `json:"op"`
	Reason string `json:"reason,omitempty"`
}

var sagaOps = map[string]bool{"open": true, "approve": true, "reject": true, "advance": true, "abort": true}

func sagaStepKey(sg *domain.Saga, step domain.SagaStep) string { return sg.ID + ":" + string(step) }

// latestSaga returns the newest saga recorded in the incident's history, or nil.
func latestSaga(hist []domain.HistoryEvent) *domain.Saga {
	for i := len(hist) - 1; i >= 0; i-- {
		if hist[i].Type != domain.EvSagaState {
			continue
		}
		var sg domain.Saga
		if json.Unmarshal(marshalJSON(hist[i].Payload["saga"]), &sg) == nil && sg.ID != "" {
			return &sg
		}
	}
	return nil
}

// Saga returns the incident's latest Git remediation Saga.
func (s *Service) Saga(ctx context.Context, id string) (domain.Saga, error) {
	inc, err := s.d.Store.Incident(ctx, id)
	if err != nil {
		return domain.Saga{}, err
	}
	hist, err := s.d.Store.History(ctx, id)
	if err != nil {
		return domain.Saga{}, err
	}
	sg := latestSaga(hist)
	if sg == nil {
		return domain.Saga{}, &domain.NotFoundError{Kind: "saga", ID: id}
	}
	sg.IncidentStatus = inc.Status
	return *sg, nil
}

// reach moves the incident along existing lifecycle edges (never through ESCALATED or NEEDS_REVIEW).
func reach(inc *domain.Incident, to domain.Status) error {
	if inc.Status == to {
		return nil
	}
	prev := map[domain.Status]domain.Status{inc.Status: ""}
	queue := []domain.Status{inc.Status}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, n := range domain.AllStatuses {
			if _, seen := prev[n]; seen || !domain.CanTransition(cur, n) {
				continue
			}
			if n != to && (n == domain.StatusEscalated || n == domain.StatusNeedsReview) {
				continue
			}
			prev[n] = cur
			if n == to {
				inc.Status = to // intermediate edges are implied; only the end state is audited
				return nil
			}
			queue = append(queue, n)
		}
	}
	return &domain.InvalidTransitionError{From: inc.Status, To: to}
}

type sagaRun struct {
	s        *Service
	ctx      context.Context
	tx       ports.Tx
	inc      *domain.Incident
	sg       *domain.Saga
	actor    string
	scenario string
}

func (r *sagaRun) step(st domain.SagaStep, status domain.SagaStepStatus, detail string) error {
	x := r.sg.Step(st)
	x.Status, x.Detail, x.At = status, detail, r.s.now()
	r.sg.UpdatedAt = x.At
	return r.s.hist(r.tx, r.inc.ID, domain.EvSagaStep, r.actor, map[string]any{"saga_id": r.sg.ID, "step": string(st), "status": string(status), "detail": detail, "idempotency_key": sagaStepKey(r.sg, st)})
}

func (r *sagaRun) save() error {
	r.sg.IncidentStatus = r.inc.Status
	if err := r.s.hist(r.tx, r.inc.ID, domain.EvSagaState, r.actor, map[string]any{"saga_id": r.sg.ID, "status": string(r.sg.Status), "saga": *r.sg}); err != nil {
		return err
	}
	return r.tx.SaveIncident(normalize(*r.inc))
}

// compensate runs the compensation of every executed step in reverse order, then escalates.
func (r *sagaRun) compensate(outcome, reason string, to domain.Status) error {
	g := r.s.d.Git
	for i := len(r.sg.Steps) - 1; i >= 0; i-- {
		st := r.sg.Steps[i]
		if st.Status != domain.StepDone && st.Status != domain.StepFailed {
			continue
		}
		var err error
		switch st.Step {
		case domain.SagaStepSync:
			if err = g.Unsync(r.ctx, r.scenario, sagaStepKey(r.sg, st.Step)); err == nil {
				err = r.mirror(r.sg.AttributedTo)
			}
		case domain.SagaStepMerge:
			if r.sg.PR != nil {
				err = g.UnmergePR(r.ctx, r.sg.PR.ID)
			}
		case domain.SagaStepOpenPR:
			if r.sg.PR != nil {
				err = g.ClosePR(r.ctx, r.sg.PR.ID)
			}
		}
		status, detail := domain.StepCompensated, "compensated: "+reason
		if err != nil {
			status, detail = domain.StepCompensationFailed, err.Error()
			r.sg.Notes = append(r.sg.Notes, "compensation of "+string(st.Step)+" failed: "+err.Error())
		}
		if err := r.step(st.Step, status, detail); err != nil {
			return err
		}
	}
	r.sg.Status, r.sg.Outcome, r.sg.Hold = domain.SagaCompensated, outcome, nil
	r.s.d.Instrument.Revert("saga_compensated")
	if err := reach(r.inc, to); err != nil {
		return nil // already past the point an escalation applies; the saga state still records the outcome
	}
	if to == domain.StatusEscalated {
		return r.s.hist(r.tx, r.inc.ID, domain.EvIncidentEscalated, "platform", map[string]any{"reason": "git remediation " + outcome + ": " + reason})
	}
	return nil
}

func (r *sagaRun) mirror(value string) error {
	if m, ok := r.s.d.Remediation.(ports.FieldMirror); ok {
		return m.SetField(ports.ContextWithScenario(r.ctx, r.scenario), r.sg.ObjectKind, r.sg.ObjectName, r.sg.Field, value)
	}
	return nil
}

// fail records the failed step then compensates.
func (r *sagaRun) fail(st domain.SagaStep, outcome string, err error) error {
	var cf *domain.RevertConflict
	if errors.As(err, &cf) {
		r.sg.Conflict, outcome = cf, "conflict"
	}
	if e := r.step(st, domain.StepFailed, err.Error()); e != nil {
		return e
	}
	return r.compensate(outcome, err.Error(), domain.StatusEscalated)
}

func (s *Service) sagaChain(inc domain.Incident, sg *domain.Saga, sc *ports.Scenario, ctl ports.Control, now time.Time, requireApproval bool, windowDenied *domain.SyncWindow) *domain.Refusal {
	act := domain.Action{ID: sg.ID, Kind: domain.ActRollBack, Target: sg.ObjectKind + "/" + sg.ObjectName, Reversible: true, BlastRadius: domain.BlastHigh, RequiresApproval: requireApproval}
	req := s.d.Policy.Recovery.RequiredAutonomy(act.Kind)
	sctx := &domain.SafetyContext{Now: now, Action: act, KillSwitch: ctl.KillSwitch, Autonomy: req, RequiredAutonomy: req, MaxBlast: s.d.Policy.MaxBlast, ApprovalTimeout: 0}
	if sg.Approval != nil {
		sctx.Approval = &domain.ApprovalInfo{ActionID: sg.ID, Approver: sg.Approval.Approver, Approved: true, DecidedAt: sg.Approval.At, RequestedAt: sg.CreatedAt}
	}
	if windowDenied != nil {
		sctx.SyncWindowDenied, sctx.SyncWindowName = true, windowDenied.Name
	}
	if chg := latestChange(sc, act.Target); chg != nil && !requireApproval {
		if sc.SelfHeal {
			sctx.TargetPath = chg.Repository + "/" + chg.Path
		}
		sctx.Change = &domain.ChangeInfo{Author: chg.Author, IsHuman: chg.IsHuman, ChangedAt: chg.At, Message: chg.Message}
	}
	return s.chain.Evaluate(sctx)
}

// RemediateGit drives the R11 Saga: safety chain -> open revert PR -> human approval -> merge PR
// -> GitOps sync -> verify. Each step has a compensation that runs in reverse on failure.
func (s *Service) RemediateGit(ctx context.Context, a Actor, key, id string, req SagaReq) (Result, error) {
	f := map[string]string{}
	if key == "" {
		key = req.IdempotencyKey
	}
	req.IdempotencyKey = ""
	if !sagaOps[req.Op] {
		f["op"] = "must be one of open, approve, reject, advance, abort"
	}
	if req.Op == "approve" || req.Op == "reject" || req.Op == "abort" {
		reasonField(f, req.Reason)
	}
	m, err := s.begin(ctx, a, id, "saga:"+req.Op, key, req, f)
	if err != nil {
		return Result{}, err
	}
	if s.d.Git == nil {
		return Result{}, &domain.ValidationError{Fields: map[string]string{"remediation_adapter": "git remediation needs REMEDIATION_ADAPTER=gitpr"}}
	}
	pre, err := s.d.Store.Incident(ctx, id)
	if err != nil {
		return Result{}, err
	}
	hist, err := s.d.Store.History(ctx, id)
	if err != nil {
		return Result{}, err
	}
	ctl, err := s.d.Store.Control(ctx)
	if err != nil {
		return Result{}, err
	}
	sc := &ports.Scenario{}
	if pre.Scenario != "" {
		if sc, err = s.d.Scenarios.Scenario(ctx, pre.Scenario); err != nil {
			return Result{}, err
		}
	}
	return s.mutate(ctx, m, func(tx ports.Tx) (int, any, error) {
		role := map[string]string{"approve": "approver", "reject": "approver"}[req.Op]
		if role == "" {
			role = "operator"
		}
		if err := need(a, role); err != nil {
			return 0, nil, err
		}
		inc, err := tx.Incident(id)
		if err != nil {
			return 0, nil, err
		}
		var sg *domain.Saga
		run := &sagaRun{s: s, ctx: ports.ContextWithScenario(ctx, inc.Scenario), tx: tx, inc: &inc, actor: a.Name, scenario: inc.Scenario}
		status := 200
		if req.Op == "open" {
			if sg = latestSaga(hist); sg != nil && !sg.Status.Terminal() {
				return 0, nil, &Detailed{Err: &domain.InvalidTransitionError{From: inc.Status, To: domain.StatusAwaitingApproval}, Status: inc.Status, Detail: "saga " + sg.ID + " is still " + string(sg.Status)}
			}
			if sg, err = s.sagaOpen(run, sc, ctl); err != nil {
				return 0, nil, err
			}
			run.sg = sg
			status = 201
		} else {
			if sg = latestSaga(hist); sg == nil || sg.Status.Terminal() {
				return 0, nil, &Detailed{Err: &domain.InvalidTransitionError{From: inc.Status, To: domain.StatusExecuting}, Status: inc.Status, Detail: "no active git remediation saga; open one first"}
			}
			run.sg = sg
			if err := s.sagaStep(run, sc, ctl, req); err != nil {
				return 0, nil, err
			}
		}
		if err := run.save(); err != nil {
			return 0, nil, err
		}
		if run.sg.Status == domain.SagaCompleted {
			if err := tx.Enqueue(ports.OutboxMessage{Aggregate: id, Topic: TopicExecuted, Payload: marshalJSON(map[string]string{"incident_id": id, "saga_id": run.sg.ID})}); err != nil {
				return 0, nil, err
			}
		}
		return status, run.sg, nil
	})
}

func (s *Service) sagaOpen(r *sagaRun, sc *ports.Scenario, ctl ports.Control) (*domain.Saga, error) {
	inc := r.inc
	att := inc.Attribution
	f := map[string]string{}
	switch {
	case att == nil || att.Field == "" || att.ObjectName == "":
		f["attribution"] = "an attributed field change is required"
	case att.PreviousValue == "" || att.CurrentValue == "":
		f["attribution"] = "attribution has no previous/current value to revert"
	case inc.Scenario == "":
		f["scenario"] = "incident has no scenario to seed the repository from"
	}
	if len(f) > 0 {
		return nil, &domain.ValidationError{Fields: f}
	}
	switch inc.Status {
	case domain.StatusAttributed, domain.StatusPlanning, domain.StatusAwaitingApproval:
	default:
		return nil, &Detailed{Err: &domain.InvalidTransitionError{From: inc.Status, To: domain.StatusAwaitingApproval}, Status: inc.Status, Detail: "git remediation needs an attributed incident"}
	}
	sid, err := r.tx.NextID("SG")
	if err != nil {
		return nil, err
	}
	g := domain.NewSaga(sid, inc.ID, s.now())
	sg := &g
	r.sg = sg
	sg.ObjectKind, sg.ObjectName, sg.Field, sg.AttributedTo, sg.RevertTo = att.ObjectKind, att.ObjectName, att.Field, att.CurrentValue, att.PreviousValue
	if iv := s.d.Saga.SyncInterval; iv > 0 && s.d.Saga.VerifyWindow < iv {
		sg.Prediction = fmt.Sprintf("controller reconciles every %s, longer than the %s verification window: a silent regression could surface after verify; verifying for the full interval", iv, s.d.Saga.VerifyWindow)
	}
	// 1. safety chain. Opening a PR only proposes (L1); the named-human gate is step 3, so recency and
	// emergency holds are resolved by that approval, exactly as for actions.
	now := sc.DecisionTime
	if now.IsZero() {
		now = s.now()
	}
	if rf := s.sagaChain(*inc, sg, sc, ctl, now, false, nil); rf != nil && rf.Guard != domain.GuardHumanRecency && rf.Guard != domain.GuardEmergency {
		if err := r.step(domain.SagaStepSafety, domain.StepFailed, rf.Guard+": "+rf.Reason); err != nil {
			return nil, err
		}
		sg.Status, sg.Outcome = domain.SagaCompensated, "refused"
		if err := r.save(); err != nil {
			return nil, err
		}
		return nil, s.refuse(r.tx, inc, -1, 0, rf.Guard, rf.Reason, rf.Escalate, r.actor, &Detailed{Err: &domain.InvalidTransitionError{From: inc.Status, To: domain.StatusExecuting}, Status: inc.Status, Guard: rf.Guard, Detail: rf.Guard + ": " + rf.Reason})
	} else if rf != nil {
		sg.Notes = append(sg.Notes, "approver must confirm: "+rf.Reason)
	}
	if err := r.step(domain.SagaStepSafety, domain.StepDone, "passed (autonomy L1: a human approves every Git remediation)"); err != nil {
		return nil, err
	}
	// 2. open the revert PR (field-level)
	pr, err := s.d.Git.OpenRevertPR(r.ctx, ports.RevertRequest{Scenario: inc.Scenario, Key: sagaStepKey(sg, domain.SagaStepOpenPR), IncidentID: inc.ID,
		ObjectKind: sg.ObjectKind, ObjectName: sg.ObjectName, Field: sg.Field, AttributedValue: sg.AttributedTo, RevertTo: sg.RevertTo, Title: "revert " + sg.ObjectKind + "/" + sg.ObjectName + " " + sg.Field})
	if err != nil {
		return sg, r.fail(domain.SagaStepOpenPR, "failed", err)
	}
	sg.PR = &pr
	if pr.Status == "noop" {
		for _, st := range domain.SagaSteps[1:] {
			if err := r.step(st, domain.StepDone, "skipped: "+sg.Field+" already holds "+sg.RevertTo); err != nil {
				return nil, err
			}
		}
		sg.Status, sg.Outcome = domain.SagaCompleted, "noop"
		return sg, reach(inc, domain.StatusVerifying)
	}
	if err := r.step(domain.SagaStepOpenPR, domain.StepDone, pr.ID+" on "+pr.Branch); err != nil {
		return nil, err
	}
	// 3. human approval is awaited
	sg.Status = domain.SagaAwaitingApproval
	if err := reach(inc, domain.StatusAwaitingApproval); err != nil {
		return nil, err
	}
	return sg, s.hist(r.tx, inc.ID, domain.EvApprovalRequested, r.actor, map[string]any{"saga_id": sg.ID, "pr_id": pr.ID, "action_id": sg.ID})
}

func (s *Service) sagaStep(r *sagaRun, sc *ports.Scenario, ctl ports.Control, req SagaReq) error {
	sg, inc := r.sg, r.inc
	switch req.Op {
	case "approve":
		if sg.Status != domain.SagaAwaitingApproval {
			return &Detailed{Err: &domain.InvalidTransitionError{From: inc.Status, To: domain.StatusExecuting}, Status: inc.Status, Detail: "saga is " + string(sg.Status) + ", not awaiting approval"}
		}
		if isAgent(r.actor) {
			return &domain.ForbiddenError{RequiredRole: "approver", Reason: "approval needs a named human, not an agent"}
		}
		sg.Approval = &domain.SagaApproval{Approver: r.actor, Reason: req.Reason, At: s.now()}
		sg.Status = domain.SagaRunning
		if err := s.hist(r.tx, inc.ID, "approval_granted", r.actor, map[string]any{"action_id": sg.ID, "saga_id": sg.ID, "reason": req.Reason}); err != nil {
			return err
		}
		return r.step(domain.SagaStepApproval, domain.StepDone, "approved by "+r.actor)
	case "reject":
		if sg.Status != domain.SagaAwaitingApproval {
			return &Detailed{Err: &domain.InvalidTransitionError{From: inc.Status, To: domain.StatusNeedsReview}, Status: inc.Status, Detail: "saga is " + string(sg.Status) + ", not awaiting approval"}
		}
		return r.compensate("rejected", req.Reason, domain.StatusNeedsReview)
	case "abort":
		return r.compensate("aborted", req.Reason, domain.StatusEscalated)
	}
	// advance
	if sg.Approval == nil {
		rerr := &Detailed{Err: &domain.ApprovalMissingError{Status: inc.Status}, Status: inc.Status, Guard: domain.GuardApproval, Detail: "named human approval of the revert PR required; remedy: request approval from approver role"}
		return s.refuse(r.tx, inc, -1, 0, domain.GuardApproval, "named human approval of the revert PR required", false, r.actor, rerr)
	}
	if err := reach(inc, domain.StatusExecuting); err != nil {
		return err
	}
	now := s.now()
	// 4. merge the PR
	if m := sg.Step(domain.SagaStepMerge); m.Status == domain.StepPending {
		if rf := s.sagaChain(*inc, sg, sc, ctl, now, true, nil); rf != nil {
			return r.fail(domain.SagaStepMerge, "refused", fmt.Errorf("%s: %s", rf.Guard, rf.Reason))
		}
		pr, err := s.d.Git.MergePR(r.ctx, sg.PR.ID, sagaStepKey(sg, domain.SagaStepMerge))
		if err != nil {
			return r.fail(domain.SagaStepMerge, "failed", err)
		}
		sg.PR = &pr
		if err := r.step(domain.SagaStepMerge, domain.StepDone, pr.ID+" merged"); err != nil {
			return err
		}
	}
	// 5. wait for the GitOps controller to sync, unless a deny window holds it
	if sy := sg.Step(domain.SagaStepSync); sy.Status != domain.StepDone {
		var denied *domain.SyncWindow
		if w, ok := domain.ActiveSyncWindow(s.d.Saga.Windows, now); ok {
			denied = &w
		}
		if rf := s.sagaChain(*inc, sg, sc, ctl, now, true, denied); rf != nil {
			if rf.Guard == domain.GuardSyncWindow {
				sg.Status, sg.Hold = domain.SagaHeld, &domain.SagaHold{Guard: rf.Guard, Reason: rf.Reason}
				if err := s.hist(r.tx, inc.ID, domain.EvActionRefused, r.actor, map[string]any{"guard": rf.Guard, "reason": rf.Reason, "saga_id": sg.ID}); err != nil {
					return err
				}
				return r.step(domain.SagaStepSync, domain.StepHeld, rf.Reason+"; PR is merged, sync resumes when the window closes")
			}
			return r.fail(domain.SagaStepSync, "refused", fmt.Errorf("%s: %s", rf.Guard, rf.Reason))
		}
		sg.Status, sg.Hold = domain.SagaRunning, nil
		rev, err := s.d.Git.Sync(r.ctx, inc.Scenario, sagaStepKey(sg, domain.SagaStepSync))
		if err == nil {
			err = r.mirror(sg.RevertTo)
		}
		if err != nil {
			return r.fail(domain.SagaStepSync, "failed", err)
		}
		if err := r.step(domain.SagaStepSync, domain.StepDone, "controller reconciled revision "+rev); err != nil {
			return err
		}
	}
	// 6. verify: the symptom must not return within the verification window (covers a slow controller interval)
	win := s.d.Saga.VerifyWindow
	if s.d.Saga.SyncInterval > win {
		win = s.d.Saga.SyncInterval
	}
	obs, err := s.d.Git.Observe(r.ctx, inc.Scenario, sg.ObjectKind, sg.ObjectName, sg.Field, win)
	if err != nil {
		return r.fail(domain.SagaStepVerify, "failed", err)
	}
	if obs.Regressed || obs.Value != sg.RevertTo {
		sg.Regression = obs.Reason
		if sg.Regression == "" {
			sg.Regression = fmt.Sprintf("%s is %q, expected %q", sg.Field, obs.Value, sg.RevertTo)
		}
		return r.fail(domain.SagaStepVerify, "regression", errors.New("regression within "+win.String()+": "+sg.Regression))
	}
	if err := r.step(domain.SagaStepVerify, domain.StepDone, fmt.Sprintf("%s stayed %q for %s", sg.Field, obs.Value, win)); err != nil {
		return err
	}
	sg.Status, sg.Outcome = domain.SagaCompleted, "completed"
	return reach(inc, domain.StatusVerifying)
}
