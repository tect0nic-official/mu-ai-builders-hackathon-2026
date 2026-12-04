// Package ports declares the interfaces the domain core needs from the outside
// world. Interfaces only; adapters live elsewhere.
package ports

import (
	"context"
	"encoding/json"
	"errors"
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
	At                                                          time.Time // commit time
	MergedAt, SyncedAt                                          time.Time // errata 10: recorded separately; zero when not recorded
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
	// PostAction returns the telemetry observed after the actions applied so far (R12).
	PostAction(ctx context.Context, q PostActionQuery) (PostAction, error)
}

// PostActionQuery names the attributed change and the window to observe.
type PostActionQuery struct {
	Scenario                      string
	ObjectKind, ObjectName, Field string
	PreviousValue, CurrentValue   string
	ChangedAt                     time.Time
	Window                        time.Duration
	BaselineErrorRate             float64
}

// PostAction is the post-action series plus the state the remediation system reports.
type PostAction struct {
	Start, End   time.Time
	CauseRemoved bool
	Evidence     string
	Observations []domain.Observation   // observation scenarios
	Counters     []domain.CounterSeries // counter scenarios (1-minute cumulative)
	Step         time.Duration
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
	Status           int
	Response         []byte // nil until the first request completes
	CreatedAt        time.Time
}

type OutboxMessage struct {
	ID, Aggregate, Topic string
	Payload              []byte
	Attempts             int
	CreatedAt            time.Time
}

// ActionExecution is the durable idempotent record of one action attempt.
type ActionExecution struct {
	Key, IncidentID, ActionID, RequestHash, Status string
	Response                                       []byte
}

// Correction is an operator edit of platform output (feeds R14 learning).
type Correction struct {
	IncidentID, Field, Actor, Reason string
	From, To                         []byte // JSON
	At                               time.Time
}

// Control is the platform-wide switchboard.
type Control struct {
	KillSwitch      bool
	DefaultAutonomy domain.Autonomy // empty = use configured default
	UpdatedBy       string
}

// ErrConflict is returned by Tx.SaveIncident when the optimistic-lock version moved.
var ErrConflict = errors.New("ports: optimistic lock conflict")

// Store is the shared persistence port. All writes happen inside InTx so state,
// history, idempotency and outbox commit atomically.
type Store interface {
	InTx(ctx context.Context, fn func(Tx) error) error
	Incident(ctx context.Context, id string) (domain.Incident, error)
	ListIncidents(ctx context.Context, status, severity, service string) ([]domain.Incident, error)
	History(ctx context.Context, entityID string) ([]domain.HistoryEvent, error)
	Control(ctx context.Context) (Control, error)
	// Corrections returns every recorded operator correction, oldest first.
	Corrections(ctx context.Context) ([]Correction, error)
	Ping(ctx context.Context) error
	// Outbox relay (worker). Claim uses SKIP LOCKED + a lease; Fail schedules a retry.
	ClaimOutbox(ctx context.Context, limit int, lease time.Duration, maxAttempts int) ([]OutboxMessage, error)
	CompleteOutbox(ctx context.Context, id string) error
	FailOutbox(ctx context.Context, id, reason string, retryIn time.Duration) error
	// Trajectory returns the recorded agent steps of an incident in order.
	Trajectory(ctx context.Context, incidentID string) ([]domain.TrajectoryStep, error)
	// AcquireLease implements leader election: true when holder owns (or just took) the lease.
	AcquireLease(ctx context.Context, name, holder string, ttl time.Duration) (bool, error)
	// PutLiveScenario upserts the raw live-ingested scenario document so every pod reads the same one.
	PutLiveScenario(ctx context.Context, id string, doc []byte) error
	// GetLiveScenario returns the stored document, or *domain.NotFoundError when absent.
	GetLiveScenario(ctx context.Context, id string) ([]byte, error)
}

type Tx interface {
	// Incident reads an incident and remembers its version for optimistic locking.
	Incident(id string) (domain.Incident, error)
	// SaveIncident inserts a new incident, or updates one read in this tx (ErrConflict on version drift).
	SaveIncident(domain.Incident) error
	AppendHistory(domain.HistoryEvent) error
	// ClaimIdempotency inserts the key or, when it exists, locks and returns the stored record.
	// claimed is true when this tx owns the key.
	ClaimIdempotency(scope, key, requestHash string) (rec *IdempotencyRecord, claimed bool, err error)
	PutIdempotency(scope string, rec IdempotencyRecord) error
	DropIdempotency(scope, key string) error
	RecordExecution(ActionExecution) error
	Enqueue(OutboxMessage) error
	AddCorrection(Correction) error
	SetControl(Control) error
	// SetAllAutonomy lowers every incident's autonomy in one statement; returns rows changed.
	SetAllAutonomy(a domain.Autonomy) (int, error)
	NextID(prefix string) (string, error)
	// AppendTrajectory persists one agent step (append-only).
	AppendTrajectory(domain.TrajectoryStep) error
	// CountTrajectory counts steps with the tool and status since t; incidentID "" counts platform-wide.
	CountTrajectory(tool, status, incidentID string, since time.Time) (int, error)
	// LockGlobal serialises a platform-wide critical section for the rest of the tx (advisory lock).
	LockGlobal(name string) error
}

// GuardRejection is one model output refused by a named guardrail.
type GuardRejection struct{ Fault, Guard, Layer, Reason string }

// GuardedReasoning is a Reasoning that also reports every guardrail rejection it hit.
type GuardedReasoning interface {
	Reasoning
	AttributeGuarded(ctx context.Context, req AttributionRequest) (domain.Attribution, []GuardRejection, error)
}

// AgentTurn is what the reasoning model sees when asked for the next tool.
type AgentTurn struct {
	Incident domain.Incident
	Steps    []domain.TrajectoryStep // this loop's steps so far
	Tools    []string
}

// AgentDecision is the model's untrusted choice. It is validated against the tool
// allowlist and per-tool schema before anything runs.
type AgentDecision struct {
	Tool   string
	Args   json.RawMessage
	Tokens int
}

// AgentModel picks the next typed tool. nil adapter = deterministic fallback policy.
type AgentModel interface {
	Next(ctx context.Context, t AgentTurn) (AgentDecision, error)
}

type Clock interface{ Now() time.Time }

// Scenario is a replayable evidence bundle (fixture adapter).
type Scenario struct {
	ID, Title        string
	WindowStart      time.Time
	WindowEnd        time.Time
	DecisionTime     time.Time // "now" for safety decisions; WindowEnd when unspecified
	Observations     []domain.Observation
	Changes          []Change
	Evidence         []domain.Evidence
	UpstreamTotal    int64
	UpstreamRetry    int64
	Pods             []string
	AffectedPods     []string // pods named by error evidence (logs, error spans, metric labels), a subset of Pods when known
	CanaryRoutes     bool
	SelfHeal         bool         // scenario declares a self-healing controller that owns the changed path
	Flap             *domain.Flap // set when the evidence shows two writers contending for the self-healed object
	RemediationFails string       // non-empty: the prior revision is also broken (scenario H); the note
	Services         []ServiceInfo
	// Counters/Step are set for Part II scenarios: 1-minute cumulative series.
	Counters   []domain.CounterSeries
	Step       time.Duration
	TraceSpans int
	// ReasoningAdapter, when "fault", forces the fault adapter for incidents of this fixture scenario only.
	ReasoningAdapter string
	// Alerts are raw error observations (error spans/logs) for the dedup layer.
	Alerts []domain.ObsEvent
}

type ServiceInfo struct {
	Name, OwnerTeam string
	EdgePath        bool
}

// ScenarioSource loads fixtures. Unknown ids yield *domain.NotFoundError.
type ScenarioSource interface {
	Scenario(ctx context.Context, id string) (*Scenario, error)
	Services(ctx context.Context) ([]ServiceInfo, error)
	Revisions(ctx context.Context, pathContains string) ([]Change, error)
}

type scenarioKey struct{}

// ContextWithScenario tags ctx with the scenario a remediation applies to.
func ContextWithScenario(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, scenarioKey{}, id)
}

// ScenarioFrom returns the scenario id set by ContextWithScenario.
func ScenarioFrom(ctx context.Context) string { s, _ := ctx.Value(scenarioKey{}).(string); return s }
