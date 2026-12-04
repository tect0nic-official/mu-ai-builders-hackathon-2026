package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

const (
	TopicAttribute = "attribute"
	TopicExecuted  = "action.executed"
	TopicResolved  = "incident.resolved"
	TopicEscalated = "incident.escalated"
)

func (s *Service) observe(ctx context.Context, sc *ports.Scenario) (domain.SLIResult, error) {
	slo, ok := s.d.Policy.Services[s.edge]
	if !ok {
		return domain.SLIResult{}, errors.New("edge service missing from policy")
	}
	return domain.ComputeSLI(domain.SLIInput{Service: s.edge, MeasuredAt: slo.MeasuredAt, Objective: slo.Objective,
		WindowStart: sc.WindowStart, WindowEnd: sc.WindowEnd, BudgetWindow: time.Duration(slo.WindowDays) * 24 * time.Hour,
		Rules: s.d.Policy.Rules, Tiers: s.d.Policy.Tiers, Observations: sc.Observations})
}

// Observe computes the indicator for a scenario window (GET /observations).
func (s *Service) Observe(ctx context.Context, scenario string) (domain.Indicator, error) {
	if scenario == "" {
		return domain.Indicator{}, &domain.ValidationError{Fields: map[string]string{"scenario": "required"}}
	}
	sc, err := s.d.Scenarios.Scenario(ctx, scenario)
	if err != nil {
		return domain.Indicator{}, err
	}
	res, err := s.observe(ctx, sc)
	if err != nil {
		return domain.Indicator{}, err
	}
	i := normalize(domain.Incident{Indicator: res.Indicator})
	return i.Indicator, nil
}

func (s *Service) pageThreshold() float64 {
	for _, t := range s.d.Policy.Tiers {
		if t.Tier == 1 {
			return t.Factor
		}
	}
	if len(s.d.Policy.Tiers) > 0 {
		return s.d.Policy.Tiers[0].Factor
	}
	return 0
}

func subset(sc *ports.Scenario) bool { return sc.CanaryRoutes || len(sc.Pods) > 0 }

// RunScenario ingests a scenario fixture and creates an incident in DETECTED.
func (s *Service) RunScenario(ctx context.Context, a Actor, key, id string) (Result, error) {
	f := map[string]string{}
	validKey(key, f)
	if id == "" {
		f["scenario"] = "required"
	}
	if len(f) > 0 {
		return Result{}, &domain.ValidationError{Fields: f}
	}
	cctx, endCollect := s.d.Instrument.Stage(ctx, "collect")
	sc, err := s.d.Scenarios.Scenario(cctx, id) // id resolution: 404, never substituted
	endCollect(err)
	if err != nil {
		return Result{}, err
	}
	octx, endObserve := s.d.Instrument.Stage(ctx, "observe")
	res, err := s.observe(octx, sc)
	endObserve(err)
	if err != nil {
		return Result{}, err
	}
	ind := res.Indicator
	if ind.NoData || ind.RawRequests == 0 {
		return Result{}, &domain.ValidationError{Fields: map[string]string{"scenario": "no traffic in the observation window"}}
	}
	_, endCorr := s.d.Instrument.Stage(ctx, "correlate")
	affected := map[string]bool{}
	for _, o := range sc.Observations {
		if o.Error && o.Service != "" {
			affected[o.Service] = true
		}
	}
	svcs := []string{}
	for n := range affected {
		svcs = append(svcs, n)
	}
	if len(svcs) == 0 {
		svcs = []string{s.edge}
	}
	blast := domain.ComputeBlastRadius(domain.BlastInput{Indicator: ind, AffectedServices: svcs, UpstreamTotal: sc.UpstreamTotal, UpstreamRetry: sc.UpstreamRetry})
	sev := domain.ClassifySeverity(domain.SeverityInput{BurnRate: ind.BurnRate, PageThreshold: s.pageThreshold(), Subset: subset(sc), UserVisible: blast.UserVisible})
	endCorr(nil)
	ctl, err := s.Control(ctx)
	if err != nil {
		return Result{}, err
	}
	aut := domain.EffectiveAutonomy(ctl.DefaultAutonomy, ctl.KillSwitch)
	req := map[string]string{"scenario": id}
	return s.mutate(ctx, mutation{scope: "global", key: key, hash: hashOf("scenario.run", req), actor: a, op: "scenario.run"}, func(tx ports.Tx) (int, any, error) {
		if err := need(a, "operator"); err != nil {
			return 0, nil, err
		}
		incID, err := tx.NextID("INC")
		if err != nil {
			return 0, nil, err
		}
		now := s.now()
		inc := domain.Incident{ID: incID, Scenario: id, Service: s.edge, Status: domain.StatusDetected, ProcessingState: "idle",
			Severity: sev, Autonomy: aut, Indicator: ind, BlastRadius: &blast, BudgetConsumed: ind.BudgetConsumed, CreatedAt: now, UpdatedAt: now,
			Summary: fmt.Sprintf("%s: %.2f%% user-visible errors (raw %.2f%%), burn %.1fx, scenario %s", s.edge, ind.UserVisible.ErrorRate*100, ind.RawErrorRate*100, ind.BurnRate, id)}
		inc = normalize(inc)
		if err := tx.SaveIncident(inc); err != nil {
			return 0, nil, err
		}
		if err := s.hist(tx, incID, domain.EvIncidentDetected, a.Name, map[string]any{"scenario": id, "severity": string(sev), "autonomy": string(aut)}); err != nil {
			return 0, nil, err
		}
		if err := s.hist(tx, incID, domain.EvIndicatorComputed, a.Name, map[string]any{"burn_rate": ind.BurnRate, "raw_error_rate": ind.RawErrorRate,
			"user_visible_error_rate": ind.UserVisible.ErrorRate, "budget_consumed_fraction": ind.BudgetConsumed}); err != nil {
			return 0, nil, err
		}
		payload, _ := json.Marshal(map[string]string{"incident_id": incID})
		if err := tx.Enqueue(ports.OutboxMessage{Aggregate: incID, Topic: TopicAttribute, Payload: payload}); err != nil {
			return 0, nil, err
		}
		s.d.Instrument.Burn(incID, s.edge, ind.BurnRate)
		return 201, inc, nil
	})
}

var confidences = map[string]bool{"high": true, "medium": true, "low": true, "insufficient_evidence": true}

// checkAttribution validates untrusted reasoning output against schema and known evidence ids.
func checkAttribution(att *domain.Attribution, known map[string]bool) error {
	if !confidences[att.Confidence] {
		return fmt.Errorf("unknown confidence %q", att.Confidence)
	}
	for _, e := range att.Evidence {
		if !known[e.ID] {
			return fmt.Errorf("evidence id %q was not provided", e.ID)
		}
	}
	if att.Confidence != "insufficient_evidence" && (att.ObjectName == "" || att.Field == "" || len(att.Evidence) == 0) {
		return errors.New("attribution without object, field and evidence")
	}
	switch att.ReasoningAdapter {
	case "llm", "rules", "fault":
	default:
		att.ReasoningAdapter = "rules"
	}
	att.Status = "proposed"
	return nil
}

func insufficient(narrative string) *domain.Attribution {
	return &domain.Attribution{Confidence: "insufficient_evidence", Narrative: narrative, ReasoningAdapter: "rules", Status: "proposed"}
}

// Attribute runs the reasoning adapter for a DETECTED incident (worker). Safe to re-run.
func (s *Service) Attribute(ctx context.Context, id string) error {
	var started bool
	if err := s.withRetry(ctx, id, func() error {
		started = false
		return s.d.Store.InTx(ctx, func(tx ports.Tx) error {
			inc, err := tx.Incident(id)
			if err != nil {
				return err
			}
			if inc.Status != domain.StatusDetected && inc.Status != domain.StatusAttributing {
				return nil
			}
			if inc.Status == domain.StatusDetected {
				if err := domain.Transition(inc.Status, domain.StatusAttributing, domain.TransitionContext{Actor: domain.ActorPlatform}); err != nil {
					return err
				}
				inc.Status = domain.StatusAttributing
			}
			inc.ProcessingState = "processing"
			started = true
			return tx.SaveIncident(inc)
		})
	}); err != nil || !started {
		return err
	}
	inc, err := s.d.Store.Incident(ctx, id)
	if err != nil {
		return err
	}
	sc, err := s.d.Scenarios.Scenario(ctx, inc.Scenario)
	if err != nil {
		return err
	}
	rctx, endCorr := s.d.Instrument.Stage(ctx, "correlate")
	var changes []ports.Change
	known := map[string]bool{}
	for _, c := range sc.Changes {
		if !c.At.After(sc.WindowEnd) {
			changes = append(changes, c)
		}
	}
	for _, e := range sc.Evidence {
		known[e.ID] = true
	}
	endCorr(nil)
	actx, endAttr := s.d.Instrument.Stage(rctx, "attribute")
	actx, cancel := context.WithTimeout(actx, s.d.Policy.ReasoningTimout)
	att, rerr := s.d.Reasoning.Attribute(actx, ports.AttributionRequest{Incident: inc, Changes: changes, Evidence: sc.Evidence})
	cancel()
	endAttr(rerr)
	var reason string
	out := &att
	switch {
	case rerr != nil:
		reason = "reasoning unavailable: " + rerr.Error()
		out = insufficient("reasoning adapter unavailable; manual review required")
	default:
		if verr := checkAttribution(out, known); verr != nil {
			reason = "reasoning output rejected: " + verr.Error()
			out = insufficient("reasoning output rejected by validation; manual review required")
		}
	}
	s.d.Instrument.Degraded(reason != "")
	needs := out.Confidence == "insufficient_evidence"
	return s.withRetry(ctx, id, func() error {
		return s.d.Store.InTx(ctx, func(tx ports.Tx) error {
			cur, err := tx.Incident(id)
			if err != nil {
				return err
			}
			if cur.Status != domain.StatusAttributing {
				return nil
			}
			next := domain.StatusAttributed
			if needs {
				next = domain.StatusNeedsReview
			}
			if err := domain.Transition(cur.Status, next, domain.TransitionContext{Actor: domain.ActorPlatform}); err != nil {
				return err
			}
			cur.Status, cur.Attribution, cur.ProcessingState = next, out, "idle"
			sev := domain.ClassifySeverity(domain.SeverityInput{BurnRate: cur.Indicator.BurnRate, PageThreshold: s.pageThreshold(), Subset: subset(sc), NeedsReview: needs})
			if sev != cur.Severity {
				if err := s.hist(tx, id, domain.EvSeverityChanged, "platform", map[string]any{"from": string(cur.Severity), "to": string(sev), "reason": "attribution outcome"}); err != nil {
					return err
				}
				cur.Severity = sev
			}
			ev := make([]string, 0, len(out.Evidence))
			for _, e := range out.Evidence {
				ev = append(ev, e.ID)
			}
			p := map[string]any{"confidence": out.Confidence, "adapter": out.ReasoningAdapter, "evidence": ev, "object": out.ObjectKind + "/" + out.ObjectName, "field": out.Field}
			if reason != "" {
				p["degraded"] = reason
			}
			if err := s.hist(tx, id, domain.EvCauseAttributed, "platform", p); err != nil {
				return err
			}
			return tx.SaveIncident(normalize(cur))
		})
	})
}

// ProcessOutbox claims and handles pending outbox messages; returns how many succeeded.
func (s *Service) ProcessOutbox(ctx context.Context, limit int) (int, error) {
	msgs, err := s.d.Store.ClaimOutbox(ctx, limit, 2*time.Minute, 8)
	if err != nil {
		return 0, err
	}
	done := 0
	for _, m := range msgs {
		herr := s.handle(ctx, m)
		if herr == nil {
			if err := s.d.Store.CompleteOutbox(ctx, m.ID); err != nil {
				s.d.Log.ErrorContext(ctx, "outbox complete", "id", m.ID, "err", err)
				continue
			}
			done++
			continue
		}
		backoff := time.Second << min(m.Attempts, 6)
		s.d.Log.WarnContext(ctx, "outbox handler failed", "id", m.ID, "topic", m.Topic, "attempts", m.Attempts, "err", herr)
		if err := s.d.Store.FailOutbox(ctx, m.ID, herr.Error(), backoff); err != nil {
			s.d.Log.ErrorContext(ctx, "outbox fail", "id", m.ID, "err", err)
		}
	}
	return done, nil
}

func (s *Service) handle(ctx context.Context, m ports.OutboxMessage) error {
	var p struct {
		IncidentID string `json:"incident_id"`
	}
	if err := json.Unmarshal(m.Payload, &p); err != nil {
		return nil // poison message: drop rather than retry forever
	}
	switch m.Topic {
	case TopicAttribute:
		return s.Attribute(ctx, p.IncidentID)
	case TopicExecuted, TopicResolved, TopicEscalated:
		s.d.Log.InfoContext(ctx, "notify", "topic", m.Topic, "incident", p.IncidentID)
	}
	return nil
}

// SweepApprovals escalates incidents whose approval request timed out. It never approves.
func (s *Service) SweepApprovals(ctx context.Context) (int, error) {
	timeout := s.d.Policy.ApprovalTimeout
	if timeout <= 0 {
		return 0, nil
	}
	list, err := s.d.Store.ListIncidents(ctx, string(domain.StatusAwaitingApproval), "", "")
	if err != nil {
		return 0, err
	}
	n := 0
	for _, i := range list {
		if !domain.ApprovalExpired(i.UpdatedAt, s.now(), timeout) {
			continue
		}
		id := i.ID
		err := s.withRetry(ctx, id, func() error {
			return s.d.Store.InTx(ctx, func(tx ports.Tx) error {
				cur, err := tx.Incident(id)
				if err != nil {
					return err
				}
				if cur.Status != domain.StatusAwaitingApproval || !domain.ApprovalExpired(cur.UpdatedAt, s.now(), timeout) {
					return nil
				}
				if err := domain.Transition(cur.Status, domain.StatusEscalated, domain.TransitionContext{Actor: domain.ActorPlatform}); err != nil {
					return err
				}
				cur.Status = domain.StatusEscalated
				for pi := range cur.Plans {
					if cur.Plans[pi].Status == domain.PlanAwaitingApproval {
						cur.Plans[pi].Status = domain.PlanEscalated
					}
				}
				if err := s.hist(tx, id, domain.EvIncidentEscalated, "platform", map[string]any{"reason": "approval_timeout", "timeout": domain.FormatDuration(timeout)}); err != nil {
					return err
				}
				payload, _ := json.Marshal(map[string]string{"incident_id": id})
				if err := tx.Enqueue(ports.OutboxMessage{Aggregate: id, Topic: TopicEscalated, Payload: payload}); err != nil {
					return err
				}
				n++
				return tx.SaveIncident(cur)
			})
		})
		if err != nil {
			s.d.Log.WarnContext(ctx, "approval sweep", "incident", id, "err", err)
		}
	}
	return n, nil
}

func trim(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) > max {
		return s[:max]
	}
	return s
}
