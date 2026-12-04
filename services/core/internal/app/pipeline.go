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
	slo, ok := s.edgeSLO()
	if !ok {
		return domain.SLIResult{}, errors.New("edge service missing from policy")
	}
	res, err := domain.ComputeSLI(domain.SLIInput{Service: s.edge, MeasuredAt: slo.MeasuredAt, Objective: slo.Objective,
		WindowStart: sc.WindowStart, WindowEnd: sc.WindowEnd, BudgetWindow: time.Duration(slo.WindowDays) * 24 * time.Hour,
		Rules: s.d.Policy.Rules, Tiers: s.tiers(), LadderAssume: s.d.Policy.LadderAssume, Observations: sc.Observations})
	if err != nil {
		return res, err
	}
	canary, shed := domain.SideSignals(s.edge, sc.Observations) // errata 9: reported beside the SLI, never folded into it
	res.Indicator.CanaryHealth, res.Indicator.Shed = &canary, &shed
	return res, nil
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
	s.refreshSLO(ctx)
	res, err := s.observe(ctx, sc)
	if err != nil {
		return domain.Indicator{}, err
	}
	i := normalize(domain.Incident{Indicator: res.Indicator})
	return i.Indicator, nil
}

// severityInput derives SEV-1 from the burn ladder (both windows, page-action tier),
// never from a single window's burn (statement lines 301-303, 489-500, 548-549).
func severityInput(ind domain.Indicator, sc *ports.Scenario, needs bool, uv bool) domain.SeverityInput {
	in := domain.SeverityInput{Subset: subset(sc), NeedsReview: needs, UserVisible: uv}
	if r, ok := domain.PageFiring(ind.Ladder); ok {
		in.PageFiring, in.FiringTier, in.Threshold = true, r.Tier, r.Factor
	}
	return in
}

func (s *Service) budgetPeriod() time.Duration {
	return time.Duration(s.activeSLO().WindowDays) * 24 * time.Hour
}

// affectedRoutes lists routes that served user-visible failures (single pass).
func affectedRoutes(obs []domain.Observation) []string {
	seen := map[string]bool{}
	var out []string
	for i := range obs {
		o := &obs[i]
		if o.Error && o.Route != "" && !seen[o.Route] {
			seen[o.Route] = true
			out = append(out, o.Route)
		}
	}
	return out
}

func subset(sc *ports.Scenario) bool {
	return sc.CanaryRoutes || len(sc.Pods) > 0 || len(sc.Counters) > 0
}

// ---- typed stages (Pipes and Filters): detect -> measure SLI -> evaluate ladder -> blast radius ----

type sliMeasured struct {
	sc   *ports.Scenario
	ind  domain.Indicator
	slo  *domain.SLOEval
	sev  domain.Severity
	page *domain.LadderResult // page-action tier firing on both windows, when any
}

type blasted struct {
	sliMeasured
	blast     domain.BlastRadius
	sevReason string
}

// observed publishes StageCompleted when a stage finishes without stopping the chain.
func observed[I, O any](s *Service, entity string, st domain.Stage[I, O]) domain.Stage[I, O] {
	return domain.StageFunc[I, O]{N: st.Name(), F: func(ctx context.Context, in I) (O, *domain.Stop, error) {
		out, stop, err := st.Run(ctx, in)
		if err == nil && stop == nil {
			s.bus.Publish(ctx, domain.StageCompleted{Entity: entity, Stage: st.Name(), At: s.now()})
		}
		return out, stop, err
	}}
}

func (s *Service) detectStage() domain.Stage[string, *ports.Scenario] {
	return domain.StageFunc[string, *ports.Scenario]{N: "detect", F: func(ctx context.Context, id string) (*ports.Scenario, *domain.Stop, error) {
		cctx, end := s.d.Instrument.Stage(ctx, "collect")
		sc, err := s.d.Scenarios.Scenario(cctx, id) // id resolution: 404, never substituted
		end(err)
		return sc, nil, err
	}}
}

func (s *Service) measureStage() domain.Stage[*ports.Scenario, sliMeasured] {
	return domain.StageFunc[*ports.Scenario, sliMeasured]{N: "measure_sli", F: func(ctx context.Context, sc *ports.Scenario) (sliMeasured, *domain.Stop, error) {
		s.refreshSLO(ctx)
		octx, end := s.d.Instrument.Stage(ctx, "observe")
		m := sliMeasured{sc: sc}
		var err error
		if len(sc.Counters) > 0 { // Part II counters scenario
			m.ind, m.slo, m.sev, err = s.observeCounters(sc)
			domain.ApplyBudget(&m.ind, s.budgetPeriod())
		} else {
			var res domain.SLIResult
			res, err = s.observe(octx, sc)
			m.ind = res.Indicator
		}
		end(err)
		if err != nil {
			return m, nil, err
		}
		if m.ind.NoData || m.ind.RawRequests == 0 {
			return m, &domain.Stop{Stage: "measure_sli", Reason: "no traffic in the observation window"}, nil
		}
		return m, nil, nil
	}}
}

func (s *Service) ladderStage() domain.Stage[sliMeasured, sliMeasured] {
	return domain.StageFunc[sliMeasured, sliMeasured]{N: "evaluate_ladder", F: func(_ context.Context, m sliMeasured) (sliMeasured, *domain.Stop, error) {
		if r, ok := domain.PageFiring(m.ind.Ladder); ok {
			m.page = &r
		}
		return m, nil, nil
	}}
}

func (s *Service) blastStage() domain.Stage[sliMeasured, blasted] {
	return domain.StageFunc[sliMeasured, blasted]{N: "blast_radius", F: func(ctx context.Context, m sliMeasured) (blasted, *domain.Stop, error) {
		_, end := s.d.Instrument.Stage(ctx, "correlate")
		sc, ind := m.sc, m.ind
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
		blast := domain.ComputeBlastRadius(domain.BlastInput{Indicator: ind, AffectedServices: svcs, AffectedPods: sc.AffectedPods, AffectedRoutes: affectedRoutes(sc.Observations), UpstreamTotal: sc.UpstreamTotal, UpstreamRetry: sc.UpstreamRetry})
		out := blasted{sliMeasured: m, blast: blast, sevReason: "counter SLO alert policy (page alert on the aggregate burn ladder)"}
		if m.slo == nil {
			out.sev, out.sevReason = domain.ClassifySeverityReason(severityInput(ind, sc, false, blast.UserVisible))
		}
		end(nil)
		return out, nil, nil
	}}
}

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
	entity := "scenario:" + id
	chain := domain.Pipe(domain.Pipe(domain.Pipe(observed(s, entity, s.detectStage()), observed(s, entity, s.measureStage())), observed(s, entity, s.ladderStage())), observed(s, entity, s.blastStage()))
	bl, stop, err := chain.Run(ctx, id)
	if err != nil {
		return Result{}, err
	}
	if stop != nil {
		s.stageStop(ctx, entity, stop)
		return Result{}, &domain.ValidationError{Fields: map[string]string{"scenario": stop.Reason}}
	}
	ind, slo, sev, blast, sevReason := bl.ind, bl.slo, bl.sev, bl.blast, bl.sevReason
	ctl, err := s.Control(ctx)
	if err != nil {
		return Result{}, err
	}
	aut := domain.EffectiveAutonomy(ctl.DefaultAutonomy, ctl.KillSwitch)
	flap := bl.sc.Flap
	ind.Flap = flap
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
			Severity: sev, Autonomy: aut, Indicator: ind, SLOEval: slo, BlastRadius: &blast, BudgetConsumed: ind.BudgetConsumed, SeverityReason: sevReason, CreatedAt: now, UpdatedAt: now,
			Summary: fmt.Sprintf("%s: %.2f%% user-visible errors (raw %.2f%%), burn %.1fx, scenario %s", s.edge, ind.UserVisible.ErrorRate*100, ind.RawErrorRate*100, ind.BurnRate, id)}
		if slo != nil {
			if lat := slo.Firing("latency"); len(lat) > 0 {
				routes := map[string]bool{}
				var keys []string
				for _, a := range lat {
					if !routes[a.Key] {
						routes[a.Key] = true
						keys = append(keys, a.Key)
					}
				}
				inc.Summary += fmt.Sprintf(". Latency SLI fires on %s (%d route(s)); availability aggregate %s", strings.Join(keys, ", "), len(keys), map[bool]string{true: "also burning", false: "not burning"}[len(slo.Firing("burn")) > 0 && paging(slo)])
			}
		}
		if flap != nil {
			inc.Summary += ". " + flap.Note
		}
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

// normalizeAttribution applies defaults only; schema and evidence validation live in the
// reasoning adapters' guardrails (domain/guard), not here. Output is always a proposal.
func normalizeAttribution(att *domain.Attribution) error {
	if !confidences[att.Confidence] {
		return fmt.Errorf("unknown confidence %q", att.Confidence)
	}
	switch att.ReasoningAdapter {
	case "llm", "rules", "fault", "replay":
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
	for _, c := range sc.Changes {
		if !c.At.After(sc.WindowEnd) {
			changes = append(changes, c)
		}
	}
	endCorr(nil)
	actx, endAttr := s.d.Instrument.Stage(rctx, "attribute")
	actx, cancel := context.WithTimeout(actx, s.d.Policy.ReasoningTimout)
	before := s.rstatus()
	reasoner := s.d.Reasoning
	forced := sc.ReasoningAdapter == "fault" && s.d.FaultReasoning != nil
	if forced {
		reasoner = s.d.FaultReasoning
	}
	req := ports.AttributionRequest{Incident: inc, Changes: changes, Evidence: sc.Evidence}
	var rejections []ports.GuardRejection
	var att domain.Attribution
	var rerr error
	if gr, ok := reasoner.(ports.GuardedReasoning); ok && forced {
		att, rejections, rerr = gr.AttributeGuarded(actx, req)
	} else {
		att, rerr = reasoner.Attribute(actx, req)
	}
	cancel()
	endAttr(rerr)
	after := s.rstatus()
	var reason string
	out := &att
	switch {
	case rerr != nil:
		reason = "reasoning unavailable: " + rerr.Error()
		out = insufficient("reasoning adapter unavailable; manual review required")
	default:
		if verr := normalizeAttribution(out); verr != nil {
			reason = "reasoning output rejected: " + verr.Error()
			out = insufficient("reasoning output rejected by validation; manual review required")
		}
	}
	var applied *domain.AppliedCorrection
	if reason == "" {
		if recs, cerr := s.corrections(ctx); cerr == nil {
			applied = domain.ApplyCorrection(out, recs, id)
		}
	}
	s.d.Instrument.Degraded(reason != "" || after.Degraded)
	if len(after.Providers) == 0 && after.Adapter != "" {
		s.d.Instrument.Breaker(after.Adapter, after.BreakerCode)
	}
	for name, code := range after.Providers {
		s.d.Instrument.Breaker(name, code)
	}
	needs := out.Confidence == "insufficient_evidence"
	contended := sc.Flap != nil && sc.SelfHeal && reason == "" && !needs
	if contended { // two writers fight over the object: cite both and refuse to join the fight
		object := out.ObjectKind + "/" + out.ObjectName
		out.Evidence = append(out.Evidence, domain.ContentionEvidence("FLAP-"+id, sc.Flap, object))
		out.Narrative += " Contention: " + sc.Flap.Note + " The platform refuses to act on a path owned by a self-healing controller and escalates to a human."
	}
	switch {
	case reason != "":
		s.stageStop(ctx, id, &domain.Stop{Stage: "attribute", Reason: reason})
	case needs:
		s.stageStop(ctx, id, &domain.Stop{Stage: "attribute", Reason: "insufficient evidence: manual review required"})
	}
	prior := s.findRecurrence(ctx, id, inc.Service, out)
	terr := s.withRetry(ctx, id, func() error {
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
			cur.ReviewQuestion = ""
			if needs {
				cur.ReviewQuestion = reviewQuestion(changes, out)
			}
			if prior != nil && cur.RecurrenceOf == "" && len(cur.Reopens) == 0 {
				cur.RecurrenceOf = prior.ID
				if err := s.hist(tx, id, domain.EvRecurrenceLinked, "platform", map[string]any{"recurrence_of": prior.ID,
					"object": out.ObjectKind + "/" + out.ObjectName, "field": out.Field, "previous_closed_at": prior.Closure.ClosedAt}); err != nil {
					return err
				}
			}
			sev, sevReason := cur.Severity, cur.SeverityReason
			if cur.SLOEval == nil { // counter scenarios keep the alert-derived severity
				sev, sevReason = domain.ClassifySeverityReason(severityInput(cur.Indicator, sc, needs, false))
			}
			if sev != cur.Severity {
				cur.SeverityReason = sevReason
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
			for _, rj := range rejections {
				if err := s.hist(tx, id, "guardrail_rejected", "platform", map[string]any{"guard": rj.Guard, "reason": rj.Reason, "layer": rj.Layer, "fault": rj.Fault, "adapter": "fault", "fallback": "rules"}); err != nil {
					return err
				}
			}
			if after.LastRejection != "" && after.LastRejection != before.LastRejection {
				if err := s.hist(tx, id, "reasoning_guardrail_rejected", "platform", map[string]any{"rejection": after.LastRejection, "adapter": after.Adapter}); err != nil {
					return err
				}
			}
			if after.Fallbacks > before.Fallbacks {
				if err := s.hist(tx, id, "reasoning_fallback", "platform", map[string]any{"adapter": after.Adapter, "from": after.Adapter, "to": out.ReasoningAdapter, "breaker_code": after.BreakerCode, "reason": after.LastRejection}); err != nil {
					return err
				}
			}
			if after.Disagreements > before.Disagreements {
				if err := s.hist(tx, id, "model_disagreement", "platform", map[string]any{"adapter": after.Adapter, "detail": after.LastDisagreement, "kept": out.ObjectKind + "/" + out.ObjectName + "." + out.Field}); err != nil {
					return err
				}
			}
			if applied != nil {
				p["applied_correction"] = applied.SourceIncident
				p["confidence_adjusted"] = applied.FromConfidence + "->" + applied.ToConfidence
			}
			if len(out.InjectionFlags) > 0 {
				p["injection_flags"] = len(out.InjectionFlags)
			}
			if err := s.hist(tx, id, domain.EvCauseAttributed, "platform", p); err != nil {
				return err
			}
			if contended && domain.CanTransition(cur.Status, domain.StatusEscalated) {
				reason := domain.GuardSelfHeal + ": GitOps controller " + sc.Flap.Controller + " self-heals this object; error rate flaps between two writers"
				cur.Status = domain.StatusEscalated
				if err := s.hist(tx, id, domain.EvIncidentEscalated, "platform", map[string]any{"reason": reason}); err != nil {
					return err
				}
			}
			return tx.SaveIncident(normalize(cur))
		})
	})
	if terr != nil {
		return terr
	}
	if forced && len(rejections) > 0 { // faulty model: the bounded agent loop runs, its budget stops it, and the incident escalates with the trajectory
		return s.runForcedLoop(ctx, id)
	}
	return nil
}

// runForcedLoop runs the bounded agent loop once for a fault-adapter incident; replays are no-ops.
func (s *Service) runForcedLoop(ctx context.Context, id string) error {
	loopID := "auto-" + id
	hist, err := s.d.Store.History(ctx, id)
	if err != nil {
		return err
	}
	for _, e := range hist {
		if e.Type == domain.EvAgentRun && e.Payload["loop_id"] == loopID {
			return nil
		}
	}
	ttl := s.d.Policy.Budgets.MaxWallClock + 10*time.Second
	holder := fmt.Sprintf("%s#%d", loopID, loopSeq.Add(1))
	got, err := s.d.Store.AcquireLease(ctx, "agent:"+id, holder, ttl)
	if err != nil || !got {
		return err
	}
	defer func() { _, _ = s.d.Store.AcquireLease(context.WithoutCancel(ctx), "agent:"+id, holder, -time.Second) }()
	_, err = s.loop(ctx, id, loopID)
	return err
}

// ProcessOutbox claims and handles pending outbox messages; returns how many succeeded.
func (s *Service) ProcessOutbox(ctx context.Context, limit int) (int, error) {
	// The claim lease outlives one remediation (ActionTimeout) so a live handler is never redelivered,
	// yet a crashed worker's message is retried within ~30s by default.
	msgs, err := s.d.Store.ClaimOutbox(ctx, limit, 2*s.d.Policy.ActionTimeout, 8)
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
	if m.Topic == TopicExecute {
		return s.executeQueued(ctx, m.Payload)
	}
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

// findRecurrence returns the most recently closed incident for the same service whose
// attributed object+field matches att, closed within the configured recurrence window.
// Zero window or no named object disables linking. Read-only; runs outside the write tx.
func (s *Service) findRecurrence(ctx context.Context, id, service string, att *domain.Attribution) *domain.Incident {
	w := s.d.Policy.RecurrenceWindow
	if w <= 0 || att == nil || att.ObjectName == "" {
		return nil
	}
	all, err := s.d.Store.ListIncidents(ctx, string(domain.StatusResolved), "", service)
	if err != nil {
		return nil
	}
	now := s.now()
	var best *domain.Incident
	for i := range all {
		o := &all[i]
		if o.ID == id || o.Closure == nil || o.Attribution == nil {
			continue
		}
		a := o.Attribution
		if a.ObjectKind != att.ObjectKind || a.ObjectName != att.ObjectName || a.Field != att.Field {
			continue
		}
		if d := now.Sub(o.Closure.ClosedAt); d < 0 || d > w {
			continue
		}
		if best == nil || o.Closure.ClosedAt.After(best.Closure.ClosedAt) {
			best = o
		}
	}
	return best
}

// paging reports whether an aggregate (un-keyed) availability burn alert pages.
func paging(e *domain.SLOEval) bool {
	for _, a := range e.Alerts {
		if a.Kind == "burn" && a.Key == "" && a.Action == "page" {
			return true
		}
	}
	return false
}
