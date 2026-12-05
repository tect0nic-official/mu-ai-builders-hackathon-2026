package app

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// Keyed carries the body form of the idempotency key.
type Keyed struct {
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

type AttributionReq struct {
	Keyed
	Decision   string                     `json:"decision"`
	Correction map[string]json.RawMessage `json:"correction,omitempty"`
	Reason     string                     `json:"reason"`
}

type PatchReq struct {
	Keyed
	Severity string `json:"severity,omitempty"`
	Status   string `json:"status,omitempty"`
	Reason   string `json:"reason"`
}

type PlanReq struct{ Keyed }

type ApprovalReq struct {
	Keyed
	PlanID   string          `json:"plan_id"`
	ActionID string          `json:"action_id,omitempty"`
	Decision string          `json:"decision"`
	Edits    json.RawMessage `json:"edits,omitempty"`
	Reason   string          `json:"reason"`
}

type ActionReq struct {
	Keyed
	PlanID   string `json:"plan_id"`
	ActionID string `json:"action_id"`
}

// VerificationReq: the platform measures cause_removed and symptom_resolved; the fields here are
// operator notes and optional overrides (recorded as overrides, never silently).
type VerificationReq struct {
	Keyed
	CauseRemoved    *bool  `json:"cause_removed,omitempty"`
	SymptomResolved *bool  `json:"symptom_resolved,omitempty"`
	Notes           string `json:"notes"`
}

type ClosureReq struct {
	Keyed
	Summary string `json:"summary"`
}

type TakeoverReq struct{ Keyed }

// ReopenReq reopens a RESOLVED or ESCALATED incident; the reason is required and recorded.
type ReopenReq struct {
	Keyed
	Reason string `json:"reason"`
}

type KillSwitchReq struct {
	Keyed
	Engaged *bool  `json:"engaged"`
	Reason  string `json:"reason"`
}

func (s *Service) prep(ctx context.Context, id string) error {
	_, err := s.d.Store.Incident(ctx, id)
	return err
}

func (s *Service) begin(ctx context.Context, a Actor, id, op, key string, req any, f map[string]string) (mutation, error) {
	validKey(key, f)
	if len(f) > 0 {
		return mutation{}, &domain.ValidationError{Fields: f}
	}
	if err := s.prep(ctx, id); err != nil { // id resolution before idempotency
		return mutation{}, err
	}
	return mutation{scope: id, key: key, hash: hashOf(op, req), entity: id, actor: a, op: op}, nil
}

func reasonField(f map[string]string, reason string) {
	if strings.TrimSpace(reason) == "" {
		f["reason"] = "required"
	} else if len(reason) > 2000 {
		f["reason"] = "too long (max 2000)"
	}
}

func marshalJSON(v any) []byte { b, _ := json.Marshal(v); return b }

// refuse records a refusal in history (and on the action) and returns a persisted error.
func (s *Service) refuse(tx ports.Tx, inc *domain.Incident, pi, ai int, guard, reason string, escalate bool, actor string, err error) error {
	p := map[string]any{"guard": guard, "reason": reason}
	if guard == domain.GuardSelfHeal {
		s.d.Instrument.Revert(guard)
	}
	if pi >= 0 {
		act := &inc.Plans[pi].Actions[ai]
		act.Refusal = &domain.Refusal{Guard: guard, Reason: reason, Escalate: escalate}
		if guard != domain.GuardApproval {
			act.State = domain.ActionRefused
		}
		p["plan_id"], p["action_id"] = inc.Plans[pi].ID, act.ID
	}
	if herr := s.hist(tx, inc.ID, domain.EvActionRefused, actor, p); herr != nil {
		return herr
	}
	if herr := s.hist(tx, inc.ID, "stage_stopped", actor, map[string]any{"stage": "safety_gate", "reason": guard + ": " + reason}); herr != nil {
		return herr
	}
	if escalate && domain.CanTransition(inc.Status, domain.StatusEscalated) {
		inc.Status = domain.StatusEscalated
		if pi >= 0 {
			inc.Plans[pi].Status = domain.PlanEscalated
		}
		if herr := s.hist(tx, inc.ID, domain.EvIncidentEscalated, "platform", map[string]any{"reason": guard + ": " + reason}); herr != nil {
			return herr
		}
	}
	if serr := tx.SaveIncident(normalize(*inc)); serr != nil {
		return serr
	}
	return &persisted{err: wrap(*inc, err)}
}

// ---- attribution decisions (R14) ----

var correctable = map[string]bool{"object_kind": true, "object_name": true, "field": true, "previous_value": true, "current_value": true,
	"change_event": true, "change_source": true, "author": true, "confidence": true, "narrative": true}

func (s *Service) DecideAttribution(ctx context.Context, a Actor, key, id string, req AttributionReq) (Result, error) {
	f := map[string]string{}
	if key == "" {
		key = req.IdempotencyKey
	}
	req.IdempotencyKey = ""
	switch req.Decision {
	case "confirm", "decline", "correct":
	default:
		f["decision"] = "must be confirm, decline or correct"
	}
	reasonField(f, req.Reason)
	if req.Decision == "correct" {
		if len(req.Correction) == 0 {
			f["correction"] = "required for decision=correct"
		}
		for k := range req.Correction {
			if !correctable[k] {
				f["correction."+k] = "field cannot be corrected"
			}
		}
	} else if len(req.Correction) > 0 {
		f["correction"] = "only allowed with decision=correct"
	}
	m, err := s.begin(ctx, a, id, "attribution", key, req, f)
	if err != nil {
		return Result{}, err
	}
	return s.mutate(ctx, m, func(tx ports.Tx) (int, any, error) {
		if err := need(a, "operator"); err != nil {
			return 0, nil, err
		}
		inc, err := tx.Incident(id)
		if err != nil {
			return 0, nil, err
		}
		if inc.Attribution == nil || (inc.Status != domain.StatusAttributed && inc.Status != domain.StatusNeedsReview) {
			return 0, nil, &Detailed{Err: &domain.InvalidTransitionError{From: inc.Status, To: domain.StatusAttributed}, Status: inc.Status, Detail: "an attribution must be proposed first"}
		}
		_, endLearn := s.d.Instrument.Stage(ctx, "learn")
		defer func() { endLearn(nil) }()
		att := *inc.Attribution
		before := marshalJSON(att)
		human := domain.TransitionContext{Actor: domain.ActorHuman}
		switch req.Decision {
		case "confirm":
			if att.Confidence == "insufficient_evidence" {
				return 0, nil, &Detailed{Err: &domain.InvalidTransitionError{From: inc.Status, To: domain.StatusAttributed}, Status: inc.Status, Detail: "no cause was proposed (insufficient evidence); use decision=correct to supply one"}
			}
			att.Status = "confirmed"
		case "decline":
			att.Status = "declined"
			if err := tx.AddCorrection(ports.Correction{IncidentID: id, Field: "attribution", From: before, To: []byte("null"), Actor: a.Name, Reason: req.Reason, At: s.now()}); err != nil {
				return 0, nil, err
			}
		case "correct":
			for k, raw := range req.Correction {
				var v string
				if err := json.Unmarshal(raw, &v); err != nil {
					return 0, nil, &domain.ValidationError{Fields: map[string]string{"correction." + k: "must be a string"}}
				}
				if len(v) > 2000 {
					return 0, nil, &domain.ValidationError{Fields: map[string]string{"correction." + k: "too long"}}
				}
				switch k {
				case "object_kind":
					att.ObjectKind = v
				case "object_name":
					att.ObjectName = v
				case "field":
					att.Field = v
				case "previous_value":
					att.PreviousValue = v
				case "current_value":
					att.CurrentValue = v
				case "change_event":
					att.ChangeEvent = v
				case "change_source":
					switch v {
					case "git", "gitops", "k8s_audit", "feature_flag":
						att.ChangeSource = v
					default:
						return 0, nil, &domain.ValidationError{Fields: map[string]string{"correction.change_source": "unknown source"}}
					}
				case "author":
					att.Author = v
				case "confidence":
					if !confidences[v] {
						return 0, nil, &domain.ValidationError{Fields: map[string]string{"correction.confidence": "unknown confidence"}}
					}
					att.Confidence = v
				case "narrative":
					att.Narrative = v
				}
			}
			att.Status = "confirmed"
			if att.Confidence == "insufficient_evidence" || att.ObjectName == "" {
				return 0, nil, &domain.ValidationError{Fields: map[string]string{"correction": "a corrected attribution needs object_name and a confidence above insufficient_evidence"}}
			}
			if err := tx.AddCorrection(ports.Correction{IncidentID: id, Field: "attribution", From: before, To: marshalJSON(att), Actor: a.Name, Reason: req.Reason, At: s.now()}); err != nil {
				return 0, nil, err
			}
		}
		inc.Attribution = &att
		typ := domain.EvCauseAttributed
		switch {
		case req.Decision == "decline":
			typ = domain.EvCauseDeclined
			if inc.Status != domain.StatusNeedsReview {
				if err := domain.Transition(inc.Status, domain.StatusNeedsReview, human); err != nil {
					return 0, nil, wrap(inc, err)
				}
				inc.Status = domain.StatusNeedsReview
			}
		case inc.Status == domain.StatusNeedsReview: // human supplies the cause the platform could not
			for _, to := range []domain.Status{domain.StatusAttributing, domain.StatusAttributed} {
				if err := domain.Transition(inc.Status, to, human); err != nil {
					return 0, nil, wrap(inc, err)
				}
				inc.Status = to
			}
		}
		if err := s.hist(tx, id, typ, a.Name, map[string]any{"decision": req.Decision, "reason": req.Reason, "confidence": att.Confidence, "object": att.ObjectKind + "/" + att.ObjectName, "field": att.Field}); err != nil {
			return 0, nil, err
		}
		inc.ProcessingState = "idle"
		if err := tx.SaveIncident(normalize(inc)); err != nil {
			return 0, nil, err
		}
		return 200, normalize(inc), nil
	})
}

func (s *Service) Patch(ctx context.Context, a Actor, key, id string, req PatchReq) (Result, error) {
	f := map[string]string{}
	if key == "" {
		key = req.IdempotencyKey
	}
	req.IdempotencyKey = ""
	reasonField(f, req.Reason)
	switch req.Severity {
	case "", "SEV-1", "SEV-2", "SEV-3", "UNATTRIBUTED":
	default:
		f["severity"] = "unknown severity"
	}
	if req.Status != "" && req.Status != string(domain.StatusNeedsReview) {
		f["status"] = "only NEEDS_REVIEW may be requested"
	}
	if req.Severity == "" && req.Status == "" {
		f["severity"] = "severity or status required"
	}
	m, err := s.begin(ctx, a, id, "patch", key, req, f)
	if err != nil {
		return Result{}, err
	}
	return s.mutate(ctx, m, func(tx ports.Tx) (int, any, error) {
		if err := need(a, "operator"); err != nil {
			return 0, nil, err
		}
		inc, err := tx.Incident(id)
		if err != nil {
			return 0, nil, err
		}
		if inc.Status == domain.StatusResolved {
			return 0, nil, wrap(inc, &domain.InvalidTransitionError{From: inc.Status, To: inc.Status})
		}
		if req.Status != "" {
			switch {
			case inc.Status == domain.StatusNeedsReview:
			case domain.CanTransition(inc.Status, domain.StatusNeedsReview):
			default:
				return 0, nil, wrap(inc, &domain.InvalidTransitionError{From: inc.Status, To: domain.StatusNeedsReview})
			}
			inc.Status = domain.StatusNeedsReview
		}
		if req.Severity != "" && domain.Severity(req.Severity) != inc.Severity {
			if err := tx.AddCorrection(ports.Correction{IncidentID: id, Field: "severity", From: marshalJSON(inc.Severity), To: marshalJSON(req.Severity), Actor: a.Name, Reason: req.Reason, At: s.now()}); err != nil {
				return 0, nil, err
			}
			if err := s.hist(tx, id, domain.EvSeverityChanged, a.Name, map[string]any{"from": string(inc.Severity), "to": req.Severity, "reason": req.Reason}); err != nil {
				return 0, nil, err
			}
			inc.Severity = domain.Severity(req.Severity)
		}
		if err := tx.SaveIncident(normalize(inc)); err != nil {
			return 0, nil, err
		}
		return 200, normalize(inc), nil
	})
}

// ---- plans ----

func triedKinds(inc domain.Incident) map[domain.ActionKind]bool {
	skip := map[domain.ActionKind]bool{}
	for _, p := range inc.Plans {
		for _, a := range p.Actions {
			if a.State == domain.ActionExecuted || a.State == domain.ActionFailed || a.State == domain.ActionCompensated {
				skip[a.Kind] = true
			}
		}
	}
	return skip
}

func target(inc domain.Incident) string {
	if att := inc.Attribution; att != nil && att.ObjectName != "" {
		if att.ObjectKind != "" {
			return att.ObjectKind + "/" + att.ObjectName
		}
		return att.ObjectName
	}
	return inc.Service
}

func (s *Service) CreatePlan(ctx context.Context, a Actor, key, id string, req PlanReq) (Result, error) {
	if key == "" {
		key = req.IdempotencyKey
	}
	m, err := s.begin(ctx, a, id, "plan", key, struct{}{}, map[string]string{})
	if err != nil {
		return Result{}, err
	}
	return s.mutate(ctx, m, func(tx ports.Tx) (int, any, error) {
		if err := need(a, "operator"); err != nil {
			return 0, nil, err
		}
		inc, err := tx.Incident(id)
		if err != nil {
			return 0, nil, err
		}
		_, endDecide := s.d.Instrument.Stage(ctx, "decide")
		defer func() { endDecide(nil) }()
		if inc.Attribution == nil || inc.Attribution.Status == "declined" || inc.Attribution.Confidence == "insufficient_evidence" {
			return 0, nil, &Detailed{Err: &domain.InvalidTransitionError{From: inc.Status, To: domain.StatusPlanning}, Status: inc.Status, Detail: "a usable attribution is required before planning"}
		}
		if inc.Status != domain.StatusPlanning {
			if err := domain.Transition(inc.Status, domain.StatusPlanning, domain.TransitionContext{Actor: domain.ActorHuman}); err != nil {
				return 0, nil, wrap(inc, err)
			}
			inc.Status = domain.StatusPlanning
		} else if hasOpenPlan(inc) {
			return 0, nil, &Detailed{Err: &domain.InvalidTransitionError{From: inc.Status, To: domain.StatusPlanning}, Status: inc.Status, Detail: "an open plan already exists"}
		}
		planID, err := tx.NextID("PLAN")
		if err != nil {
			return 0, nil, err
		}
		plan, err := s.d.Policy.Recovery.BuildPlan(planID, id, target(inc), a.Name, triedKinds(inc))
		if err != nil {
			return 0, nil, err
		}
		inc.Plans = append(inc.Plans, plan)
		kinds := make([]string, len(plan.Actions))
		for n, ac := range plan.Actions {
			kinds[n] = string(ac.Kind)
		}
		if err := s.hist(tx, id, domain.EvPlanProposed, a.Name, map[string]any{"plan_id": planID, "actions": kinds}); err != nil {
			return 0, nil, err
		}
		if domain.MustAwaitApproval(plan.Actions) {
			if err := domain.Transition(inc.Status, domain.StatusAwaitingApproval, domain.TransitionContext{Actor: domain.ActorHuman}); err != nil {
				return 0, nil, wrap(inc, err)
			}
			inc.Status = domain.StatusAwaitingApproval
			if err := s.hist(tx, id, domain.EvApprovalRequested, a.Name, map[string]any{"plan_id": planID, "timeout": domain.FormatDuration(s.d.Policy.ApprovalTimeout)}); err != nil {
				return 0, nil, err
			}
		}
		if err := tx.SaveIncident(normalize(inc)); err != nil {
			return 0, nil, err
		}
		return 201, normalize(inc), nil
	})
}

func hasOpenPlan(inc domain.Incident) bool {
	for _, p := range inc.Plans {
		if p.Status == domain.PlanDraft || p.Status == domain.PlanAwaitingApproval || p.Status == domain.PlanApproved {
			return true
		}
	}
	return false
}

func findPlan(inc domain.Incident, planID, actionID string) (int, int, error) {
	for pi, p := range inc.Plans {
		if p.ID != planID {
			continue
		}
		if actionID == "" {
			return pi, -1, nil
		}
		for ai, a := range p.Actions {
			if a.ID == actionID {
				return pi, ai, nil
			}
		}
		return 0, 0, &domain.NotFoundError{Kind: "action", ID: actionID}
	}
	return 0, 0, &domain.NotFoundError{Kind: "plan", ID: planID}
}

var targetRe = regexp.MustCompile(`^[A-Za-z0-9_./:-]{1,200}$`)

type edits struct {
	Kind   string `json:"kind"`
	Target string `json:"target"`
}

func (s *Service) Approvals(ctx context.Context, a Actor, key, id string, req ApprovalReq) (Result, error) {
	f := map[string]string{}
	if key == "" {
		key = req.IdempotencyKey
	}
	req.IdempotencyKey = ""
	switch req.Decision {
	case "approve", "reject", "escalate", "edit":
	default:
		f["decision"] = "must be approve, reject, escalate or edit"
	}
	if req.PlanID == "" {
		f["plan_id"] = "required"
	}
	reasonField(f, req.Reason)
	var ed edits
	if req.Decision == "edit" {
		dec := json.NewDecoder(strings.NewReader(string(req.Edits)))
		dec.DisallowUnknownFields()
		switch {
		case req.ActionID == "":
			f["action_id"] = "required for edit"
		case len(req.Edits) == 0:
			f["edits"] = "required for edit"
		case dec.Decode(&ed) != nil || (ed.Kind == "" && ed.Target == ""):
			f["edits"] = `must be {"kind"?: string, "target"?: string}`
		case ed.Target != "" && !targetRe.MatchString(ed.Target):
			f["edits.target"] = "invalid target"
		}
	} else if len(req.Edits) > 0 {
		f["edits"] = "only allowed with decision=edit"
	}
	m, err := s.begin(ctx, a, id, "approval", key, req, f)
	if err != nil {
		return Result{}, err
	}
	// plan/action ids resolve before idempotency as well
	if inc, err := s.d.Store.Incident(ctx, id); err != nil {
		return Result{}, err
	} else if _, _, err := findPlan(inc, req.PlanID, req.ActionID); err != nil {
		return Result{}, err
	}
	return s.mutate(ctx, m, func(tx ports.Tx) (int, any, error) {
		if isAgent(a.Name) && req.Decision != "escalate" {
			return 0, nil, &domain.ForbiddenError{RequiredRole: "approver", Reason: "an agent can never approve its own action"}
		}
		role := "approver"
		if req.Decision == "escalate" {
			role = "operator"
		}
		if err := need(a, role); err != nil {
			return 0, nil, err
		}
		inc, err := tx.Incident(id)
		if err != nil {
			return 0, nil, err
		}
		pi, ai, err := findPlan(inc, req.PlanID, req.ActionID)
		if err != nil {
			return 0, nil, err
		}
		plan := &inc.Plans[pi]
		ev := map[string]any{"plan_id": plan.ID, "reason": req.Reason}
		var evType string
		switch req.Decision {
		case "escalate":
			if err := domain.Transition(inc.Status, domain.StatusEscalated, domain.TransitionContext{Actor: domain.ActorHuman}); err != nil {
				return 0, nil, wrap(inc, err)
			}
			inc.Status, plan.Status, evType = domain.StatusEscalated, domain.PlanEscalated, domain.EvIncidentEscalated
		default:
			if inc.Status != domain.StatusAwaitingApproval && (inc.Status != domain.StatusVerifying || !plan.Hold) {
				return 0, nil, &Detailed{Err: &domain.InvalidTransitionError{From: inc.Status, To: domain.StatusAwaitingApproval}, Status: inc.Status, Detail: "approvals apply only while the incident is AWAITING_APPROVAL"}
			}
			switch req.Decision {
			case "approve":
				evType = "approval_granted"
				for n := range plan.Actions {
					act := &plan.Actions[n]
					if (req.ActionID != "" && act.ID != req.ActionID) || act.State != domain.ActionProposed {
						continue
					}
					act.State, act.Refusal = domain.ActionApproved, nil
					if err := s.hist(tx, id, evType, a.Name, map[string]any{"plan_id": plan.ID, "action_id": act.ID, "reason": req.Reason}); err != nil {
						return 0, nil, err
					}
				}
				all := true
				for _, act := range plan.Actions {
					all = all && (!act.RequiresApproval || act.State == domain.ActionApproved || act.State == domain.ActionExecuted)
				}
				if all {
					plan.Status = domain.PlanApproved
				}
				evType = ""
			case "reject":
				evType = "approval_rejected"
				for n := range plan.Actions {
					act := &plan.Actions[n]
					if (req.ActionID == "" || act.ID == req.ActionID) && act.State == domain.ActionProposed && act.RequiresApproval {
						act.State, act.Refusal = domain.ActionRefused, &domain.Refusal{Guard: domain.GuardApproval, Reason: "rejected by " + a.Name + ": " + req.Reason}
					}
				}
				plan.Status = domain.PlanRejected
				if err := domain.Transition(inc.Status, domain.StatusNeedsReview, domain.TransitionContext{Actor: domain.ActorHuman}); err != nil {
					return 0, nil, wrap(inc, err)
				}
				inc.Status = domain.StatusNeedsReview
			case "edit":
				act := &plan.Actions[ai]
				kind, tgt := act.Kind, act.Target
				if ed.Kind != "" {
					kind = domain.ActionKind(ed.Kind)
				}
				if ed.Target != "" {
					tgt = ed.Target
				}
				na, err := s.d.Policy.Recovery.NewAction(act.ID, kind, tgt)
				if err != nil {
					return 0, nil, err
				}
				ev["action_id"], ev["from"], ev["to"] = act.ID, map[string]any{"kind": act.Kind, "target": act.Target}, map[string]any{"kind": kind, "target": tgt}
				na.State = domain.ActionApproved // the approver authored this exact action
				*act = na
				evType = "plan_edited"
				if err := s.hist(tx, id, "approval_granted", a.Name, map[string]any{"plan_id": plan.ID, "action_id": act.ID, "reason": "edited by approver"}); err != nil {
					return 0, nil, err
				}
			}
		}
		if evType != "" {
			if err := s.hist(tx, id, evType, a.Name, ev); err != nil {
				return 0, nil, err
			}
		}
		if err := tx.SaveIncident(normalize(inc)); err != nil {
			return 0, nil, err
		}
		return 200, normalize(inc), nil
	})
}

// ---- execution ----

func (s *Service) approvalFor(inc domain.Incident, act domain.Action, hist []domain.HistoryEvent) (*domain.ApprovalInfo, string) {
	if act.State != domain.ActionApproved {
		return nil, ""
	}
	reason := ""
	ap := &domain.ApprovalInfo{ActionID: act.ID, Approved: true}
	for _, e := range hist {
		switch e.Type {
		case domain.EvApprovalRequested:
			ap.RequestedAt = e.At
		case "approval_granted":
			if e.Payload["action_id"] == act.ID {
				ap.Approver, ap.DecidedAt = e.Actor, e.At
				reason, _ = e.Payload["reason"].(string)
			}
		}
	}
	return ap, reason
}

func latestChange(sc *ports.Scenario, tgt string) *ports.Change {
	name := tgt
	if _, n, ok := strings.Cut(tgt, "/"); ok {
		name = n
	}
	var best *ports.Change
	for i := range sc.Changes {
		c := &sc.Changes[i]
		if c.ObjectName == name && !c.At.After(sc.DecisionTime) && (best == nil || c.At.After(best.At)) {
			best = c
		}
	}
	return best
}

func (s *Service) Execute(ctx context.Context, a Actor, key, id string, req ActionReq) (Result, error) {
	f := map[string]string{}
	if key == "" {
		key = req.IdempotencyKey
	}
	req.IdempotencyKey = ""
	if req.PlanID == "" {
		f["plan_id"] = "required"
	}
	if req.ActionID == "" {
		f["action_id"] = "required"
	}
	m, err := s.begin(ctx, a, id, "action", key, req, f)
	if err != nil {
		return Result{}, err
	}
	pre, err := s.d.Store.Incident(ctx, id)
	if err != nil {
		return Result{}, err
	}
	if _, _, err := findPlan(pre, req.PlanID, req.ActionID); err != nil {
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
	var sc *ports.Scenario
	if pre.Scenario != "" {
		if sc, err = s.d.Scenarios.Scenario(ctx, pre.Scenario); err != nil {
			return Result{}, err
		}
	} else {
		sc = &ports.Scenario{}
	}
	return s.mutate(ctx, m, func(tx ports.Tx) (int, any, error) {
		if err := need(a, "operator"); err != nil {
			return 0, nil, err
		}
		inc, err := tx.Incident(id)
		if err != nil {
			return 0, nil, err
		}
		pi, ai, err := findPlan(inc, req.PlanID, req.ActionID)
		if err != nil {
			return 0, nil, err
		}
		act := inc.Plans[pi].Actions[ai]
		switch act.State {
		case domain.ActionExecuted, domain.ActionFailed, domain.ActionCompensated:
			return 0, nil, &Detailed{Err: &domain.InvalidTransitionError{From: inc.Status, To: domain.StatusExecuting}, Status: inc.Status, Detail: "action already " + string(act.State) + "; use a new plan"}
		case domain.ActionQueued:
			return 0, nil, &Detailed{Err: &domain.InvalidTransitionError{From: inc.Status, To: domain.StatusExecuting}, Status: inc.Status, Detail: "action already queued for execution; poll the incident for its result"}
		}
		prior, prevStatus := act.State, inc.Status
		if act, err = s.guardAction(tx, a, &inc, pi, ai, key, ctl, hist, sc); err != nil {
			return 0, nil, err
		}
		if s.d.Policy.ExecutionMode == ModeOutbox {
			return s.queueAction(tx, a, inc, pi, ai, act, prior, prevStatus, key, m.hash)
		}
		return s.runAction(ctx, tx, a, inc, pi, ai, act, req.PlanID, key, m.hash)
	})
}

// guardAction runs the full safety chain and the state transition into EXECUTING for one action. It is
// shared by the request path (before queueing or running) and by the worker (re-check just before
// executing, since the kill switch, approvals or incident state may have changed while queued). A
// refusal is recorded in history and returned as a persisted error.
func (s *Service) guardAction(tx ports.Tx, a Actor, incp *domain.Incident, pi, ai int, key string, ctl ports.Control, hist []domain.HistoryEvent, sc *ports.Scenario) (domain.Action, error) {
	inc := *incp
	act := inc.Plans[pi].Actions[ai]
	// Safety chain FIRST. A human operator is driving this call, so the autonomy guard sees the
	// authority the action needs; the kill switch, approval, emergency, recency and self-heal guards still bind.
	sctx := &domain.SafetyContext{Now: sc.DecisionTime, Action: act, KillSwitch: ctl.KillSwitch, Autonomy: s.d.Policy.Recovery.RequiredAutonomy(act.Kind),
		RequiredAutonomy: s.d.Policy.Recovery.RequiredAutonomy(act.Kind), MaxBlast: s.d.Policy.MaxBlast}
	if isAgent(a.Name) {
		// The agent runs under the incident's real autonomy, never the level the action asks for. These
		// refusals change no action state, so a later human approval or execution is unaffected.
		if err := s.agentMayExecute(inc, act, ctl.KillSwitch, hist); err != nil {
			return act, err
		}
		if !s.humanApproved(inc, act, hist) {
			sctx.Autonomy = inc.Autonomy
		}
	}
	if sctx.Now.IsZero() {
		sctx.Now = s.now()
	}
	ap, apReason := s.approvalFor(inc, act, hist)
	sctx.Approval = ap
	chg := latestChange(sc, act.Target)
	var age int
	holdGuard := func(r *domain.Refusal) bool {
		return r != nil && (r.Guard == domain.GuardHumanRecency || r.Guard == domain.GuardEmergency)
	}
	if chg != nil {
		if sc.SelfHeal { // a self-healing controller owns the path: refused always, approval does not help
			sctx.TargetPath = chg.Repository + "/" + chg.Path
		}
		age = int(sctx.Now.Sub(chg.At).Minutes())
		sctx.Change = &domain.ChangeInfo{Author: chg.Author, IsHuman: chg.IsHuman, ChangedAt: chg.At, Message: chg.Message}
	}
	r := s.chain.Evaluate(sctx)
	if holdGuard(r) && ap != nil && ap.Approver != "" && !isAgent(ap.Approver) {
		// A named human approver's decision on this exact action overrides recency/emergency (never self-heal).
		if err := s.hist(tx, inc.ID, "guard_overridden", a.Name, map[string]any{"guard": r.Guard, "overridden_by": ap.Approver, "principal": chg.Author, "age_minutes": age, "reason": apReason, "action_id": act.ID}); err != nil {
			return act, err
		}
		sctx.Change = nil
		r = s.chain.Evaluate(sctx)
	}
	if r != nil {
		var rerr error
		remedy := "request approval from approver role"
		switch {
		case holdGuard(r) && act.RequiresApproval:
			// approval is needed anyway: report it, naming the recent human change
			r = &domain.Refusal{Guard: domain.GuardApproval, Reason: "named human approval of this exact action required"}
			fallthrough
		case r.Guard == domain.GuardApproval:
			rerr = &domain.ApprovalMissingError{Status: inc.Status}
			d := &Detailed{Err: rerr, Status: inc.Status, Guard: r.Guard, Detail: r.Reason + "; remedy: " + remedy}
			if chg != nil && chg.IsHuman {
				d.Human, d.ChangedAt = chg.Author, chg.At
				d.Detail = fmt.Sprintf("%s; target %s was changed by %s %d minutes ago (emergency=%t); remedy: %s", r.Reason, act.Target, chg.Author, age, chg.IsEmergency, remedy)
			}
			rerr = d
		case holdGuard(r):
			rerr = &Detailed{Err: &domain.RecentHumanChangeError{Human: chg.Author, ChangedAt: chg.At}, Status: inc.Status, Guard: r.Guard, Human: chg.Author, ChangedAt: chg.At,
				Detail: fmt.Sprintf("target %s was changed by %s %d minutes ago (hold %s, emergency=%t); the platform only proposes. Remedy: %s", act.Target, chg.Author, age, domain.FormatDuration(s.d.Policy.Safety.HumanChangeHold), chg.IsEmergency, remedy)}
		default:
			rerr = &Detailed{Err: &domain.InvalidTransitionError{From: inc.Status, To: domain.StatusExecuting}, Status: inc.Status, Guard: r.Guard, Detail: r.Guard + ": " + r.Reason}
		}
		return act, s.refuse(tx, &inc, pi, ai, r.Guard, r.Reason, r.Escalate, a.Name, rerr)
	}
	hold := inc.Plans[pi].Hold && inc.Status == domain.StatusVerifying
	if !hold { // a held step runs while the incident stays VERIFYING
		terr := domain.Transition(inc.Status, domain.StatusExecuting, domain.TransitionContext{Actor: domain.ActorHuman, PlanRequiresApproval: act.RequiresApproval, HasApproval: ap != nil && ap.Approved})
		if terr != nil {
			return act, s.refuse(tx, &inc, pi, ai, "state", terr.Error(), false, a.Name, terr)
		}
		inc.Status = domain.StatusExecuting
	}
	*incp = inc
	return act, nil
}

// queueAction records the action as queued (incident EXECUTING), its history event and the
// action.execute outbox message in the caller's transaction; the worker performs the side effect.
func (s *Service) queueAction(tx ports.Tx, a Actor, inc domain.Incident, pi, ai int, act domain.Action, prior domain.ActionState, prevStatus domain.Status, key, hash string) (int, any, error) {
	act.State, act.Refusal = domain.ActionQueued, nil
	inc.Plans[pi].Actions[ai] = act
	planID := inc.Plans[pi].ID
	if err := s.hist(tx, inc.ID, "action_queued", a.Name, map[string]any{"plan_id": planID, "action_id": act.ID, "kind": string(act.Kind), "target": act.Target, "idempotency_key": key}); err != nil {
		return 0, nil, err
	}
	inc = normalize(inc)
	if err := tx.SaveIncident(inc); err != nil {
		return 0, nil, err
	}
	payload := marshalJSON(execMsg{IncidentID: inc.ID, PlanID: planID, ActionID: act.ID, Key: key, Hash: hash, Actor: a.Name, Role: a.Role, PriorState: string(prior), PrevStatus: string(prevStatus)})
	if err := tx.Enqueue(ports.OutboxMessage{Aggregate: inc.ID, Topic: TopicExecute, Payload: payload}); err != nil {
		return 0, nil, err
	}
	return 202, json.RawMessage(marshalJSON(inc)), nil
}

// runAction performs the remediation through the Remediation port (idempotent on key) and records the
// result, history and outbox notification. Used inline (EXECUTION_MODE=inline) and by the worker.
func (s *Service) runAction(ctx context.Context, tx ports.Tx, a Actor, inc domain.Incident, pi, ai int, act domain.Action, planID, key, hash string) (int, any, error) {
	rctx, endRem := s.d.Instrument.Stage(ctx, "remediate")
	rctx, cancel := context.WithTimeout(ports.ContextWithScenario(rctx, inc.Scenario), s.d.Policy.ActionTimeout)
	before, after, aerr := s.d.Remediation.Apply(rctx, act, key, false)
	endRem(aerr)
	payload := map[string]any{"plan_id": planID, "action_id": act.ID, "kind": string(act.Kind), "target": act.Target, "before": before, "after": after, "idempotency_key": key}
	status := "executed"
	switch {
	case aerr != nil:
		status = "failed"
		act.State = domain.ActionFailed
		if cerr := s.d.Remediation.Compensate(rctx, act, key); cerr == nil && act.Reversible {
			act.State = domain.ActionCompensated
			s.d.Instrument.Revert("compensated")
		}
		payload["error"], payload["state"] = aerr.Error(), string(act.State)
		if err := s.hist(tx, inc.ID, "action_failed", a.Name, payload); err != nil {
			cancel()
			return 0, nil, err
		}
		inc.Status, inc.Plans[pi].Status = domain.StatusEscalated, domain.PlanEscalated // no retry loop: a failed fix goes to a human
		if err := s.hist(tx, inc.ID, domain.EvIncidentEscalated, "platform", map[string]any{"reason": "remediation failed: " + aerr.Error()}); err != nil {
			cancel()
			return 0, nil, err
		}
	default:
		act.State = domain.ActionExecuted
		act.Refusal = nil
		inc.Plans[pi].Status = domain.PlanExecuted
		inc.Status = domain.StatusVerifying
		if act.Kind == domain.ActEscalate {
			inc.Status = domain.StatusEscalated
		}
		if err := s.hist(tx, inc.ID, domain.EvActionExecuted, a.Name, payload); err != nil {
			cancel()
			return 0, nil, err
		}
	}
	cancel()
	inc.Plans[pi].Actions[ai] = act
	inc.ProcessingState = "idle"
	inc = normalize(inc)
	if err := tx.SaveIncident(inc); err != nil {
		return 0, nil, err
	}
	body := marshalJSON(inc)
	if err := tx.RecordExecution(ports.ActionExecution{Key: key, IncidentID: inc.ID, ActionID: act.ID, RequestHash: hash, Status: status, Response: body}); err != nil {
		return 0, nil, err
	}
	topic := TopicExecuted
	if inc.Status == domain.StatusEscalated {
		topic = TopicEscalated
	}
	if err := tx.Enqueue(ports.OutboxMessage{Aggregate: inc.ID, Topic: topic, Payload: marshalJSON(map[string]string{"incident_id": inc.ID, "action_id": act.ID})}); err != nil {
		return 0, nil, err
	}
	return 200, json.RawMessage(body), nil
}

// ---- verification, closure, takeover, kill switch ----

func (s *Service) Close(ctx context.Context, a Actor, key, id string, req ClosureReq) (Result, error) {
	f := map[string]string{}
	if key == "" {
		key = req.IdempotencyKey
	}
	req.IdempotencyKey = ""
	if strings.TrimSpace(req.Summary) == "" {
		f["summary"] = "required"
	} else if len(req.Summary) > 4000 {
		f["summary"] = "too long (max 4000)"
	}
	m, err := s.begin(ctx, a, id, "closure", key, req, f)
	if err != nil {
		return Result{}, err
	}
	return s.mutate(ctx, m, func(tx ports.Tx) (int, any, error) {
		if err := need(a, "operator"); err != nil { // closing is a human decision
			return 0, nil, err
		}
		inc, err := tx.Incident(id)
		if err != nil {
			return 0, nil, err
		}
		v := inc.Verification
		if v == nil || !v.CauseRemoved || !v.SymptomResolved {
			reason := "closure requires a recorded verification with cause removed and symptom resolved"
			if v != nil && v.CauseRemoved && !v.SymptomResolved {
				reason = "cause removed but symptom persists: closure is blocked until symptom_resolved is measured true"
			}
			return 0, nil, s.refuse(tx, &inc, -1, -1, "verification", reason, false, a.Name, &domain.VerificationMissingError{Reason: reason})
		}
		if err := domain.Transition(inc.Status, domain.StatusResolved, domain.TransitionContext{Actor: domain.ActorHuman, HasVerification: true, HasClosure: true}); err != nil {
			return 0, nil, wrap(inc, err)
		}
		inc.Status = domain.StatusResolved
		// Budget by incident duration: the longer of the measured window and onset-to-close.
		now := s.now()
		dur := inc.Indicator.WindowEnd.Sub(inc.Indicator.WindowStart)
		if d := now.Sub(inc.CreatedAt); d > dur {
			dur = d
		}
		cons, consMin, rem, remMin := domain.ClosureBudget(inc.Indicator.BurnRate, inc.Indicator.Objective, s.budgetPeriod(), dur)
		inc.Closure = &domain.Closure{Summary: req.Summary, ClosedBy: a.Name, ClosedAt: now, DurationMinutes: dur.Minutes(),
			BudgetConsumedFraction: cons, BudgetConsumedMinutes: consMin, BudgetRemainingFraction: rem, BudgetRemainingMinutes: remMin}
		s.d.Instrument.Burn(id, inc.Service, 0)
		if err := s.hist(tx, id, domain.EvIncidentResolved, a.Name, map[string]any{"summary": req.Summary, "duration_minutes": inc.Closure.DurationMinutes,
			"budget_consumed_fraction": cons, "budget_consumed_minutes": consMin, "budget_remaining_fraction": rem, "budget_remaining_minutes": remMin}); err != nil {
			return 0, nil, err
		}
		if err := tx.Enqueue(ports.OutboxMessage{Aggregate: id, Topic: TopicResolved, Payload: marshalJSON(map[string]string{"incident_id": id})}); err != nil {
			return 0, nil, err
		}
		if err := tx.SaveIncident(normalize(inc)); err != nil {
			return 0, nil, err
		}
		return 200, normalize(inc), nil
	})
}

func (s *Service) Takeover(ctx context.Context, a Actor, key, id string, req TakeoverReq) (Result, error) {
	if key == "" {
		key = req.IdempotencyKey
	}
	m, err := s.begin(ctx, a, id, "takeover", key, struct{}{}, map[string]string{})
	if err != nil {
		return Result{}, err
	}
	return s.mutate(ctx, m, func(tx ports.Tx) (int, any, error) {
		if err := need(a, "operator"); err != nil {
			return 0, nil, err
		}
		inc, err := tx.Incident(id)
		if err != nil {
			return 0, nil, err
		}
		if inc.Status == domain.StatusResolved {
			return 0, nil, wrap(inc, &domain.InvalidTransitionError{From: inc.Status, To: inc.Status})
		}
		from := inc.Autonomy
		inc.Autonomy = domain.L0
		if err := s.hist(tx, id, "incident_takeover", a.Name, map[string]any{"autonomy_from": string(from), "autonomy_to": "L0"}); err != nil {
			return 0, nil, err
		}
		if err := tx.SaveIncident(normalize(inc)); err != nil {
			return 0, nil, err
		}
		return 200, normalize(inc), nil
	})
}

func (s *Service) KillSwitch(ctx context.Context, a Actor, key string, req KillSwitchReq) (Result, error) {
	f := map[string]string{}
	if key == "" {
		key = req.IdempotencyKey
	}
	req.IdempotencyKey = ""
	if req.Engaged == nil {
		f["engaged"] = "required"
	}
	reasonField(f, req.Reason)
	validKey(key, f)
	if len(f) > 0 {
		return Result{}, &domain.ValidationError{Fields: f}
	}
	cs, err := s.Control(ctx)
	if err != nil {
		return Result{}, err
	}
	m := mutation{scope: "global", key: key, hash: hashOf("kill-switch", req), actor: a, op: "kill-switch"}
	return s.mutate(ctx, m, func(tx ports.Tx) (int, any, error) {
		if err := need(a, "admin"); err != nil {
			return 0, nil, err
		}
		if err := tx.SetControl(ports.Control{KillSwitch: *req.Engaged, UpdatedBy: a.Name}); err != nil {
			return 0, nil, err
		}
		n := 0
		if *req.Engaged {
			var err error
			if n, err = tx.SetAllAutonomy(domain.L0); err != nil {
				return 0, nil, err
			}
		}
		if err := s.hist(tx, "control", "kill_switch", a.Name, map[string]any{"engaged": *req.Engaged, "reason": req.Reason, "incidents_lowered": n}); err != nil {
			return 0, nil, err
		}
		cs.KillSwitch = *req.Engaged
		return 200, cs, nil
	})
}

// isAgent reports whether an actor name is the automation itself; agents can never approve.
func isAgent(name string) bool {
	n := strings.ToLower(name)
	return strings.HasPrefix(n, "agent") || strings.HasPrefix(n, "auto") || strings.HasPrefix(n, "platform")
}

// Reopen returns a RESOLVED or ESCALATED incident to ATTRIBUTING (statement lines 694-695, 751).
// The original closure and every earlier reopen reason are preserved. Idempotent via the
// Idempotency-Key; a second reopen with a new key on an already reopened incident is 409.
func (s *Service) Reopen(ctx context.Context, a Actor, key, id string, req ReopenReq) (Result, error) {
	f := map[string]string{}
	if key == "" {
		key = req.IdempotencyKey
	}
	req.IdempotencyKey = ""
	reasonField(f, req.Reason)
	m, err := s.begin(ctx, a, id, "reopen", key, req, f)
	if err != nil {
		return Result{}, err
	}
	return s.mutate(ctx, m, func(tx ports.Tx) (int, any, error) {
		if err := need(a, "operator"); err != nil {
			return 0, nil, err
		}
		inc, err := tx.Incident(id)
		if err != nil {
			return 0, nil, err
		}
		if inc.Status != domain.StatusResolved && inc.Status != domain.StatusEscalated {
			return 0, nil, wrap(inc, &domain.InvalidTransitionError{From: inc.Status, To: domain.StatusAttributing})
		}
		from := inc.Status
		if err := domain.Transition(from, domain.StatusAttributing, domain.TransitionContext{Actor: domain.ActorHuman}); err != nil {
			return 0, nil, wrap(inc, err)
		}
		inc.Status, inc.ProcessingState = domain.StatusAttributing, "idle"
		inc.Verification = nil // the earlier recovery did not hold: it must be verified again
		inc.Reopens = append(inc.Reopens, domain.Reopening{At: s.now(), By: a.Name, Reason: req.Reason, From: from})
		if err := s.hist(tx, id, domain.EvIncidentReopened, a.Name, map[string]any{"reason": req.Reason, "from": string(from), "reopen_count": len(inc.Reopens)}); err != nil {
			return 0, nil, err
		}
		if err := tx.Enqueue(ports.OutboxMessage{Aggregate: id, Topic: TopicAttribute, Payload: marshalJSON(map[string]string{"incident_id": id})}); err != nil {
			return 0, nil, err
		}
		if err := tx.SaveIncident(normalize(inc)); err != nil {
			return 0, nil, err
		}
		return 200, normalize(inc), nil
	})
}

// ResolveFromIssue resolves an incident whose auto-filed GitHub issue was closed. The close is an
// authenticated (signed webhook) human decision made outside the console, so the verification
// gate of Close is not applied and the edge is recorded explicitly in history. Only off-path or
// late-stage statuses resolve; an already RESOLVED incident is a no-op success.
func (s *Service) ResolveFromIssue(ctx context.Context, incidentID, actor, note, key string) (Result, error) {
	a := Actor{Name: "github:" + actor, Role: "operator"}
	m, err := s.begin(ctx, a, incidentID, "github_issue_close", key, map[string]string{"actor": actor, "note": note}, map[string]string{})
	if err != nil {
		return Result{}, err
	}
	return s.mutate(ctx, m, func(tx ports.Tx) (int, any, error) {
		inc, err := tx.Incident(incidentID)
		if err != nil {
			return 0, nil, err
		}
		switch inc.Status {
		case domain.StatusResolved:
			return 200, normalize(inc), nil
		case domain.StatusNeedsReview, domain.StatusEscalated, domain.StatusVerifying, domain.StatusAwaitingApproval:
		default:
			return 0, nil, wrap(inc, &domain.InvalidTransitionError{From: inc.Status, To: domain.StatusResolved})
		}
		from := inc.Status
		inc.Status = domain.StatusResolved
		now := s.now()
		dur := inc.Indicator.WindowEnd.Sub(inc.Indicator.WindowStart)
		if d := now.Sub(inc.CreatedAt); d > dur {
			dur = d
		}
		summary := note
		if summary == "" {
			summary = "resolved via GitHub issue close by " + actor
		}
		cons, consMin, rem, remMin := domain.ClosureBudget(inc.Indicator.BurnRate, inc.Indicator.Objective, s.budgetPeriod(), dur)
		inc.Closure = &domain.Closure{Summary: summary, ClosedBy: a.Name, ClosedAt: now, DurationMinutes: dur.Minutes(),
			BudgetConsumedFraction: cons, BudgetConsumedMinutes: consMin, BudgetRemainingFraction: rem, BudgetRemainingMinutes: remMin}
		s.d.Instrument.Burn(incidentID, inc.Service, 0)
		if err := s.hist(tx, incidentID, domain.EvIncidentResolved, a.Name, map[string]any{"summary": summary, "source": "github_issue_close", "from_status": string(from),
			"duration_minutes": dur.Minutes(), "budget_consumed_fraction": cons, "budget_consumed_minutes": consMin, "budget_remaining_fraction": rem, "budget_remaining_minutes": remMin}); err != nil {
			return 0, nil, err
		}
		if err := tx.Enqueue(ports.OutboxMessage{Aggregate: incidentID, Topic: TopicResolved, Payload: marshalJSON(map[string]string{"incident_id": incidentID})}); err != nil {
			return 0, nil, err
		}
		if err := tx.SaveIncident(normalize(inc)); err != nil {
			return 0, nil, err
		}
		return 200, normalize(inc), nil
	})
}

// ReopenFromIssue moves a RESOLVED incident back to NEEDS_REVIEW when its GitHub issue is reopened.
// Any other status is a no-op success.
func (s *Service) ReopenFromIssue(ctx context.Context, incidentID, actor, note, key string) (Result, error) {
	a := Actor{Name: "github:" + actor, Role: "operator"}
	m, err := s.begin(ctx, a, incidentID, "github_issue_reopen", key, map[string]string{"actor": actor, "note": note}, map[string]string{})
	if err != nil {
		return Result{}, err
	}
	return s.mutate(ctx, m, func(tx ports.Tx) (int, any, error) {
		inc, err := tx.Incident(incidentID)
		if err != nil {
			return 0, nil, err
		}
		if inc.Status != domain.StatusResolved {
			return 200, normalize(inc), nil
		}
		inc.Status = domain.StatusNeedsReview
		inc.Closure = nil
		inc.Verification = nil
		if err := s.hist(tx, incidentID, domain.EvIncidentReopened, a.Name, map[string]any{"source": "github_issue_reopen", "from": string(domain.StatusResolved), "to": string(domain.StatusNeedsReview), "note": note}); err != nil {
			return 0, nil, err
		}
		if err := tx.SaveIncident(normalize(inc)); err != nil {
			return 0, nil, err
		}
		return 200, normalize(inc), nil
	})
}

// ValidIssueStatus reports whether s is a known incident status that a GitHub issue status may set.
func ValidIssueStatus(s domain.Status) bool {
	switch s {
	case domain.StatusDetected, domain.StatusAttributing, domain.StatusAttributed, domain.StatusNeedsReview, domain.StatusPlanning,
		domain.StatusAwaitingApproval, domain.StatusExecuting, domain.StatusVerifying, domain.StatusResolved, domain.StatusEscalated:
		return true
	}
	return false
}

// SetStatusFromIssue sets an incident's status directly from a GitHub issue status change (the
// signed webhook is the authentication). Unknown targets are rejected; a target equal to the
// current status is a no-op. RESOLVED goes through ResolveFromIssue so closure and TopicResolved
// are produced exactly as for an issue close.
func (s *Service) SetStatusFromIssue(ctx context.Context, incidentID string, target domain.Status, actor, note, key string) (Result, error) {
	if !ValidIssueStatus(target) {
		return Result{}, &domain.ValidationError{Fields: map[string]string{"status": "unknown target status " + string(target)}}
	}
	if target == domain.StatusResolved {
		return s.ResolveFromIssue(ctx, incidentID, actor, note, key)
	}
	a := Actor{Name: "github:" + actor, Role: "operator"}
	m, err := s.begin(ctx, a, incidentID, "github_issue_status", key, map[string]string{"actor": actor, "note": note, "target": string(target)}, map[string]string{})
	if err != nil {
		return Result{}, err
	}
	return s.mutate(ctx, m, func(tx ports.Tx) (int, any, error) {
		inc, err := tx.Incident(incidentID)
		if err != nil {
			return 0, nil, err
		}
		if inc.Status == target {
			return 200, normalize(inc), nil
		}
		from := inc.Status
		if from == domain.StatusResolved {
			inc.Closure = nil
			inc.Verification = nil
		}
		inc.Status = target
		if err := s.hist(tx, incidentID, "incident_status_set", a.Name, map[string]any{"source": "github_issue_status", "from": string(from), "to": string(target), "note": note}); err != nil {
			return 0, nil, err
		}
		if err := tx.SaveIncident(normalize(inc)); err != nil {
			return 0, nil, err
		}
		return 200, normalize(inc), nil
	})
}
