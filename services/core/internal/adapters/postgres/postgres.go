// Package postgres implements ports.Store on pgx/v5. Optimistic locking uses
// incidents.version; history is append-only; idempotency uses INSERT ... ON CONFLICT
// DO NOTHING + SELECT ... FOR UPDATE so concurrent same-key requests apply once.
package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

const (
	txTimeout    = 10 * time.Second
	queryTimeout = 5 * time.Second
	maxList      = 500
	maxHistory   = 2000
)

type Store struct {
	pool  *pgxpool.Pool
	clock ports.Clock
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now().UTC() }

// Open connects and pings. The pool has bounded size and lifetimes.
func Open(ctx context.Context, url string, clock ports.Clock) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 20
	cfg.MaxConnLifetime = 30 * time.Minute
	cfg.ConnConfig.ConnectTimeout = 5 * time.Second
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	if clock == nil {
		clock = realClock{}
	}
	return &Store{pool: pool, clock: clock}, nil
}

func (s *Store) Close() { s.pool.Close() }

func (s *Store) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return s.pool.Ping(ctx)
}

func (s *Store) InTx(ctx context.Context, fn func(ports.Tx) error) error {
	ctx, cancel := context.WithTimeout(ctx, txTimeout)
	defer cancel()
	t, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return err
	}
	defer func() { _ = t.Rollback(context.WithoutCancel(ctx)) }()
	x := &tx{ctx: ctx, tx: t, versions: map[string]int{}, clock: s.clock}
	if err := fn(x); err != nil {
		return err
	}
	return t.Commit(ctx)
}

type tx struct {
	ctx      context.Context
	tx       pgx.Tx
	versions map[string]int
	clock    ports.Clock
}

const incCols = `id, coalesce(scenario,''), service, status, processing_state, coalesce(severity,''), coalesce(autonomy,''),
 coalesce(summary,''), indicator, attribution, blast_radius, verification, coalesce(budget_consumed_fraction,0)::float8, version, created_at, updated_at, extra`

type queryer interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// incExtra holds incident fields without their own column (migration 0004).
type incExtra struct {
	SeverityReason string             `json:"severity_reason,omitempty"`
	Closure        *domain.Closure    `json:"closure,omitempty"`
	Reopens        []domain.Reopening `json:"reopens,omitempty"`
	RecurrenceOf   string             `json:"recurrence_of,omitempty"`
	ReviewQuestion string             `json:"review_question,omitempty"`
	SLOEval        *domain.SLOEval    `json:"slo_eval,omitempty"`
}

func scanIncident(r pgx.Row) (domain.Incident, int, error) {
	var i domain.Incident
	var status, sev, aut string
	var ind, attr, blast, ver, extra []byte
	var v int
	if err := r.Scan(&i.ID, &i.Scenario, &i.Service, &status, &i.ProcessingState, &sev, &aut, &i.Summary,
		&ind, &attr, &blast, &ver, &i.BudgetConsumed, &v, &i.CreatedAt, &i.UpdatedAt, &extra); err != nil {
		return i, 0, err
	}
	i.Status, i.Severity, i.Autonomy = domain.Status(status), domain.Severity(sev), domain.Autonomy(aut)
	for _, p := range []struct {
		raw []byte
		dst any
	}{{ind, &i.Indicator}, {attr, &i.Attribution}, {blast, &i.BlastRadius}, {ver, &i.Verification}} {
		if len(p.raw) > 0 {
			if err := json.Unmarshal(p.raw, p.dst); err != nil {
				return i, 0, err
			}
		}
	}
	if len(extra) > 0 {
		var x incExtra
		if err := json.Unmarshal(extra, &x); err != nil {
			return i, 0, err
		}
		i.SeverityReason, i.Closure, i.Reopens, i.RecurrenceOf, i.ReviewQuestion, i.SLOEval = x.SeverityReason, x.Closure, x.Reopens, x.RecurrenceOf, x.ReviewQuestion, x.SLOEval
	}
	i.Plans = []domain.Plan{}
	return i, v, nil
}

// loadPlans fills Plans for all incidents with one query (no N+1).
func loadPlans(ctx context.Context, q queryer, incs []domain.Incident) error {
	if len(incs) == 0 {
		return nil
	}
	ids := make([]string, len(incs))
	idx := map[string]int{}
	for n, i := range incs {
		ids[n] = i.ID
		idx[i.ID] = n
	}
	rows, err := q.Query(ctx, `SELECT id, incident_id, status, created_by, actions, hold FROM plans WHERE incident_id = ANY($1) ORDER BY created_at, id`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var p domain.Plan
		var st string
		var acts []byte
		if err := rows.Scan(&p.ID, &p.IncidentID, &st, &p.CreatedBy, &acts, &p.Hold); err != nil {
			return err
		}
		p.Status = domain.PlanStatus(st)
		if err := json.Unmarshal(acts, &p.Actions); err != nil {
			return err
		}
		n := idx[p.IncidentID]
		incs[n].Plans = append(incs[n].Plans, p)
	}
	return rows.Err()
}

func (t *tx) Incident(id string) (domain.Incident, error) {
	i, v, err := scanIncident(t.tx.QueryRow(t.ctx, `SELECT `+incCols+` FROM incidents WHERE id=$1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return i, &domain.NotFoundError{Kind: "incident", ID: id}
	}
	if err != nil {
		return i, err
	}
	one := []domain.Incident{i}
	if err := loadPlans(t.ctx, t.tx, one); err != nil {
		return i, err
	}
	t.versions[id] = v
	return one[0], nil
}

func jsonOrNull(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if string(b) == "null" {
		return nil, err
	}
	return b, err
}

func (t *tx) SaveIncident(i domain.Incident) error {
	ind, err := json.Marshal(i.Indicator)
	if err != nil {
		return err
	}
	attr, _ := jsonOrNull(i.Attribution)
	blast, _ := jsonOrNull(i.BlastRadius)
	ver, _ := jsonOrNull(i.Verification)
	extra, err := json.Marshal(incExtra{SeverityReason: i.SeverityReason, Closure: i.Closure, Reopens: i.Reopens, RecurrenceOf: i.RecurrenceOf, ReviewQuestion: i.ReviewQuestion, SLOEval: i.SLOEval})
	if err != nil {
		return err
	}
	i.UpdatedAt = t.clock.Now()
	if v, read := t.versions[i.ID]; read {
		tag, err := t.tx.Exec(t.ctx, `UPDATE incidents SET scenario=$2, service=$3, status=$4, processing_state=$5, severity=$6, autonomy=$7,
		 summary=$8, indicator=$9, attribution=$10, blast_radius=$11, verification=$12, budget_consumed_fraction=$13, updated_at=$14, extra=$16, version=version+1
		 WHERE id=$1 AND version=$15`,
			i.ID, i.Scenario, i.Service, string(i.Status), i.ProcessingState, string(i.Severity), string(i.Autonomy), i.Summary,
			ind, attr, blast, ver, i.BudgetConsumed, i.UpdatedAt, v, extra)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ports.ErrConflict
		}
		t.versions[i.ID] = v + 1
	} else {
		if i.CreatedAt.IsZero() {
			i.CreatedAt = i.UpdatedAt
		}
		if _, err := t.tx.Exec(t.ctx, `INSERT INTO incidents (id, scenario, service, status, processing_state, severity, autonomy, summary, indicator,
		 attribution, blast_radius, verification, budget_consumed_fraction, created_at, updated_at, extra) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
			i.ID, i.Scenario, i.Service, string(i.Status), i.ProcessingState, string(i.Severity), string(i.Autonomy), i.Summary,
			ind, attr, blast, ver, i.BudgetConsumed, i.CreatedAt, i.UpdatedAt, extra); err != nil {
			return err
		}
		t.versions[i.ID] = 1
	}
	for _, p := range i.Plans {
		acts, err := json.Marshal(p.Actions)
		if err != nil {
			return err
		}
		if _, err := t.tx.Exec(t.ctx, `INSERT INTO plans (id, incident_id, status, created_by, actions, hold) VALUES ($1,$2,$3,$4,$5,$6)
		 ON CONFLICT (id) DO UPDATE SET status=EXCLUDED.status, actions=EXCLUDED.actions, hold=EXCLUDED.hold`,
			p.ID, i.ID, string(p.Status), p.CreatedBy, acts, p.Hold); err != nil {
			return err
		}
	}
	return nil
}

func (t *tx) AppendHistory(e domain.HistoryEvent) error {
	if e.Payload == nil {
		e.Payload = map[string]any{}
	}
	p, err := json.Marshal(e.Payload)
	if err != nil {
		return err
	}
	if e.At.IsZero() {
		e.At = t.clock.Now()
	}
	var inc *string
	if len(e.EntityID) > 4 && e.EntityID[:4] == "INC-" {
		inc = &e.EntityID
	}
	_, err = t.tx.Exec(t.ctx, `INSERT INTO history_events (entity_id, incident_id, type, actor, instance_id, payload, at) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		e.EntityID, inc, e.Type, e.Actor, e.InstanceID, p, e.At)
	return err
}

func (t *tx) ClaimIdempotency(scope, key, hash string) (*ports.IdempotencyRecord, bool, error) {
	tag, err := t.tx.Exec(t.ctx, `INSERT INTO request_idempotency (scope, key, request_hash) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, scope, key, hash)
	if err != nil {
		return nil, false, err
	}
	if tag.RowsAffected() == 1 {
		return nil, true, nil
	}
	var r ports.IdempotencyRecord
	var st *int
	err = t.tx.QueryRow(t.ctx, `SELECT key, request_hash, response_status, response_body, created_at FROM request_idempotency WHERE scope=$1 AND key=$2 FOR UPDATE`,
		scope, key).Scan(&r.Key, &r.RequestHash, &st, &r.Response, &r.CreatedAt)
	if err != nil {
		return nil, false, err
	}
	if st != nil {
		r.Status = *st
	}
	return &r, false, nil
}

func (t *tx) PutIdempotency(scope string, r ports.IdempotencyRecord) error {
	_, err := t.tx.Exec(t.ctx, `UPDATE request_idempotency SET response_status=$3, response_body=$4 WHERE scope=$1 AND key=$2`, scope, r.Key, r.Status, r.Response)
	return err
}

func (t *tx) DropIdempotency(scope, key string) error {
	_, err := t.tx.Exec(t.ctx, `DELETE FROM request_idempotency WHERE scope=$1 AND key=$2`, scope, key)
	return err
}

func (t *tx) RecordExecution(e ports.ActionExecution) error {
	_, err := t.tx.Exec(t.ctx, `INSERT INTO action_executions (idempotency_key, incident_id, action_id, request_hash, status, response) VALUES ($1,$2,$3,$4,$5,$6)
	 ON CONFLICT (incident_id, idempotency_key) DO UPDATE SET status=EXCLUDED.status, response=EXCLUDED.response`,
		e.Key, e.IncidentID, e.ActionID, e.RequestHash, e.Status, e.Response)
	return err
}

func (t *tx) Enqueue(m ports.OutboxMessage) error {
	payload := m.Payload
	if len(payload) == 0 {
		payload = []byte("{}")
	}
	_, err := t.tx.Exec(t.ctx, `INSERT INTO outbox (aggregate, event_type, payload) VALUES ($1,$2,$3)`, m.Aggregate, m.Topic, payload)
	return err
}

func (t *tx) AddCorrection(c ports.Correction) error {
	if c.At.IsZero() {
		c.At = t.clock.Now()
	}
	_, err := t.tx.Exec(t.ctx, `INSERT INTO corrections (incident_id, field, "from", "to", actor, reason, at) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		c.IncidentID, c.Field, nullJSON(c.From), nullJSON(c.To), c.Actor, c.Reason, c.At)
	return err
}

func nullJSON(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return b
}

func (t *tx) SetControl(c ports.Control) error {
	_, err := t.tx.Exec(t.ctx, `UPDATE control SET kill_switch=$1, default_autonomy=CASE WHEN $2='' THEN default_autonomy ELSE $2 END, updated_by=$3, updated_at=$4 WHERE singleton`,
		c.KillSwitch, string(c.DefaultAutonomy), c.UpdatedBy, t.clock.Now())
	return err
}

func (t *tx) SetAllAutonomy(a domain.Autonomy) (int, error) {
	tag, err := t.tx.Exec(t.ctx, `UPDATE incidents SET autonomy=$1, version=version+1, updated_at=$2 WHERE autonomy IS DISTINCT FROM $1`, string(a), t.clock.Now())
	return int(tag.RowsAffected()), err
}

func (t *tx) AppendTrajectory(s domain.TrajectoryStep) error {
	_, err := t.tx.Exec(t.ctx, `INSERT INTO agent_trajectory (incident_id, loop_id, seq, tool, args_hash, result_summary, tokens, latency_ms, guard, status, at)
	 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, s.IncidentID, s.LoopID, s.Seq, s.Tool, s.ArgsHash, s.ResultSummary, s.Tokens, s.LatencyMs, s.Guard, s.Status, s.At)
	return err
}

func (t *tx) CountTrajectory(tool, status, incidentID string, since time.Time) (int, error) {
	var n int
	err := t.tx.QueryRow(t.ctx, `SELECT count(*) FROM agent_trajectory WHERE tool=$1 AND status=$2 AND at >= $3 AND ($4 = '' OR incident_id = $4)`,
		tool, status, since, incidentID).Scan(&n)
	return n, err
}

func (t *tx) LockGlobal(name string) error {
	_, err := t.tx.Exec(t.ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, name)
	return err
}

func (t *tx) NextID(prefix string) (string, error) {
	var id string
	err := t.tx.QueryRow(t.ctx, `SELECT next_id($1)`, prefix).Scan(&id)
	return id, err
}

// ---- reads ----

func (s *Store) Incident(ctx context.Context, id string) (domain.Incident, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	i, _, err := scanIncident(s.pool.QueryRow(ctx, `SELECT `+incCols+` FROM incidents WHERE id=$1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return i, &domain.NotFoundError{Kind: "incident", ID: id}
	}
	if err != nil {
		return i, err
	}
	one := []domain.Incident{i}
	if err := loadPlans(ctx, s.pool, one); err != nil {
		return i, err
	}
	return one[0], nil
}

func (s *Store) ListIncidents(ctx context.Context, status, severity, service string) ([]domain.Incident, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	rows, err := s.pool.Query(ctx, `SELECT `+incCols+` FROM incidents
	 WHERE ($1='' OR status=$1) AND ($2='' OR severity=$2) AND ($3='' OR service=$3)
	 ORDER BY created_at DESC, id DESC LIMIT `+strconv.Itoa(maxList), status, severity, service)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Incident{}
	for rows.Next() {
		i, _, err := scanIncident(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	return out, loadPlans(ctx, s.pool, out)
}

func (s *Store) History(ctx context.Context, entityID string) ([]domain.HistoryEvent, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	rows, err := s.pool.Query(ctx, `SELECT id, entity_id, type, actor, coalesce(instance_id,''), payload, at FROM history_events
	 WHERE entity_id=$1 ORDER BY at, id LIMIT `+strconv.Itoa(maxHistory), entityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.HistoryEvent{}
	for rows.Next() {
		var e domain.HistoryEvent
		var id int64
		var p []byte
		if err := rows.Scan(&id, &e.EntityID, &e.Type, &e.Actor, &e.InstanceID, &p, &e.At); err != nil {
			return nil, err
		}
		e.ID = strconv.FormatInt(id, 10)
		if err := json.Unmarshal(p, &e.Payload); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) Trajectory(ctx context.Context, incidentID string) ([]domain.TrajectoryStep, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	rows, err := s.pool.Query(ctx, `SELECT id, incident_id, loop_id, seq, tool, args_hash, result_summary, tokens, latency_ms, guard, status, at
	 FROM agent_trajectory WHERE incident_id=$1 ORDER BY id LIMIT `+strconv.Itoa(maxHistory), incidentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.TrajectoryStep{}
	for rows.Next() {
		var st domain.TrajectoryStep
		if err := rows.Scan(&st.ID, &st.IncidentID, &st.LoopID, &st.Seq, &st.Tool, &st.ArgsHash, &st.ResultSummary, &st.Tokens, &st.LatencyMs, &st.Guard, &st.Status, &st.At); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

func (s *Store) Control(ctx context.Context) (ports.Control, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	var c ports.Control
	var a string
	err := s.pool.QueryRow(ctx, `SELECT kill_switch, default_autonomy, updated_by FROM control WHERE singleton`).Scan(&c.KillSwitch, &a, &c.UpdatedBy)
	if d := domain.Autonomy(a); d.Valid() {
		c.DefaultAutonomy = d
	}
	return c, err
}

// Corrections returns recorded operator corrections, oldest first (bounded).
func (s *Store) Corrections(ctx context.Context) ([]ports.Correction, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	rows, err := s.pool.Query(ctx, `SELECT incident_id, field, "from", "to", actor, coalesce(reason,''), at FROM corrections ORDER BY at, id LIMIT 5000`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ports.Correction{}
	for rows.Next() {
		var c ports.Correction
		if err := rows.Scan(&c.IncidentID, &c.Field, &c.From, &c.To, &c.Actor, &c.Reason, &c.At); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// OutboxStats reports pending depth and the oldest pending message's age.
func (s *Store) OutboxStats(ctx context.Context) (int, time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	var n int
	var age float64
	err := s.pool.QueryRow(ctx, `SELECT count(*), COALESCE(EXTRACT(EPOCH FROM now() - min(created_at))::float8, 0) FROM outbox WHERE published_at IS NULL AND attempts < 8`).Scan(&n, &age)
	return n, time.Duration(age * float64(time.Second)), err
}

func (s *Store) ClaimOutbox(ctx context.Context, limit int, lease time.Duration, maxAttempts int) ([]ports.OutboxMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	rows, err := s.pool.Query(ctx, `WITH c AS (
	  SELECT id FROM outbox WHERE published_at IS NULL AND attempts < $3 AND (locked_until IS NULL OR locked_until < now())
	  ORDER BY created_at LIMIT $1 FOR UPDATE SKIP LOCKED)
	 UPDATE outbox o SET locked_until = now() + make_interval(secs => $2), attempts = o.attempts + 1
	 FROM c WHERE o.id = c.id
	 RETURNING o.id::text, o.aggregate, o.event_type, o.payload, o.attempts, o.created_at`, limit, lease.Seconds(), maxAttempts)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ports.OutboxMessage
	for rows.Next() {
		var m ports.OutboxMessage
		if err := rows.Scan(&m.ID, &m.Aggregate, &m.Topic, &m.Payload, &m.Attempts, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) CompleteOutbox(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	_, err := s.pool.Exec(ctx, `UPDATE outbox SET published_at = now(), locked_until = NULL, last_error = NULL WHERE id = $1::uuid`, id)
	return err
}

func (s *Store) FailOutbox(ctx context.Context, id, reason string, retryIn time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	_, err := s.pool.Exec(ctx, `UPDATE outbox SET last_error = $2, locked_until = now() + make_interval(secs => $3) WHERE id = $1::uuid`, id, reason, retryIn.Seconds())
	return err
}

func (s *Store) AcquireLease(ctx context.Context, name, holder string, ttl time.Duration) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	var h string
	err := s.pool.QueryRow(ctx, `INSERT INTO leases AS l (name, holder, expires_at) VALUES ($1, $2, now() + make_interval(secs => $3))
	 ON CONFLICT (name) DO UPDATE SET holder = EXCLUDED.holder, expires_at = EXCLUDED.expires_at
	 WHERE l.holder = EXCLUDED.holder OR l.expires_at < now() RETURNING holder`, name, holder, ttl.Seconds()).Scan(&h)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil && h == holder, err
}

func (s *Store) PutLiveScenario(ctx context.Context, id string, doc []byte) error {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	_, err := s.pool.Exec(ctx, `INSERT INTO live_scenarios (id, doc) VALUES ($1, $2::jsonb)
	 ON CONFLICT (id) DO UPDATE SET doc = EXCLUDED.doc, updated_at = now()`, id, string(doc))
	return err
}

func (s *Store) GetLiveScenario(ctx context.Context, id string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	var doc []byte
	err := s.pool.QueryRow(ctx, `SELECT doc FROM live_scenarios WHERE id = $1`, id).Scan(&doc)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, &domain.NotFoundError{Kind: "live scenario", ID: id}
	}
	return doc, err
}

var _ ports.Store = (*Store)(nil)
