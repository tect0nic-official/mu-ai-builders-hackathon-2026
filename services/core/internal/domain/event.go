package domain

import (
	"context"
	"sync"
	"time"
)

// Event is an in-process domain event (Observer / Domain Events pattern, statement section 19).
// The app layer publishes; audit, notifier and metrics subscribe. Stages never call them directly.
type Event interface {
	EventName() string
	EntityID() string
}

type StageCompleted struct {
	Entity, Stage string
	At            time.Time
}

type StageStopped struct {
	Entity, Stage, Reason string
	Persisted             bool // already written to history in the stopping transaction
	At                    time.Time
}

type StateChanged struct {
	Entity, Field, From, To string // Field: status | severity
	At                      time.Time
}

type HumanDecision struct {
	Entity, Actor, Decision, Reason string
	At                              time.Time
}

type ActionExecutedEvent struct {
	Entity, ActionID, Kind, Target, Actor string
	At                                    time.Time
}

// GuardrailRejected reports a model output or agent call refused by a named guardrail (already in history).
type GuardrailRejected struct {
	Entity, Guard, Reason string
	At                    time.Time
}

func (e GuardrailRejected) EventName() string { return "guardrail_rejected" }
func (e GuardrailRejected) EntityID() string  { return e.Entity }

func (e StageCompleted) EventName() string      { return "stage_completed" }
func (e StageStopped) EventName() string        { return "stage_stopped" }
func (e StateChanged) EventName() string        { return "state_changed" }
func (e HumanDecision) EventName() string       { return "human_decision" }
func (e ActionExecutedEvent) EventName() string { return "action_executed" }

func (e StageCompleted) EntityID() string      { return e.Entity }
func (e StageStopped) EntityID() string        { return e.Entity }
func (e StateChanged) EntityID() string        { return e.Entity }
func (e HumanDecision) EntityID() string       { return e.Entity }
func (e ActionExecutedEvent) EntityID() string { return e.Entity }

// Subscriber handles one event. A panic or slow subscriber must not break the publisher.
type Subscriber func(ctx context.Context, e Event)

// EventBus is a synchronous in-process fan-out.
type EventBus struct {
	mu   sync.RWMutex
	subs []Subscriber
}

func (b *EventBus) Subscribe(s Subscriber) {
	b.mu.Lock()
	b.subs = append(b.subs, s)
	b.mu.Unlock()
}

// Publish delivers e to every subscriber in registration order; subscriber panics are contained.
func (b *EventBus) Publish(ctx context.Context, e Event) {
	b.mu.RLock()
	subs := append([]Subscriber(nil), b.subs...)
	b.mu.RUnlock()
	for _, s := range subs {
		func() {
			defer func() { _ = recover() }()
			s(ctx, e)
		}()
	}
}
