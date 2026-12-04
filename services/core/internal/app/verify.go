package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// measured is the outcome of re-measuring recovery after the executed actions.
type measured struct {
	m            domain.VerificationMeasure
	causeRemoved bool
	symptomOK    bool
	reason       string
}

// measureRecovery asks the remediation system for the post-action telemetry and re-runs the same
// evaluators used at detection (R8) over the configured verification window.
func (s *Service) measureRecovery(ctx context.Context, inc domain.Incident) (*measured, error) {
	pol := s.d.Policy.Verification
	att := inc.Attribution
	if inc.Scenario == "" || att == nil || att.ObjectName == "" || att.Field == "" {
		return nil, nil
	}
	if pol.Window <= 0 {
		return nil, fmt.Errorf("verification.window is not configured")
	}
	pa, err := s.d.Remediation.PostAction(ctx, ports.PostActionQuery{Scenario: inc.Scenario, ObjectKind: att.ObjectKind, ObjectName: att.ObjectName,
		Field: att.Field, PreviousValue: att.PreviousValue, CurrentValue: att.CurrentValue, ChangedAt: att.ChangedAt, Window: pol.Window, BaselineErrorRate: pol.BaselineErrorRate})
	if err != nil {
		return nil, err
	}
	sv, ok := s.d.Policy.Services[s.edge]
	if !ok {
		return nil, fmt.Errorf("edge service missing from policy")
	}
	out := &measured{causeRemoved: pa.CauseRemoved}
	m := domain.VerificationMeasure{WindowStart: pa.Start, WindowEnd: pa.End, Window: domain.FormatDuration(pol.Window), Objective: sv.Objective,
		AllowedRate: 1 - sv.Objective, CauseEvidence: pa.Evidence}
	var breached []string
	if len(pa.Counters) > 0 {
		m.Evaluator = "counters"
		cfg := s.counterConfig().WithDefaults()
		cfg.Start, cfg.Step = pa.Start, pa.Step
		ev, err := domain.EvaluateCounters(cfg, pa.Counters)
		if err != nil {
			return nil, err
		}
		minEv := cfg.MinEvents
		for _, sli := range ev.SLIs {
			if sli.Kind == "latency" {
				continue
			}
			if sli.Kind == "availability" {
				m.Requests, m.Errors = sli.Events, sli.Errors
			}
			if sli.Events >= minEv && sli.Events > 0 && float64(sli.Errors)/float64(sli.Events) > 1-sli.Objective {
				breached = append(breached, fmt.Sprintf("%s (%d/%d errors)", sli.Name, sli.Errors, sli.Events))
			}
		}
		m.NoData = m.Requests == 0 || m.Requests < minEv
		m.UpstreamErrors = upstreamErrors(pa.Counters, cfg.RequestsName, s.edge)
		if m.UpstreamErrors > pol.UpstreamErrorMax {
			breached = append(breached, fmt.Sprintf("dependency 5xx still flowing (%d in window, tolerated %d)", m.UpstreamErrors, pol.UpstreamErrorMax))
		}
	} else {
		m.Evaluator = "observations"
		res, err := domain.ComputeSLI(domain.SLIInput{Service: s.edge, MeasuredAt: sv.MeasuredAt, Objective: sv.Objective, WindowStart: pa.Start, WindowEnd: pa.End,
			BudgetWindow: time.Duration(sv.WindowDays) * 24 * time.Hour, Rules: s.d.Policy.Rules, Tiers: s.d.Policy.Tiers, Observations: pa.Observations})
		if err != nil {
			return nil, err
		}
		m.Requests, m.Errors = res.Indicator.UserVisible.Requests, res.Indicator.UserVisible.Errors
		m.NoData = res.Indicator.NoData || m.Requests == 0
		if !m.NoData && res.Indicator.UserVisible.ErrorRate > m.AllowedRate {
			breached = append(breached, fmt.Sprintf("%s user-visible (%d/%d errors)", s.edge, m.Errors, m.Requests))
		}
		if !m.NoData {
			m.ErrorRate = res.Indicator.UserVisible.ErrorRate
		}
	}
	if m.Requests > 0 {
		m.ErrorRate = float64(m.Errors) / float64(m.Requests)
		m.BurnRate, _ = domain.BurnRate(m.ErrorRate, sv.Objective)
	}
	m.BreachedSLIs = breached
	switch {
	case m.NoData:
		out.reason = "no traffic (or too little) in the verification window: recovery cannot be confirmed"
		m.SymptomEvidence = out.reason
	case len(breached) > 0:
		m.SymptomEvidence = "above objective over " + m.Window + ": " + strings.Join(breached, "; ")
	default:
		out.symptomOK = true
		m.SymptomEvidence = fmt.Sprintf("user-visible error rate %.4f%% within the allowed %.4f%% over %s", m.ErrorRate*100, m.AllowedRate*100, m.Window)
	}
	out.m = m
	return out, nil
}

func hasKind(inc domain.Incident, k domain.ActionKind, states ...domain.ActionState) bool {
	for _, p := range inc.Plans {
		for _, a := range p.Actions {
			if a.Kind != k {
				continue
			}
			for _, st := range states {
				if a.State == st {
					return true
				}
			}
		}
	}
	return false
}

// Verify measures recovery (R12): cause removed and symptom resolved are computed from the
// post-action telemetry; operator fields are overrides and are labelled as such.
func (s *Service) Verify(ctx context.Context, a Actor, key, id string, req VerificationReq) (Result, error) {
	f := map[string]string{}
	if key == "" {
		key = req.IdempotencyKey
	}
	req.IdempotencyKey = ""
	if len(req.Notes) > 4000 {
		f["notes"] = "too long (max 4000)"
	}
	m, err := s.begin(ctx, a, id, "verification", key, req, f)
	if err != nil {
		return Result{}, err
	}
	pre, err := s.d.Store.Incident(ctx, id)
	if err != nil {
		return Result{}, err
	}
	var ms *measured
	if pre.Status == domain.StatusVerifying { // otherwise the transaction refuses with 409
		vctx, endMeasure := s.d.Instrument.Stage(ctx, "verify")
		cancel := func() {}
		if to := s.d.Policy.ActionTimeout; to > 0 {
			vctx, cancel = context.WithTimeout(vctx, to)
		}
		ms, err = s.measureRecovery(vctx, pre)
		cancel()
		endMeasure(err)
		if err != nil {
			return Result{}, err
		}
		if ms == nil && (req.CauseRemoved == nil || req.SymptomResolved == nil) {
			return Result{}, &domain.ValidationError{Fields: map[string]string{"cause_removed": "nothing measurable for this incident; supply cause_removed and symptom_resolved as operator overrides"}}
		}
	}
	return s.mutate(ctx, m, func(tx ports.Tx) (int, any, error) {
		if err := need(a, "operator"); err != nil {
			return 0, nil, err
		}
		inc, err := tx.Incident(id)
		if err != nil {
			return 0, nil, err
		}
		if inc.Status != domain.StatusVerifying {
			return 0, nil, &Detailed{Err: &domain.InvalidTransitionError{From: inc.Status, To: domain.StatusVerifying}, Status: inc.Status, Detail: "verification applies after an action was executed"}
		}
		if ms == nil && (req.CauseRemoved == nil || req.SymptomResolved == nil) {
			return 0, nil, &domain.ValidationError{Fields: map[string]string{"cause_removed": "nothing measurable for this incident; supply cause_removed and symptom_resolved as operator overrides"}}
		}
		v := domain.Verification{At: s.now(), Source: "measured"}
		if ms != nil {
			v.CauseRemoved, v.SymptomResolved, v.Measured = ms.causeRemoved, ms.symptomOK, &ms.m
		}
		if req.CauseRemoved != nil {
			if ms == nil || *req.CauseRemoved != v.CauseRemoved {
				v.Overrides = append(v.Overrides, "cause_removed")
			}
			v.CauseRemoved = *req.CauseRemoved
		}
		if req.SymptomResolved != nil {
			if ms == nil || *req.SymptomResolved != v.SymptomResolved {
				v.Overrides = append(v.Overrides, "symptom_resolved")
			}
			v.SymptomResolved = *req.SymptomResolved
		}
		if len(v.Overrides) > 0 {
			v.Source = "override"
		}
		noData := ms != nil && ms.m.NoData && len(v.Overrides) == 0
		p := map[string]any{"cause_removed": v.CauseRemoved, "symptom_resolved": v.SymptomResolved, "notes": req.Notes, "source": v.Source}
		if len(v.Overrides) > 0 {
			p["overrides"] = v.Overrides
		}
		if v.Measured != nil {
			p["measured"] = v.Measured
		}
		var heldPlan *domain.Plan
		switch {
		case !v.CauseRemoved:
			next := domain.StatusPlanning
			if k, ok := domain.NextRung("", triedKinds(inc)); !ok || k == domain.ActEscalate {
				next = domain.StatusEscalated // nothing left to try: no loop
			}
			if err := domain.Transition(inc.Status, next, domain.TransitionContext{Actor: domain.ActorHuman}); err != nil {
				return 0, nil, wrap(inc, err)
			}
			inc.Status = next
			p["next"] = string(next)
		case !v.SymptomResolved && !noData:
			// Cause removed, symptom persists (metastable): hold, propose held load-shedding, never loop.
			v.Metastable = true
			p["state"] = "cause removed, symptom persists"
			switch {
			case hasKind(inc, domain.ActShedLoad, domain.ActionExecuted, domain.ActionFailed, domain.ActionCompensated):
				if err := domain.Transition(inc.Status, domain.StatusEscalated, domain.TransitionContext{Actor: domain.ActorHuman}); err != nil {
					return 0, nil, wrap(inc, err)
				}
				inc.Status = domain.StatusEscalated
				p["next"] = string(inc.Status)
			case hasOpenHold(inc):
				p["held_plan_id"] = openHoldID(inc)
				v.HeldPlanID = openHoldID(inc)
			default:
				planID, err := tx.NextID("PLAN")
				if err != nil {
					return 0, nil, err
				}
				act, err := s.d.Policy.Recovery.NewAction(planID+"-A1", domain.ActShedLoad, target(inc))
				if err != nil {
					return 0, nil, err
				}
				act.HoldMinutes = int(s.d.Policy.Verification.Hold / time.Minute)
				heldPlan = &domain.Plan{ID: planID, IncidentID: id, Actions: []domain.Action{act}, Status: domain.PlanAwaitingApproval, CreatedBy: "platform", Hold: true}
				inc.Plans = append(inc.Plans, *heldPlan)
				v.HeldPlanID = planID
				p["held_plan_id"] = planID
			}
		case noData:
			p["state"] = "no data: stays VERIFYING, re-verify when traffic is present"
		}
		inc.Verification = &v
		if err := s.hist(tx, id, domain.EvRecoveryVerified, a.Name, p); err != nil {
			return 0, nil, err
		}
		if heldPlan != nil {
			if err := s.hist(tx, id, domain.EvPlanProposed, "platform", map[string]any{"plan_id": heldPlan.ID, "actions": []string{string(domain.ActShedLoad)}, "hold": true, "hold_minutes": heldPlan.Actions[0].HoldMinutes}); err != nil {
				return 0, nil, err
			}
			if err := s.hist(tx, id, domain.EvApprovalRequested, "platform", map[string]any{"plan_id": heldPlan.ID, "timeout": domain.FormatDuration(s.d.Policy.ApprovalTimeout)}); err != nil {
				return 0, nil, err
			}
		}
		if inc.Status == domain.StatusEscalated {
			if err := s.hist(tx, id, domain.EvIncidentEscalated, "platform", map[string]any{"reason": "recovery not verified and no further rungs"}); err != nil {
				return 0, nil, err
			}
		}
		if err := tx.SaveIncident(normalize(inc)); err != nil {
			return 0, nil, err
		}
		return 200, normalize(inc), nil
	})
}

func hasOpenHold(inc domain.Incident) bool { return openHoldID(inc) != "" }

func openHoldID(inc domain.Incident) string {
	for _, p := range inc.Plans {
		if p.Hold && (p.Status == domain.PlanAwaitingApproval || p.Status == domain.PlanApproved) {
			return p.ID
		}
	}
	return ""
}

// upstreamErrors sums 5xx the edge service saw from its dependencies (source-reporter series
// toward any other service) over the window; a retry storm shows up here after the cause is gone.
func upstreamErrors(series []domain.CounterSeries, requests, edge string) int64 {
	var total float64
	for _, c := range series {
		if c.Name != requests || c.Labels["reporter"] != "source" || c.Labels["destination_service"] == "" || c.Labels["destination_service"] == edge || !strings.HasPrefix(c.Labels["response_code"], "5") {
			continue
		}
		var first, last *float64
		for _, v := range c.Values {
			if v == nil {
				continue
			}
			if first == nil {
				first = v
			}
			last = v
		}
		if first != nil && *last >= *first {
			total += *last - *first
		}
	}
	return int64(total)
}
