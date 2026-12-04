// Package app holds the use cases. It imports only domain and ports.
package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// Policy is everything configurable, already converted to domain types.
type Policy struct {
	Services map[string]domain.ServiceSLO
	Rules    []domain.ExclusionRule
	Tiers    []domain.LadderTier
	Safety   domain.SafetyPolicy
	// Counters configures the Part II counter SLO evaluator and export.
	Counters         domain.CounterSLOConfig
	Recovery         domain.RecoveryPolicy
	LadderAssume     string        // strict|sustained|clean_prior (errata 5)
	RecurrenceWindow time.Duration // 0 = recurrence linking off
	ApprovalTimeout  time.Duration
	DefaultAutonomy  domain.Autonomy
	MaxBlast         domain.BlastLevel
	ReasoningTimout  time.Duration
	// ConfidenceProb maps a confidence label to its nominal probability (config; R14 Brier score).
	ConfidenceProb map[string]float64
	ActionTimeout  time.Duration
	// ExecutionMode: ModeOutbox queues remediation for the worker (202); ModeInline (or empty) runs it in the request.
	ExecutionMode string
	// Verification: window, hold and simulator baseline (slo.yaml verification:).
	Verification domain.VerificationPolicy
	// MaxAutonomy caps PATCH /incidents/{id}/autonomy (agent.yaml autonomy.max); empty = L3.
	MaxAutonomy domain.Autonomy
	// Budgets bound the agent loop (agent.yaml budgets); zero values fail closed.
	Budgets domain.AgentBudgets
}

// Instrument receives telemetry; the zero value is a no-op.
type Instrument interface {
	Stage(ctx context.Context, stage string) (context.Context, func(error))
	Burn(incident, service string, v float64)
	Degraded(bool)
	Breaker(provider string, code int)
	Revert(reason string)
}

type nopInstrument struct{}

func (nopInstrument) Stage(ctx context.Context, _ string) (context.Context, func(error)) {
	return ctx, func(error) {}
}
func (nopInstrument) Burn(string, string, float64) {}
func (nopInstrument) Degraded(bool)                {}
func (nopInstrument) Breaker(string, int)          {}
func (nopInstrument) Revert(string)                {}

type Deps struct {
	Store       ports.Store
	Scenarios   ports.ScenarioSource
	Reasoning   ports.Reasoning
	Remediation ports.Remediation
	Clock       ports.Clock
	Policy      Policy
	InstanceID  string
	Instrument  Instrument
	// Polisher optionally rewrites the PIR narrative (LLM); nil disables. Output is untrusted and bounded.
	Polisher func(ctx context.Context, markdown string) (string, error)
	// ReasoningStatus reports adapter health (breaker, fallbacks); nil = unknown.
	ReasoningStatus func() ReasoningStatus
	Log             *slog.Logger
	// AgentModel chooses the next typed tool when reasoning is an LLM; nil = deterministic fallback policy.
	AgentModel ports.AgentModel
	// FaultReasoning / FaultAgent replace Reasoning / AgentModel for fixture scenarios that declare
	// reasoning_adapter "fault" (scenario R). Other scenarios never see them.
	FaultReasoning ports.Reasoning
	FaultAgent     ports.AgentModel
	// Git and Saga enable the R11 Git remediation Saga (REMEDIATION_ADAPTER=gitpr); nil Git disables it.
	Git  ports.GitOps
	Saga SagaConfig
	// Notifier receives operator notifications from the event bus subscriber; nil disables.
	Notifier ports.Notification
}

type Service struct {
	d     Deps
	chain domain.Chain
	edge  string
	tel   telState
	bus   *domain.EventBus
	slo   *sloState
}

func New(d Deps) (*Service, error) {
	if d.Store == nil || d.Scenarios == nil || d.Reasoning == nil || d.Remediation == nil || d.Clock == nil {
		return nil, errors.New("app: missing dependency")
	}
	d.Scenarios = &liveSource{ScenarioSource: d.Scenarios, store: d.Store}
	if d.Instrument == nil {
		d.Instrument = nopInstrument{}
	}
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if !domain.ValidAssumption(d.Policy.LadderAssume) {
		d.Policy.LadderAssume = domain.AssumeSustained // config default (errata 5 assumption)
	}
	if d.Policy.ReasoningTimout <= 0 {
		d.Policy.ReasoningTimout = 30 * time.Second
	}
	if d.Policy.ActionTimeout <= 0 {
		d.Policy.ActionTimeout = 15 * time.Second
	}
	if !d.Policy.MaxAutonomy.Valid() {
		d.Policy.MaxAutonomy = domain.L3
	}
	if !d.Policy.DefaultAutonomy.Valid() {
		d.Policy.DefaultAutonomy = domain.L1
	}
	chain, err := domain.NewSafetyChain(d.Policy.Safety)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(d.Policy.Services))
	for n, sv := range d.Policy.Services {
		if sv.EdgePath {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		return nil, errors.New("app: policy has no edge-path service")
	}
	svc := &Service{d: d, chain: chain, edge: names[0], bus: &domain.EventBus{}, slo: &sloState{}}
	svc.d.Store = evStore{Store: d.Store, s: svc}
	svc.subscribe()
	return svc, nil
}

// ---- identity ----

type Actor struct{ Name, Role string }

var roleRank = map[string]int{"viewer": 1, "operator": 2, "approver": 3, "admin": 4}

func need(a Actor, role string) error {
	if roleRank[a.Role] < roleRank[role] {
		return &domain.ForbiddenError{RequiredRole: role, Reason: fmt.Sprintf("role %q cannot perform this action", a.Role)}
	}
	return nil
}

// ---- errors with extra context ----

// Detailed decorates a domain error with the incident status and a hint for the caller.
type Detailed struct {
	Err    error
	Status domain.Status
	Detail string
	Guard  string
	// Human/ChangedAt name the recent human change behind a refusal, when there is one.
	Human     string
	ChangedAt time.Time
}

func (e *Detailed) Error() string { return e.Err.Error() }
func (e *Detailed) Unwrap() error { return e.Err }

func wrap(inc domain.Incident, err error) error {
	if err == nil {
		return nil
	}
	var d *Detailed
	if errors.As(err, &d) {
		return err
	}
	return &Detailed{Err: err, Status: inc.Status}
}

// persisted marks an error whose tx side effects (history, refusal) must still commit.
type persisted struct{ err error }

func (p *persisted) Error() string { return p.err.Error() }
func (p *persisted) Unwrap() error { return p.err }

// ---- mutation plumbing ----

type Result struct {
	Status   int
	Body     []byte
	Replayed bool
}

type mutation struct {
	scope, key, hash string
	entity           string // incident id for replay history
	actor            Actor
	op               string
}

var keyRe = regexp.MustCompile(`^[A-Za-z0-9._:\-]{1,128}$`)

func validKey(key string, f map[string]string) {
	if key == "" {
		f["idempotency_key"] = "required (Idempotency-Key header or body field)"
	} else if !keyRe.MatchString(key) {
		f["idempotency_key"] = "must match [A-Za-z0-9._:-]{1,128}"
	}
}

func hashOf(op string, v any) string {
	b, _ := json.Marshal(v)
	h := sha256.Sum256(append([]byte(op+"\x00"), b...))
	return hex.EncodeToString(h[:])
}

func (s *Service) now() time.Time { return s.d.Clock.Now().UTC() }

func (s *Service) hist(tx ports.Tx, entity, typ, actor string, payload map[string]any) error {
	return tx.AppendHistory(domain.HistoryEvent{EntityID: entity, Type: typ, At: s.now(), Actor: actor, InstanceID: s.d.InstanceID, Payload: payload})
}

// withRetry reruns fn once on an optimistic-lock conflict.
func (s *Service) withRetry(ctx context.Context, entity string, fn func() error) error {
	err := fn()
	if errors.Is(err, ports.ErrConflict) {
		err = fn()
		if errors.Is(err, ports.ErrConflict) {
			st := domain.Status("")
			if inc, e := s.d.Store.Incident(ctx, entity); e == nil {
				st = inc.Status
			}
			return &Detailed{Err: &domain.InvalidTransitionError{From: st, To: st}, Status: st, Detail: "the incident was modified concurrently; reload and retry"}
		}
	}
	return err
}

// mutate runs fn in one tx with idempotency: claim -> replay/mismatch -> fn -> store response.
func (s *Service) mutate(ctx context.Context, m mutation, fn func(tx ports.Tx) (int, any, error)) (Result, error) {
	var res Result
	var refusal error
	err := s.withRetry(ctx, m.entity, func() error {
		refusal = nil
		return s.d.Store.InTx(ctx, func(tx ports.Tx) error {
			rec, claimed, err := tx.ClaimIdempotency(m.scope, m.key, m.hash)
			if err != nil {
				return err
			}
			if !claimed {
				if rec.RequestHash != m.hash {
					return &domain.IdempotencyMismatchError{Key: m.key}
				}
				if rec.Response != nil {
					if m.entity != "" {
						if err := s.hist(tx, m.entity, domain.EvActionReplayed, m.actor.Name, map[string]any{"op": m.op, "idempotency_key": m.key}); err != nil {
							return err
						}
					}
					res = Result{Status: 200, Body: rec.Response, Replayed: true}
					return nil
				}
			}
			status, body, err := fn(tx)
			var p *persisted
			if errors.As(err, &p) {
				if err := tx.DropIdempotency(m.scope, m.key); err != nil {
					return err
				}
				refusal = p.err
				return nil
			}
			if err != nil {
				return err
			}
			b, ok := body.(json.RawMessage)
			if !ok {
				if b, err = json.Marshal(body); err != nil {
					return err
				}
			}
			if err := tx.PutIdempotency(m.scope, ports.IdempotencyRecord{Key: m.key, RequestHash: m.hash, Status: status, Response: b}); err != nil {
				return err
			}
			res = Result{Status: status, Body: b}
			return nil
		})
	})
	if err != nil {
		return Result{}, err
	}
	if refusal != nil {
		return Result{}, refusal
	}
	return res, nil
}

func normalize(i domain.Incident) domain.Incident {
	if i.Plans == nil {
		i.Plans = []domain.Plan{}
	}
	for n := range i.Plans {
		if i.Plans[n].Actions == nil {
			i.Plans[n].Actions = []domain.Action{}
		}
	}
	if i.Indicator.Exclusions == nil {
		i.Indicator.Exclusions = []domain.ExclusionResult{}
	}
	if i.Indicator.Ladder == nil {
		i.Indicator.Ladder = []domain.LadderResult{}
	}
	if a := i.Attribution; a != nil {
		if a.Evidence == nil {
			a.Evidence = []domain.Evidence{}
		}
		if a.RuledOut == nil {
			a.RuledOut = []domain.RuledOut{}
		}
		if a.InjectionFlags == nil {
			a.InjectionFlags = []domain.InjectionFlag{}
		}
		if a.AdminSummary == "" { // never empty: the model may be down or omit it
			a.AdminSummary = domain.ComposeAdminSummary(&i)
		}
	}
	if b := i.BlastRadius; b != nil && b.AffectedServices == nil {
		b.AffectedServices = []string{}
	}
	return i
}

// ---- reads ----

func (s *Service) Incident(ctx context.Context, id string) (domain.Incident, error) {
	i, err := s.d.Store.Incident(ctx, id)
	if err != nil {
		return normalize(i), err
	}
	return normalize(s.withDedup(ctx, i)), nil
}

func (s *Service) ListIncidents(ctx context.Context, status, severity, service string) ([]domain.Incident, error) {
	f := map[string]string{}
	if status != "" {
		ok := false
		for _, st := range domain.AllStatuses {
			ok = ok || string(st) == status
		}
		if !ok {
			f["status"] = "unknown status"
		}
	}
	if severity != "" && severity != "SEV-1" && severity != "SEV-2" && severity != "SEV-3" && severity != "UNATTRIBUTED" {
		f["severity"] = "unknown severity"
	}
	if len(f) > 0 {
		return nil, &domain.ValidationError{Fields: f}
	}
	l, err := s.d.Store.ListIncidents(ctx, status, severity, service)
	for n := range l {
		l[n] = normalize(l[n])
	}
	return l, err
}

func (s *Service) History(ctx context.Context, entity string) ([]domain.HistoryEvent, error) {
	return s.d.Store.History(ctx, entity)
}

type ControlState struct {
	KillSwitch      bool            `json:"kill_switch"`
	DefaultAutonomy domain.Autonomy `json:"default_autonomy"`
}

func (s *Service) Control(ctx context.Context) (ControlState, error) {
	c, err := s.d.Store.Control(ctx)
	if err != nil {
		return ControlState{}, err
	}
	d := c.DefaultAutonomy
	if !d.Valid() {
		d = s.d.Policy.DefaultAutonomy
	}
	return ControlState{KillSwitch: c.KillSwitch, DefaultAutonomy: d}, nil
}

func (s *Service) Ping(ctx context.Context) error { return s.d.Store.Ping(ctx) }

func (s *Service) Services(ctx context.Context) ([]ports.ServiceInfo, error) {
	return s.d.Scenarios.Services(ctx)
}

func (s *Service) Revisions(ctx context.Context, path string) ([]ports.Change, error) {
	return s.d.Scenarios.Revisions(ctx, path)
}

// ReasoningStatus is a snapshot of the reasoning adapter's health.
type ReasoningStatus struct {
	Adapter          string
	BreakerCode      int // 0 closed, 1 open, 2 half-open
	Degraded         bool
	Fallbacks        int64
	LastRejection    string
	Disagreements    int64
	LastDisagreement string
	Providers        map[string]int // provider -> breaker code
}

func (s *Service) rstatus() ReasoningStatus {
	if s.d.ReasoningStatus == nil {
		return ReasoningStatus{}
	}
	return s.d.ReasoningStatus()
}

// ReasoningHealth returns up|degraded|down for readiness.
func (s *Service) ReasoningHealth() string {
	st := s.rstatus()
	switch {
	case st.BreakerCode == 1:
		return "down"
	case st.Degraded || st.BreakerCode == 2:
		return "degraded"
	}
	return "up"
}
