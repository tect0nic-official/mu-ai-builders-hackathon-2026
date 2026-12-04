// Package ports declares the interfaces the domain core needs from the outside
// world. Interfaces only; adapters live elsewhere.
package ports

import (
	"context"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

type TimeRange struct{ Start, End time.Time }

type Sample struct {
	Name   string
	Labels map[string]string
	Value  float64
	At     time.Time
}

type LogLine struct {
	ID, Service, Level, Message, TraceID string
	At                                   time.Time
}

type Span struct {
	TraceID, SpanID, ParentID, Service, Kind, Status string
	Attributes                                       map[string]string
}

type Change struct {
	ID, Source, Repository, Path, ObjectKind, ObjectName, Field string
	PreviousValue, CurrentValue, Author, Message                string
	At                                                          time.Time
	IsEmergency, IsHuman                                        bool
}

type MetricsQuery interface {
	Observations(ctx context.Context, service string, r TimeRange) ([]domain.Observation, error)
	Query(ctx context.Context, expr string, r TimeRange) ([]Sample, error)
}

type LogQuery interface {
	Logs(ctx context.Context, query string, r TimeRange, limit int) ([]LogLine, error)
}

type TraceQuery interface {
	Trace(ctx context.Context, traceID string) ([]Span, error)
}

type ChangeEvents interface {
	Changes(ctx context.Context, r TimeRange, objectName string) ([]Change, error)
}

type Remediation interface {
	Apply(ctx context.Context, a domain.Action, idempotencyKey string, dryRun bool) (before, after string, err error)
	Compensate(ctx context.Context, a domain.Action, idempotencyKey string) error
}

// Reasoning output is untrusted; callers validate it before use.
type Reasoning interface {
	Attribute(ctx context.Context, in AttributionRequest) (domain.Attribution, error)
}

type AttributionRequest struct {
	Incident domain.Incident
	Changes  []Change
	Evidence []domain.Evidence
}

type Notification interface {
	Notify(ctx context.Context, subject, body string) error
}

type IdempotencyRecord struct {
	Key, RequestHash string
	Response         []byte
	CreatedAt        time.Time
}

type OutboxMessage struct {
	ID, Topic string
	Payload   []byte
	CreatedAt time.Time
}

// Store is the shared persistence port. All writes happen inside InTx so state,
// history, idempotency and outbox commit atomically.
type Store interface {
	InTx(ctx context.Context, fn func(Tx) error) error
	Incident(ctx context.Context, id string) (domain.Incident, error)
	ListIncidents(ctx context.Context, status, severity, service string) ([]domain.Incident, error)
	History(ctx context.Context, entityID string) ([]domain.HistoryEvent, error)
}

type Tx interface {
	SaveIncident(domain.Incident) error
	AppendHistory(domain.HistoryEvent) error
	Idempotency(key string) (*IdempotencyRecord, error)
	PutIdempotency(IdempotencyRecord) error
	Enqueue(OutboxMessage) error
}

type Clock interface{ Now() time.Time }
