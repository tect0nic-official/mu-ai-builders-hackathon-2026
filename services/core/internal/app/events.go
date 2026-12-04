package app

import (
	"context"
	"fmt"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// Bus exposes the in-process domain event bus so more subscribers can be attached.
func (s *Service) Bus() *domain.EventBus { return s.bus }

// EventCounter is implemented by an Instrument that counts domain events (metrics subscriber).
type EventCounter interface{ DomainEvent(name string) }

// subscribe wires the three built-in subscribers: audit store, notifier, metrics.
func (s *Service) subscribe() {
	s.bus.Subscribe(s.audit)
	s.bus.Subscribe(s.notify)
	s.bus.Subscribe(s.count)
}

// audit persists stage stops that were not already written inside their transaction.
func (s *Service) audit(ctx context.Context, e domain.Event) {
	st, ok := e.(domain.StageStopped)
	if !ok || st.Persisted {
		return
	}
	err := s.d.Store.InTx(ctx, func(tx ports.Tx) error {
		return tx.AppendHistory(domain.HistoryEvent{EntityID: st.Entity, Type: "stage_stopped", At: s.now(), Actor: "platform", InstanceID: s.d.InstanceID,
			Payload: map[string]any{"stage": st.Stage, "reason": st.Reason}})
	})
	if err != nil {
		s.d.Log.WarnContext(ctx, "audit stage_stopped", "entity", st.Entity, "err", err)
	}
}

// notify turns operator-relevant events into notifications; failures never reach the publisher.
func (s *Service) notify(ctx context.Context, e domain.Event) {
	if s.d.Notifier == nil {
		return
	}
	var subject, body string
	switch ev := e.(type) {
	case domain.StateChanged:
		switch ev.To {
		case string(domain.StatusEscalated), string(domain.StatusResolved), string(domain.StatusAwaitingApproval), string(domain.StatusNeedsReview):
			subject, body = fmt.Sprintf("%s %s", ev.Entity, ev.To), fmt.Sprintf("%s changed %s -> %s", ev.Field, ev.From, ev.To)
		}
	case domain.HumanDecision:
		subject, body = ev.Entity+" "+ev.Decision, fmt.Sprintf("%s: %s", ev.Actor, ev.Reason)
	case domain.ActionExecutedEvent:
		subject, body = ev.Entity+" action executed", fmt.Sprintf("%s on %s by %s", ev.Kind, ev.Target, ev.Actor)
	case domain.StageStopped:
		subject, body = ev.Entity+" stage stopped", ev.Stage+": "+ev.Reason
	}
	if subject == "" {
		return
	}
	nctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if err := s.d.Notifier.Notify(nctx, subject, body); err != nil {
		s.d.Log.WarnContext(ctx, "notify failed", "event", e.EventName(), "err", err)
	}
}

func (s *Service) count(_ context.Context, e domain.Event) {
	if c, ok := s.d.Instrument.(EventCounter); ok {
		c.DomainEvent(e.EventName())
	}
}

// ---- store decorator: state_changed in the same tx, events published after commit ----

type evStore struct {
	ports.Store
	s *Service
}

func (w evStore) InTx(ctx context.Context, fn func(ports.Tx) error) error {
	var t *evTx
	err := w.Store.InTx(ctx, func(tx ports.Tx) error {
		t = &evTx{Tx: tx, s: w.s, prior: map[string]domain.Incident{}}
		return fn(t)
	})
	if t != nil && (err == nil || isPersisted(err)) {
		for _, e := range t.pending {
			w.s.bus.Publish(ctx, e)
		}
	}
	return err
}

func isPersisted(err error) bool {
	_, ok := err.(*persisted)
	return ok
}

type evTx struct {
	ports.Tx
	s       *Service
	prior   map[string]domain.Incident
	pending []domain.Event
}

func (t *evTx) Incident(id string) (domain.Incident, error) {
	inc, err := t.Tx.Incident(id)
	if err == nil {
		t.prior[id] = inc
	}
	return inc, err
}

func (t *evTx) SaveIncident(inc domain.Incident) error {
	old, seen := t.prior[inc.ID]
	for _, c := range []struct{ field, from, to string }{
		{"status", string(old.Status), string(inc.Status)},
		{"severity", string(old.Severity), string(inc.Severity)},
	} {
		if seen && c.from == c.to || !seen && c.to == "" {
			continue
		}
		if err := t.Tx.AppendHistory(domain.HistoryEvent{EntityID: inc.ID, Type: domain.EvStateChanged, At: t.s.now(), Actor: "platform", InstanceID: t.s.d.InstanceID,
			Payload: map[string]any{"field": c.field, "from": c.from, "to": c.to}}); err != nil {
			return err
		}
		t.pending = append(t.pending, domain.StateChanged{Entity: inc.ID, Field: c.field, From: c.from, To: c.to, At: t.s.now()})
	}
	if err := t.Tx.SaveIncident(inc); err != nil {
		return err
	}
	t.prior[inc.ID] = inc
	return nil
}

func (t *evTx) AppendHistory(e domain.HistoryEvent) error {
	if err := t.Tx.AppendHistory(e); err != nil {
		return err
	}
	at := t.s.now()
	pstr := func(k string) string { v, _ := e.Payload[k].(string); return v }
	switch e.Type {
	case domain.EvPlanProposed:
		t.pending = append(t.pending, domain.StageCompleted{Entity: e.EntityID, Stage: "plan", At: at})
	case domain.EvRecoveryVerified:
		t.pending = append(t.pending, domain.StageCompleted{Entity: e.EntityID, Stage: "act_verify", At: at})
	case domain.EvActionExecuted:
		t.pending = append(t.pending, domain.ActionExecutedEvent{Entity: e.EntityID, ActionID: pstr("action_id"), Kind: pstr("kind"), Target: pstr("target"), Actor: e.Actor, At: at})
	case "guardrail_rejected":
		t.pending = append(t.pending, domain.GuardrailRejected{Entity: e.EntityID, Guard: pstr("guard"), Reason: pstr("reason"), At: at})
	case domain.EvAgentBudgetExhausted:
		t.pending = append(t.pending, domain.GuardrailRejected{Entity: e.EntityID, Guard: domain.GuardBudget, Reason: pstr("kind"), At: at})
	case domain.EvSagaStep: // Git remediation saga: every completed step is a stage
		if pstr("status") == string(domain.StepDone) {
			t.pending = append(t.pending, domain.StageCompleted{Entity: e.EntityID, Stage: "saga:" + pstr("step"), At: at})
		}
	case domain.EvSagaState:
		if pstr("status") == string(domain.SagaCompleted) {
			t.pending = append(t.pending, domain.ActionExecutedEvent{Entity: e.EntityID, ActionID: pstr("saga_id"), Kind: "git_revert_pr", Actor: e.Actor, At: at})
		}
	case "stage_stopped":
		t.pending = append(t.pending, domain.StageStopped{Entity: e.EntityID, Stage: pstr("stage"), Reason: pstr("reason"), Persisted: true, At: at})
	case domain.EvCauseAttributed, domain.EvCauseDeclined, "approval_granted", "approval_rejected", "approval_denied", domain.EvIncidentResolved, domain.EvIncidentReopened, "incident_takeover", "guard_overridden":
		if e.Actor == "platform" && e.Type == domain.EvCauseAttributed {
			t.pending = append(t.pending, domain.StageCompleted{Entity: e.EntityID, Stage: "attribute", At: at})
		}
		if e.Actor != "platform" {
			t.pending = append(t.pending, domain.HumanDecision{Entity: e.EntityID, Actor: e.Actor, Decision: e.Type, Reason: pstr("reason"), At: at})
		}
	}
	return nil
}

// stageStop records and publishes a chain stop outside a transaction (audit subscriber persists it).
func (s *Service) stageStop(ctx context.Context, entity string, st *domain.Stop) {
	s.bus.Publish(ctx, domain.StageStopped{Entity: entity, Stage: st.Stage, Reason: st.Reason, At: s.now()})
}

// Rebuild reconstructs incident state purely from the history stream and compares it to stored state.
type Rebuilt struct {
	EntityID   string
	Rebuilt    domain.IncidentView
	Stored     domain.IncidentView
	Consistent bool
	Diff       []string
	Events     int
}

func (s *Service) Rebuild(ctx context.Context, id string) (Rebuilt, error) {
	inc, err := s.d.Store.Incident(ctx, id)
	if err != nil {
		return Rebuilt{}, err
	}
	evs, err := s.d.Store.History(ctx, id)
	if err != nil {
		return Rebuilt{}, err
	}
	r, st := domain.Rebuild(evs), domain.Project(inc)
	d := domain.Diff(r, st)
	return Rebuilt{EntityID: id, Rebuilt: r, Stored: st, Consistent: len(d) == 0, Diff: d, Events: len(evs)}, nil
}
