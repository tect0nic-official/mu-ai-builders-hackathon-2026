package app

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// Execution modes (Policy.ExecutionMode). Outbox is the production path: POST /actions only records the
// action as queued plus an action.execute outbox message in one transaction; the worker executes it.
// Inline runs the Remediation port inside the request transaction and exists for single-process dev/tests.
const (
	ModeOutbox = "outbox"
	ModeInline = "inline"

	TopicExecute = "action.execute"
)

// execMsg is the action.execute outbox payload. Delivery is at-least-once; the handler is idempotent.
type execMsg struct {
	IncidentID string `json:"incident_id"`
	PlanID     string `json:"plan_id"`
	ActionID   string `json:"action_id"`
	Key        string `json:"idempotency_key"`
	Hash       string `json:"request_hash"`
	Actor      string `json:"actor"`
	Role       string `json:"role"`
	PriorState string `json:"prior_state"`
	PrevStatus string `json:"prev_status"`
}

// executeQueued is the worker handler for action.execute. It re-evaluates every guard (the kill switch,
// approvals or incident state may have changed since the request), then executes exactly once: the action
// must still be queued inside the transaction, so a redelivery after a crash (before or after the ack)
// finds the recorded result and does nothing; the Remediation port dedupes on the idempotency key for a
// crash between the side effect and the commit.
func (s *Service) executeQueued(ctx context.Context, raw []byte) error {
	var em execMsg
	if err := json.Unmarshal(raw, &em); err != nil || em.IncidentID == "" {
		return nil // poison message: drop rather than retry forever
	}
	pre, err := s.d.Store.Incident(ctx, em.IncidentID)
	var nf *domain.NotFoundError
	if errors.As(err, &nf) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, _, err := findPlan(pre, em.PlanID, em.ActionID); err != nil {
		return nil
	}
	hist, err := s.d.Store.History(ctx, em.IncidentID)
	if err != nil {
		return err
	}
	ctl, err := s.d.Store.Control(ctx)
	if err != nil {
		return err
	}
	sc := &ports.Scenario{}
	if pre.Scenario != "" {
		if sc, err = s.d.Scenarios.Scenario(ctx, pre.Scenario); err != nil {
			return err
		}
	}
	a := Actor{Name: em.Actor, Role: em.Role}
	return s.withRetry(ctx, em.IncidentID, func() error {
		return s.d.Store.InTx(ctx, func(tx ports.Tx) error {
			inc, err := tx.Incident(em.IncidentID)
			if err != nil {
				return err
			}
			pi, ai, err := findPlan(inc, em.PlanID, em.ActionID)
			if err != nil {
				return nil
			}
			if inc.Plans[pi].Actions[ai].State != domain.ActionQueued {
				return nil // already executed, failed or blocked: redelivery is a no-op
			}
			// Undo the queueing so the shared guard chain sees the pre-request state.
			inc.Plans[pi].Actions[ai].State = domain.ActionState(em.PriorState)
			if inc.Status == domain.StatusExecuting {
				inc.Status = domain.Status(em.PrevStatus)
			}
			act, gerr := s.guardAction(tx, a, &inc, pi, ai, em.Key, ctl, hist, sc)
			if gerr != nil {
				return s.blockQueued(tx, em, inc, pi, ai, gerr)
			}
			_, body, err := s.runAction(ctx, tx, a, inc, pi, ai, act, em.PlanID, em.Key, em.Hash)
			if err != nil {
				return err
			}
			return tx.PutIdempotency(em.IncidentID, ports.IdempotencyRecord{Key: em.Key, RequestHash: em.Hash, Status: 200, Response: body.(json.RawMessage)})
		})
	})
}

// blockQueued records a worker-time refusal: action_blocked in history, the incident back to a state a
// human can act on, and the stored idempotent response updated so replays show the outcome.
func (s *Service) blockQueued(tx ports.Tx, em execMsg, inc domain.Incident, pi, ai int, gerr error) error {
	var p *persisted
	if !errors.As(gerr, &p) { // guard refused without recording (e.g. agent autonomy): restore and save here
		if err := tx.SaveIncident(normalize(inc)); err != nil {
			return err
		}
	}
	reason := gerr.Error()
	if err := s.hist(tx, em.IncidentID, "action_blocked", em.Actor, map[string]any{"plan_id": em.PlanID, "action_id": em.ActionID, "reason": reason, "idempotency_key": em.Key, "stage": "worker_recheck"}); err != nil {
		return err
	}
	cur, err := tx.Incident(em.IncidentID)
	if err != nil {
		return err
	}
	return tx.PutIdempotency(em.IncidentID, ports.IdempotencyRecord{Key: em.Key, RequestHash: em.Hash, Status: 200, Response: marshalJSON(normalize(cur))})
}
