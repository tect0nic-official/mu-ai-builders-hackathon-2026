// Package memstore is an in-memory ports.Store for unit tests and STORE=memory dev mode.
// Transactions are serialised by one mutex and staged, so a failed tx leaves no trace.
package memstore

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

type outboxRow struct {
	msg         ports.OutboxMessage
	done        bool
	lockedUntil time.Time
	lastError   string
}

type state struct {
	live        map[string][]byte
	incidents   map[string]domain.Incident
	history     []domain.HistoryEvent
	idem        map[string]ports.IdempotencyRecord
	executions  map[string]ports.ActionExecution
	outbox      []*outboxRow
	corrections []ports.Correction
	control     ports.Control
	counters    map[string]int
	seq         int
	leases      map[string]lease
	traj        []domain.TrajectoryStep
	slo         []domain.SLOSettings
}

type lease struct {
	holder string
	until  time.Time
}

type Store struct {
	mu    sync.Mutex
	s     *state
	clock ports.Clock
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now().UTC() }

// New returns an empty store. clock may be nil (wall clock).
func New(clock ports.Clock) *Store {
	if clock == nil {
		clock = realClock{}
	}
	return &Store{clock: clock, s: &state{
		incidents: map[string]domain.Incident{}, idem: map[string]ports.IdempotencyRecord{},
		executions: map[string]ports.ActionExecution{}, counters: map[string]int{}, leases: map[string]lease{},
	}}
}

func clone[T any](v T) T {
	b, _ := json.Marshal(v)
	var out T
	_ = json.Unmarshal(b, &out)
	return out
}

func (st *Store) InTx(ctx context.Context, fn func(ports.Tx) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	tx := &tx{base: st.s, clock: st.clock, inc: map[string]domain.Incident{}, idem: map[string]ports.IdempotencyRecord{},
		dropped: map[string]bool{}, counters: map[string]int{}, exec: map[string]ports.ActionExecution{}}
	if err := fn(tx); err != nil {
		return err
	}
	tx.commit()
	return nil
}

type tx struct {
	base        *state
	clock       ports.Clock
	inc         map[string]domain.Incident
	history     []domain.HistoryEvent
	idem        map[string]ports.IdempotencyRecord
	dropped     map[string]bool
	exec        map[string]ports.ActionExecution
	outbox      []ports.OutboxMessage
	corrections []ports.Correction
	control     *ports.Control
	counters    map[string]int
	seq         int
	traj        []domain.TrajectoryStep
	slo         []domain.SLOSettings
}

func (t *tx) commit() {
	b := t.base
	for id, i := range t.inc {
		b.incidents[id] = i
	}
	b.history = append(b.history, t.history...)
	for k := range t.dropped {
		delete(b.idem, k)
	}
	for k, v := range t.idem {
		b.idem[k] = v
	}
	for k, v := range t.exec {
		b.executions[k] = v
	}
	for _, m := range t.outbox {
		b.outbox = append(b.outbox, &outboxRow{msg: m})
	}
	b.corrections = append(b.corrections, t.corrections...)
	if t.control != nil {
		b.control = *t.control
	}
	for k, v := range t.counters {
		b.counters[k] = v
	}
	b.traj = append(b.traj, t.traj...)
	b.slo = append(b.slo, t.slo...)
	b.seq += t.seq
}

func (t *tx) Incident(id string) (domain.Incident, error) {
	if i, ok := t.inc[id]; ok {
		return clone(i), nil
	}
	i, ok := t.base.incidents[id]
	if !ok {
		return domain.Incident{}, &domain.NotFoundError{Kind: "incident", ID: id}
	}
	return clone(i), nil
}

func (t *tx) SaveIncident(i domain.Incident) error {
	i.UpdatedAt = t.clock.Now()
	if i.CreatedAt.IsZero() {
		i.CreatedAt = i.UpdatedAt
	}
	t.inc[i.ID] = clone(i)
	return nil
}

func (t *tx) AppendHistory(e domain.HistoryEvent) error {
	t.seq++
	e.ID = strconv.Itoa(t.base.seq + t.seq)
	if e.Payload == nil {
		e.Payload = map[string]any{}
	}
	t.history = append(t.history, clone(e))
	return nil
}

func ik(scope, key string) string { return scope + "\x00" + key }

func (t *tx) ClaimIdempotency(scope, key, hash string) (*ports.IdempotencyRecord, bool, error) {
	k := ik(scope, key)
	if r, ok := t.idem[k]; ok {
		return &r, false, nil
	}
	if r, ok := t.base.idem[k]; ok && !t.dropped[k] {
		return &r, false, nil
	}
	delete(t.dropped, k)
	t.idem[k] = ports.IdempotencyRecord{Key: key, RequestHash: hash, CreatedAt: t.clock.Now()}
	return nil, true, nil
}

func (t *tx) PutIdempotency(scope string, r ports.IdempotencyRecord) error {
	r.CreatedAt = t.clock.Now()
	t.idem[ik(scope, r.Key)] = r
	return nil
}

func (t *tx) DropIdempotency(scope, key string) error {
	k := ik(scope, key)
	delete(t.idem, k)
	t.dropped[k] = true
	return nil
}

func (t *tx) RecordExecution(e ports.ActionExecution) error {
	t.exec[e.IncidentID+"\x00"+e.Key] = e
	return nil
}

func (t *tx) Enqueue(m ports.OutboxMessage) error {
	t.seq++
	m.ID = "obx-" + strconv.Itoa(t.base.seq+t.seq)
	m.CreatedAt = t.clock.Now()
	t.outbox = append(t.outbox, m)
	return nil
}

func (t *tx) AddCorrection(c ports.Correction) error {
	t.corrections = append(t.corrections, c)
	return nil
}

func (t *tx) SetControl(c ports.Control) error { t.control = &c; return nil }

func (t *tx) SetAllAutonomy(a domain.Autonomy) (int, error) {
	n := 0
	for id, i := range t.base.incidents {
		if _, staged := t.inc[id]; !staged {
			t.inc[id] = clone(i)
		}
	}
	for id, i := range t.inc {
		if i.Autonomy != a {
			i.Autonomy = a
			i.UpdatedAt = t.clock.Now()
			t.inc[id] = i
			n++
		}
	}
	return n, nil
}

func (t *tx) NextID(prefix string) (string, error) {
	n := t.base.counters[prefix]
	if v, ok := t.counters[prefix]; ok {
		n = v
	}
	n++
	t.counters[prefix] = n
	return fmt.Sprintf("%s-%03d", prefix, n), nil
}

func (t *tx) AppendTrajectory(s domain.TrajectoryStep) error {
	t.seq++
	s.ID = int64(t.base.seq + t.seq)
	t.traj = append(t.traj, s)
	return nil
}

func (t *tx) CountTrajectory(tool, status, incidentID string, since time.Time) (int, error) {
	n := 0
	for _, l := range [][]domain.TrajectoryStep{t.base.traj, t.traj} {
		for _, s := range l {
			if s.Tool == tool && s.Status == status && !s.At.Before(since) && (incidentID == "" || s.IncidentID == incidentID) {
				n++
			}
		}
	}
	return n, nil
}

// LockGlobal is a no-op: memstore transactions are already serialised by one mutex.
func (t *tx) LockGlobal(string) error { return nil }

// ---- reads ----

func (st *Store) Trajectory(ctx context.Context, incidentID string) ([]domain.TrajectoryStep, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	out := []domain.TrajectoryStep{}
	for _, s := range st.s.traj {
		if s.IncidentID == incidentID {
			out = append(out, s)
		}
	}
	return out, nil
}

func (st *Store) Incident(ctx context.Context, id string) (domain.Incident, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	i, ok := st.s.incidents[id]
	if !ok {
		return domain.Incident{}, &domain.NotFoundError{Kind: "incident", ID: id}
	}
	return clone(i), nil
}

func (st *Store) ListIncidents(ctx context.Context, status, severity, service string) ([]domain.Incident, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	out := []domain.Incident{}
	for _, i := range st.s.incidents {
		if (status == "" || string(i.Status) == status) && (severity == "" || string(i.Severity) == severity) && (service == "" || i.Service == service) {
			out = append(out, clone(i))
		}
	}
	sort.Slice(out, func(a, b int) bool {
		if !out[a].CreatedAt.Equal(out[b].CreatedAt) {
			return out[a].CreatedAt.After(out[b].CreatedAt)
		}
		return out[a].ID > out[b].ID
	})
	return out, nil
}

func (st *Store) History(ctx context.Context, entityID string) ([]domain.HistoryEvent, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	out := []domain.HistoryEvent{}
	for _, e := range st.s.history {
		if e.EntityID == entityID {
			out = append(out, clone(e))
		}
	}
	return out, nil
}

func (st *Store) Control(ctx context.Context) (ports.Control, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.s.control, nil
}

func (st *Store) Ping(ctx context.Context) error { return ctx.Err() }

func (st *Store) ClaimOutbox(ctx context.Context, limit int, lease time.Duration, maxAttempts int) ([]ports.OutboxMessage, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	now := st.clock.Now()
	var out []ports.OutboxMessage
	for _, r := range st.s.outbox {
		if len(out) >= limit {
			break
		}
		if r.done || r.msg.Attempts >= maxAttempts || now.Before(r.lockedUntil) {
			continue
		}
		r.msg.Attempts++
		r.lockedUntil = now.Add(lease)
		out = append(out, r.msg)
	}
	return out, nil
}

// OutboxStats reports pending depth and the oldest pending message's age (0 when unknown).
func (st *Store) OutboxStats(ctx context.Context) (int, time.Duration, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	n, now := 0, st.clock.Now()
	var oldest time.Duration
	for _, r := range st.s.outbox {
		if r.done {
			continue
		}
		n++
		if !r.msg.CreatedAt.IsZero() && now.Sub(r.msg.CreatedAt) > oldest {
			oldest = now.Sub(r.msg.CreatedAt)
		}
	}
	return n, oldest, nil
}

func (st *Store) CompleteOutbox(ctx context.Context, id string) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, r := range st.s.outbox {
		if r.msg.ID == id {
			r.done = true
		}
	}
	return nil
}

func (st *Store) FailOutbox(ctx context.Context, id, reason string, retryIn time.Duration) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, r := range st.s.outbox {
		if r.msg.ID == id {
			r.lastError = reason
			r.lockedUntil = st.clock.Now().Add(retryIn)
		}
	}
	return nil
}

func (st *Store) AcquireLease(ctx context.Context, name, holder string, ttl time.Duration) (bool, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	now := st.clock.Now()
	l, ok := st.s.leases[name]
	if ok && l.holder != holder && now.Before(l.until) {
		return false, nil
	}
	st.s.leases[name] = lease{holder, now.Add(ttl)}
	return true, nil
}

func (st *Store) PutLiveScenario(ctx context.Context, id string, doc []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.s.live == nil {
		st.s.live = map[string][]byte{}
	}
	st.s.live[id] = append([]byte(nil), doc...)
	return nil
}

func (st *Store) GetLiveScenario(ctx context.Context, id string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	d, ok := st.s.live[id]
	if !ok {
		return nil, &domain.NotFoundError{Kind: "live scenario", ID: id}
	}
	return append([]byte(nil), d...), nil
}

// Corrections returns recorded corrections, oldest first.
func (st *Store) Corrections(ctx context.Context) ([]ports.Correction, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	return append([]ports.Correction(nil), st.s.corrections...), nil
}

var _ ports.Store = (*Store)(nil)
