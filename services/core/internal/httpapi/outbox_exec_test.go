package httpapi_test

import (
	"context"
	"testing"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/app"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

func newOutboxEnv(t *testing.T) *env {
	return newEnvWith(t, nil, "../../../../fixtures/corrected", nil, func(p *app.Policy) { p.ExecutionMode = app.ModeOutbox })
}

func (e *env) actionState(id, actID string) string {
	inc := e.expect(e.do("GET", "/incidents/"+id, "viewer", "", nil), 200, "")
	for _, p := range inc.M["plans"].([]any) {
		for _, a := range p.(map[string]any)["actions"].([]any) {
			if m := a.(map[string]any); m["id"] == actID {
				return m["state"].(string)
			}
		}
	}
	return ""
}

func (e *env) approvedAction(id string) (map[string]any, string) {
	pl := e.expect(e.do("POST", "/incidents/"+id+"/plans", "operator", e.key(), nil), 201, "")
	planID, actID := rollback(pl.M)
	e.approve(id, planID, actID)
	return map[string]any{"plan_id": planID, "action_id": actID}, actID
}

func TestOutboxExecutionQueuedReplayExecutedExactlyOnce(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newOutboxEnv(t)
		id := e.attributed("D")
		act, actID := e.approvedAction(id)
		key := e.key()
		r := e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", key, act), 202, "")
		if r.M["status"] != "EXECUTING" || e.actionState(id, actID) != "queued" {
			t.Fatalf("want EXECUTING/queued, got %s %v/%s", r.Raw, r.M["status"], e.actionState(id, actID))
		}
		if n := len(e.events(id, "action_queued")); n != 1 {
			t.Fatalf("action_queued events %d", n)
		}
		if n := len(e.events(id, "action_executed")); n != 0 {
			t.Fatalf("executed inline in outbox mode: %d", n)
		}
		// replay while queued returns the stored response; a different key on the queued action is refused
		rp := e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", key, act), 200, "")
		if rp.M["replayed"] != true || e.actionState(id, actID) != "queued" {
			t.Fatalf("replay while queued: %v", rp.M["replayed"])
		}
		e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), act), 409, "INVALID_TRANSITION")

		// capture the delivery so it can be redelivered after the ack (crash between execute and ack)
		msgs, err := e.store.ClaimOutbox(context.Background(), 10, time.Minute, 8)
		if err != nil {
			t.Fatal(err)
		}
		var dup ports.OutboxMessage
		for _, m := range msgs {
			if m.Topic == app.TopicExecute {
				dup = m
			}
			_ = e.store.FailOutbox(context.Background(), m.ID, "test release", 0)
		}
		if dup.Topic == "" {
			t.Fatal("no action.execute message enqueued")
		}
		e.clock.t = e.clock.t.Add(time.Second)
		if _, err := e.svc.ProcessOutbox(context.Background(), 20); err != nil {
			t.Fatal(err)
		}
		if st := e.status(id); st != "VERIFYING" || e.actionState(id, actID) != "executed" {
			t.Fatalf("after worker: %s/%s", st, e.actionState(id, actID))
		}
		rp = e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", key, act), 200, "")
		if rp.M["replayed"] != true || rp.M["status"] != "VERIFYING" {
			t.Fatalf("replay after done: %v %v", rp.M["replayed"], rp.M["status"])
		}
		// at-least-once: redeliver the same message; the handler must not execute twice
		if err := e.store.InTx(context.Background(), func(tx ports.Tx) error {
			return tx.Enqueue(ports.OutboxMessage{Aggregate: dup.Aggregate, Topic: dup.Topic, Payload: dup.Payload})
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := e.svc.ProcessOutbox(context.Background(), 20); err != nil {
			t.Fatal(err)
		}
		if n := len(e.events(id, "action_executed")); n != 1 {
			t.Fatalf("action_executed %d, want exactly 1", n)
		}
		e.checkRebuild(id, "outbox-exec")
	})
}

func TestOutboxWorkerRechecksKillSwitch(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newOutboxEnv(t)
		id := e.attributed("D")
		act, actID := e.approvedAction(id)
		e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), act), 202, "")
		e.expect(e.do("POST", "/control/kill-switch", "admin", e.key(), map[string]any{"engaged": true, "reason": "drill"}), 200, "")
		if _, err := e.svc.ProcessOutbox(context.Background(), 20); err != nil {
			t.Fatal(err)
		}
		if n := len(e.events(id, "action_executed")); n != 0 {
			t.Fatalf("executed despite kill switch: %d", n)
		}
		if n := len(e.events(id, "action_blocked")); n != 1 {
			t.Fatalf("action_blocked events %d", n)
		}
		if st, as := e.status(id), e.actionState(id, actID); st == "EXECUTING" || as == "queued" || as == "executed" {
			t.Fatalf("stuck or executed: %s/%s", st, as)
		}
	})
}
