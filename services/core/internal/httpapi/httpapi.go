// Package httpapi is the net/http transport for docs/API_CONTRACT.md.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/app"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/config"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/telemetry"
)

const maxBody = 1 << 20

type Options struct {
	Service             *app.Service
	SLO                 *config.SLO
	Metrics             *telemetry.Metrics
	Instance            string
	CORSOrigins         []string
	GithubWebhookSecret string                      // GITHUB_WEBHOOK_SECRET; empty = inbound webhook rejected (401)
	CollectorURL        string                      // OTEL_EXPORTER_OTLP_ENDPOINT; empty = collector reported down
	ReasoningHealth     func() string               // up|down|degraded; nil = up
	TelemetryHealth     func(context.Context) error // live backends probe; nil = not checked
	Log                 *slog.Logger
	// Backend base URLs probed by GET /health; empty = reported "unknown" (not down).
	PrometheusURL, LokiURL, TempoURL, GrafanaURL, WorkerURL string
}

type server struct {
	o       Options
	origins map[string]bool
	mu      sync.Mutex
	colAt   time.Time
	colVal  string
	telAt   time.Time
	telVal  string
	ping    func(context.Context) error // postgres probe; defaults to Service.Ping
	hAt     time.Time
	hVal    healthReport
}

func NewRouter(o Options) http.Handler {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Metrics == nil {
		o.Metrics = telemetry.NewMetrics(o.Instance)
	}
	s := &server{o: o, origins: map[string]bool{}}
	if o.Service != nil {
		s.ping = o.Service.Ping
	}
	for _, origin := range o.CORSOrigins {
		if origin != "*" {
			s.origins[origin] = true
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /webhooks/github", s.githubWebhook)
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /readyz", s.readyz)
	mux.HandleFunc("GET /health", s.health)
	mux.Handle("GET /metrics", promhttp.HandlerFor(o.Metrics.Registry, promhttp.HandlerOpts{}))
	mux.HandleFunc("GET /services", s.services)
	mux.HandleFunc("GET /slo", s.slo)
	mux.HandleFunc("PUT /slo", post(s, o.Service.SetSLO))
	mux.HandleFunc("GET /observations", s.observations)
	mux.HandleFunc("GET /incidents", s.listIncidents)
	mux.HandleFunc("GET /incidents/{id}", s.getIncident)
	mux.HandleFunc("GET /calibration", s.calibration)
	mux.HandleFunc("GET /incidents/{id}/review", s.review)
	mux.HandleFunc("POST /incidents/{id}/attribution", post(s, o.Service.DecideAttribution))
	mux.HandleFunc("PATCH /incidents/{id}", post(s, o.Service.Patch))
	mux.HandleFunc("POST /incidents/{id}/plans", post(s, o.Service.CreatePlan))
	mux.HandleFunc("POST /incidents/{id}/approvals", post(s, o.Service.Approvals))
	mux.HandleFunc("POST /incidents/{id}/actions", post(s, o.Service.Execute))
	mux.HandleFunc("POST /incidents/{id}/remediation/git", post(s, o.Service.RemediateGit))
	mux.HandleFunc("GET /incidents/{id}/saga", s.saga)
	mux.HandleFunc("POST /incidents/{id}/verification", post(s, o.Service.Verify))
	mux.HandleFunc("POST /incidents/{id}/closure", post(s, o.Service.Close))
	mux.HandleFunc("PATCH /incidents/{id}/autonomy", post(s, o.Service.SetAutonomy))
	mux.HandleFunc("POST /incidents/{id}/agent/run", post(s, o.Service.RunAgent))
	mux.HandleFunc("GET /incidents/{id}/trajectory", s.trajectory)
	mux.HandleFunc("POST /incidents/{id}/reopen", post(s, o.Service.Reopen))
	mux.HandleFunc("POST /incidents/{id}/takeover", post(s, o.Service.Takeover))
	mux.HandleFunc("POST /control/kill-switch", s.killSwitch)
	mux.HandleFunc("GET /control", s.control)
	mux.HandleFunc("GET /revisions", s.revisions)
	mux.HandleFunc("GET /history/{entity_id}", s.history)
	mux.HandleFunc("GET /incidents/{id}/rebuild", s.rebuild)
	mux.HandleFunc("POST /scenarios/{id}/run", s.runScenario)
	mux.HandleFunc("GET /slo/export", s.sloExport)
	mux.HandleFunc("GET /slo/services", s.serviceSLIs)
	return s.middleware(mux)
}

// ---- JSON + errors ----

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type errBody struct {
	Error         string            `json:"error"`
	Message       string            `json:"message"`
	Detail        string            `json:"detail,omitempty"`
	CurrentStatus string            `json:"current_status,omitempty"`
	Fields        map[string]string `json:"fields,omitempty"`
	RequiredRole  string            `json:"required_role,omitempty"`
	Human         string            `json:"human,omitempty"`
	ChangedAt     string            `json:"changed_at,omitempty"`
	ManualReview  bool              `json:"manual_review,omitempty"`
	Guard         string            `json:"guard,omitempty"`
}

func (s *server) fail(w http.ResponseWriter, r *http.Request, err error) {
	var d *app.Detailed
	b := errBody{}
	if errors.As(err, &d) {
		b.Detail, b.CurrentStatus, b.Guard = d.Detail, string(d.Status), d.Guard
		if d.Human != "" {
			b.Human, b.ChangedAt = d.Human, d.ChangedAt.UTC().Format(time.RFC3339)
		}
	}
	status := http.StatusInternalServerError
	var (
		ve *domain.ValidationError
		nf *domain.NotFoundError
		fb *domain.ForbiddenError
		am *domain.ApprovalMissingError
		it *domain.InvalidTransitionError
		rh *domain.RecentHumanChangeError
		vm *domain.VerificationMissingError
		im *domain.IdempotencyMismatchError
		du *domain.DependencyUnavailableError
	)
	switch {
	case errors.As(err, &ve):
		status, b.Error, b.Fields = http.StatusBadRequest, domain.CodeValidationFailed, ve.Fields
		b.Detail = "fix the listed fields and retry"
	case errors.As(err, &nf):
		status, b.Error = http.StatusNotFound, domain.CodeNotFound
	case errors.As(err, &fb):
		status, b.Error, b.RequiredRole = http.StatusForbidden, domain.CodeForbidden, fb.RequiredRole
		b.Detail = "switch to a role that is at least " + fb.RequiredRole
	case errors.As(err, &am):
		status, b.Error, b.CurrentStatus = http.StatusConflict, domain.CodeApprovalMissing, string(am.Status)
		if b.Detail == "" {
			b.Detail = "an approver must approve this exact action first"
		}
	case errors.As(err, &it):
		status, b.Error = http.StatusConflict, domain.CodeInvalidTransition
		if b.CurrentStatus == "" {
			b.CurrentStatus = string(it.From)
		}
	case errors.As(err, &rh):
		status, b.Error, b.Human, b.ChangedAt = http.StatusConflict, domain.CodeRecentHumanChange, rh.Human, rh.ChangedAt.UTC().Format(time.RFC3339)
		if b.Detail == "" {
			b.Detail = "a human changed the target recently; wait for the hold to pass or escalate"
		}
	case errors.As(err, &vm):
		status, b.Error = http.StatusConflict, domain.CodeVerificationMissing
		b.Detail = "record verification (cause removed and symptom resolved) first"
	case errors.As(err, &im):
		status, b.Error = http.StatusUnprocessableEntity, domain.CodeIdempotencyMismatch
		b.Detail = "use a new Idempotency-Key for a different request"
	case errors.As(err, &du), errors.Is(err, context.DeadlineExceeded):
		status, b.Error, b.ManualReview = http.StatusServiceUnavailable, domain.CodeDependencyUnavailable, true
		err = errors.New("a dependency is unavailable; manual review required")
	default:
		s.o.Log.ErrorContext(r.Context(), "request failed", "err", err)
		b.Error, b.Message = "INTERNAL", "internal error"
		writeJSON(w, status, b)
		return
	}
	b.Message = err.Error()
	writeJSON(w, status, b)
}

func decode(r *http.Request, dst any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return nil // empty body = no fields
		}
		var mb *http.MaxBytesError
		if errors.As(err, &mb) {
			return &domain.ValidationError{Fields: map[string]string{"body": "request body exceeds 1MB"}}
		}
		return &domain.ValidationError{Fields: map[string]string{"body": "invalid JSON: " + err.Error()}}
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return &domain.ValidationError{Fields: map[string]string{"body": "unexpected data after JSON body"}}
	}
	return nil
}

func actor(r *http.Request) app.Actor {
	name := strings.TrimSpace(r.Header.Get("X-Actor"))
	if name == "" || len(name) > 100 {
		name = "anonymous"
	}
	role := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Role")))
	if _, ok := map[string]bool{"viewer": true, "operator": true, "approver": true, "admin": true}[role]; !ok {
		role = "viewer"
	}
	return app.Actor{Name: name, Role: role}
}

func (s *server) reply(w http.ResponseWriter, r *http.Request, res app.Result, err error) {
	if err != nil {
		s.fail(w, r, err)
		return
	}
	body := res.Body
	if res.Replayed {
		var m map[string]json.RawMessage
		if json.Unmarshal(body, &m) == nil {
			m["replayed"] = json.RawMessage("true")
			body, _ = json.Marshal(m)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(res.Status)
	_, _ = w.Write(append(body, '\n'))
}

// post adapts an app mutation taking (actor, key, id, body) to a handler.
func post[T any](s *server, call func(context.Context, app.Actor, string, string, T) (app.Result, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req T
		if err := decode(r, &req); err != nil {
			s.fail(w, r, err)
			return
		}
		res, err := call(r.Context(), actor(r), r.Header.Get("Idempotency-Key"), r.PathValue("id"), req)
		s.reply(w, r, res, err)
	}
}

// liveScenarioID is the one scenario whose evidence is posted in the request body.
const liveScenarioID = app.LiveScenarioID

const maxIngestBody = 8 << 20

func (s *server) runScenario(w http.ResponseWriter, r *http.Request) {
	if r.PathValue("id") == liveScenarioID {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxIngestBody))
		if err != nil {
			s.fail(w, r, &domain.ValidationError{Fields: map[string]string{"body": "unreadable or larger than 8 MiB"}})
			return
		}
		res, err := s.o.Service.IngestScenario(r.Context(), actor(r), r.Header.Get("Idempotency-Key"), body)
		s.reply(w, r, res, err)
		return
	}
	var req app.PlanReq
	if err := decode(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	key := r.Header.Get("Idempotency-Key")
	if key == "" {
		key = req.IdempotencyKey
	}
	res, err := s.o.Service.RunScenario(r.Context(), actor(r), key, r.PathValue("id"))
	s.reply(w, r, res, err)
}

func (s *server) killSwitch(w http.ResponseWriter, r *http.Request) {
	var req app.KillSwitchReq
	if err := decode(r, &req); err != nil {
		s.fail(w, r, err)
		return
	}
	res, err := s.o.Service.KillSwitch(r.Context(), actor(r), r.Header.Get("Idempotency-Key"), req)
	s.reply(w, r, res, err)
}

// ---- reads ----

func (s *server) healthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]string{"status": "ok", "instance_id": s.o.Instance})
}

func (s *server) collector() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Since(s.colAt) < 5*time.Second {
		return s.colVal
	}
	v := "down"
	if u, err := url.Parse(s.o.CollectorURL); err == nil && u.Host != "" {
		host := u.Host
		if u.Port() == "" {
			host = net.JoinHostPort(u.Hostname(), "4318")
		}
		if c, err := net.DialTimeout("tcp", host, 500*time.Millisecond); err == nil {
			_ = c.Close()
			v = "up"
		}
	}
	s.colAt, s.colVal = time.Now(), v
	return v
}

func (s *server) telemetryDep(ctx context.Context) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Since(s.telAt) < 5*time.Second {
		return s.telVal
	}
	pctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	v := "up"
	if err := s.o.TelemetryHealth(pctx); err != nil {
		v = "down"
	}
	s.telAt, s.telVal = time.Now(), v
	return v
}

func (s *server) readyz(w http.ResponseWriter, r *http.Request) {
	deps := map[string]string{"postgres": "up", "llm": "up", "collector": s.collector()}
	if err := s.o.Service.Ping(r.Context()); err != nil {
		deps["postgres"] = "down"
	}
	if s.o.ReasoningHealth != nil {
		deps["llm"] = s.o.ReasoningHealth()
	} else {
		deps["llm"] = s.o.Service.ReasoningHealth()
	}
	if s.o.TelemetryHealth != nil {
		deps["telemetry"] = s.telemetryDep(r.Context())
	}
	status, code := "ready", 200
	if deps["postgres"] != "up" {
		status, code = "not_ready", 503
	} else if deps["llm"] != "up" || deps["collector"] != "up" || (deps["telemetry"] != "" && deps["telemetry"] != "up") {
		status = "degraded"
	}
	writeJSON(w, code, map[string]any{"status": status, "instance_id": s.o.Instance, "dependencies": deps})
}

func (s *server) services(w http.ResponseWriter, r *http.Request) {
	l, err := s.o.Service.Services(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(l))
	for _, x := range l {
		out = append(out, map[string]any{"name": x.Name, "owner_team": x.OwnerTeam, "edge_path": x.EdgePath})
	}
	writeJSON(w, 200, out)
}

func (s *server) slo(w http.ResponseWriter, r *http.Request) {
	slo := s.o.SLO
	svcs := map[string]any{}
	live := s.o.Service.ActiveSLO(r.Context())
	for n, v := range slo.Services {
		svcs[n] = map[string]any{"edge_path": v.EdgePath, "measured_at": v.MeasuredAt, "objective": v.Objective, "window_days": v.WindowDays, "budgeting_method": v.BudgetingMethod}
		if v.EdgePath { // the live objective/window apply to every edge-path service
			svcs[n].(map[string]any)["objective"], svcs[n].(map[string]any)["window_days"] = live.Objective, live.WindowDays
		}
	}
	ex := []map[string]any{}
	for _, e := range slo.Exclusions {
		ex = append(ex, map[string]any{"id": e.ID, "enabled": e.Enabled, "match": e.Match})
	}
	out := map[string]any{"services": svcs, "exclusions": ex, "burn_rate_ladder": domain.LadderView(live.Ladder),
		"version": live.Version, "objective": live.Objective, "window_days": live.WindowDays, "updated_by": live.UpdatedBy}
	if !live.UpdatedAt.IsZero() {
		out["updated_at"] = live.UpdatedAt
	}
	writeJSON(w, 200, out)
}

func (s *server) observations(w http.ResponseWriter, r *http.Request) {
	ind, err := s.o.Service.Observe(r.Context(), r.URL.Query().Get("scenario"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, 200, ind)
}

func (s *server) listIncidents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	l, err := s.o.Service.ListIncidents(r.Context(), q.Get("status"), q.Get("severity"), q.Get("service"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, 200, l)
}

func (s *server) getIncident(w http.ResponseWriter, r *http.Request) {
	i, err := s.o.Service.Incident(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, 200, i)
}

func (s *server) trajectory(w http.ResponseWriter, r *http.Request) {
	l, err := s.o.Service.Trajectory(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, 200, l)
}

func (s *server) control(w http.ResponseWriter, r *http.Request) {
	c, err := s.o.Service.Control(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, 200, c)
}

func (s *server) revisions(w http.ResponseWriter, r *http.Request) {
	l, err := s.o.Service.Revisions(r.Context(), r.URL.Query().Get("path"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(l))
	for _, c := range l {
		out = append(out, map[string]any{"id": c.ID, "repository": c.Repository, "path": c.Path, "object_kind": c.ObjectKind, "object_name": c.ObjectName,
			"field": c.Field, "previous_value": c.PreviousValue, "current_value": c.CurrentValue, "author": c.Author, "message": c.Message,
			"committed_at": c.At.UTC().Format(time.RFC3339), "is_emergency": c.IsEmergency})
	}
	writeJSON(w, 200, out)
}

func (s *server) history(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("entity_id")
	l, err := s.o.Service.History(r.Context(), id)
	if err == nil && len(l) == 0 && id != "control" {
		_, err = s.o.Service.Incident(r.Context(), id) // unknown entity -> 404, never an empty guess
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, 200, l)
}

// rebuild is the read-only CQRS/event-sourcing check: state reconstructed from history vs stored state.
func (s *server) rebuild(w http.ResponseWriter, r *http.Request) {
	rb, err := s.o.Service.Rebuild(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"incident_id": rb.EntityID, "rebuilt": rb.Rebuilt, "stored": rb.Stored, "consistent": rb.Consistent, "diff": rb.Diff, "events_replayed": rb.Events})
}

func (s *server) sloExport(w http.ResponseWriter, r *http.Request) {
	format := r.URL.Query().Get("format")
	if format == "" {
		format = "openslo"
	}
	out, err := s.o.Service.SLOExport(format)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.WriteHeader(200)
	_, _ = w.Write([]byte(out))
}

func (s *server) calibration(w http.ResponseWriter, r *http.Request) {
	c, err := s.o.Service.Calibration(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, 200, c)
}

func (s *server) review(w http.ResponseWriter, r *http.Request) {
	p, err := s.o.Service.Review(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if r.URL.Query().Get("format") == "markdown" {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		_, _ = w.Write([]byte(p.Markdown))
		return
	}
	writeJSON(w, 200, p)
}
