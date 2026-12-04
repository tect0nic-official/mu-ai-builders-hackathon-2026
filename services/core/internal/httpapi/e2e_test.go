package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/fixture"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/remediation/sim"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/storetest"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/app"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/bootstrap"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/config"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/httpapi"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/telemetry"
)

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *fakeClock) Add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type env struct {
	t     *testing.T
	srv   *httptest.Server
	svc   *app.Service
	sim   *sim.Sim
	store ports.Store
	clock *fakeClock
	seq   int
}

// storeKind selects the store newEnvWith builds; forEachStore sets it per leg.
var storeKind = storetest.Mem

// forEachStore runs a test body on the in-memory store and, when TEST_DATABASE_URL is set, on a
// fresh migrated Postgres database. Tests in this package are sequential, so the global is safe.
func forEachStore(t *testing.T, fn func(t *testing.T)) {
	t.Helper()
	for _, kind := range storetest.Kinds() {
		t.Run(kind, func(t *testing.T) {
			if kind == storetest.PG && os.Getenv("TEST_DATABASE_URL") == "" {
				t.Skip("postgres leg skipped: TEST_DATABASE_URL not set")
			}
			prev := storeKind
			storeKind = kind
			defer func() { storeKind = prev }()
			fn(t)
		})
	}
}

// noCause never proposes a cause (operator-review path).
type noCause struct{}

func (noCause) Attribute(context.Context, ports.AttributionRequest) (domain.Attribution, error) {
	return domain.Attribution{Confidence: "insufficient_evidence", ReasoningAdapter: "rules"}, nil
}

// wrapRemediation lets a test decorate the simulator (e.g. to serve an empty window).
var wrapRemediation func(*sim.Sim) ports.Remediation

// tweakDeps lets a test swap the remediation adapter or enable the Git Saga on the service deps.
var tweakDeps func(*app.Deps, *sim.Sim)

// testNotifier, when set, is wired as the Notification adapter.
var testNotifier ports.Notification

func newEnv(t *testing.T, r ports.Reasoning) *env {
	t.Helper()
	return newEnvFx(t, r, "../../../../fixtures/corrected")
}

func newEnvFx(t *testing.T, r ports.Reasoning, fxDir string) *env {
	t.Helper()
	return newEnvWith(t, r, fxDir, nil, nil)
}

// newEnvWith lets a test inject an agent model and adjust the policy (budgets, autonomy ceiling).
func newEnvWith(t *testing.T, r ports.Reasoning, fxDir string, model ports.AgentModel, tweak func(*app.Policy)) *env {
	t.Helper()
	adapter := os.Getenv("REASONING_ADAPTER")
	if adapter == "" {
		adapter = "rules"
		t.Setenv("REASONING_ADAPTER", adapter)
	}
	slo, err := config.LoadSLO("../../config/slo.yaml")
	if err != nil {
		t.Fatal(err)
	}
	agent, err := config.LoadAgent("../../config/agent.yaml")
	if err != nil {
		t.Fatal(err)
	}
	rules, _ := slo.ExclusionRules()
	pol := app.Policy{Services: map[string]domain.ServiceSLO{}, Rules: rules, Tiers: slo.Tiers(), Safety: slo.SafetyPolicy(), Recovery: agent.RecoveryPolicy(), MaxAutonomy: agent.MaxAutonomy(), Budgets: agent.AgentBudgets(),
		LadderAssume: slo.LadderAssumption(), RecurrenceWindow: slo.RecurrenceWindow(), ApprovalTimeout: agent.ApprovalTimeout(), ConfidenceProb: agent.Learning.ConfidenceProbability, DefaultAutonomy: domain.Autonomy(agent.Autonomy.Default)}
	for n := range slo.Services {
		pol.Services[n], _ = slo.Service(n)
	}
	pol.Counters, _ = slo.CounterSLO("payments-api")
	pol.Verification = slo.VerificationPolicy()
	if tweak != nil {
		tweak(&pol)
	}
	clk := &fakeClock{t: time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)}
	store := storetest.New(t, storeKind, clk)
	m := telemetry.NewMetrics("api-t")
	src := fixture.NewSource(fxDir)
	var sm ports.Remediation = sim.New(src)
	if wrapRemediation != nil {
		sm = wrapRemediation(sm.(*sim.Sim))
	}
	var rstat func() app.ReasoningStatus
	if r == nil {
		ra, err := bootstrap.NewReasoning(config.Env{ConfigDir: "../../config", FixturesDir: fxDir}, adapter, src, slo.SafetyPolicy())
		if err != nil {
			t.Fatal(err)
		}
		r, rstat = ra, bootstrap.ReasoningStatus(ra)
	}
	deps := app.Deps{ReasoningStatus: rstat, Instrument: telemetry.NewInstr(m), Store: store, Scenarios: src, Reasoning: r, Remediation: sm, Clock: clk, Policy: pol, InstanceID: "api-t", AgentModel: model, Notifier: testNotifier}
	if err := bootstrap.WithFaultScenario(&deps, config.Env{ConfigDir: "../../config", FixturesDir: fxDir}, src, slo.SafetyPolicy()); err != nil {
		t.Fatal(err)
	}
	if tweakDeps != nil {
		s0, _ := sm.(*sim.Sim)
		tweakDeps(&deps, s0)
	}
	svc, err := app.New(deps)
	if err != nil {
		t.Fatal(err)
	}
	h := httpapi.NewRouter(httpapi.Options{Service: svc, SLO: slo, Metrics: m, Instance: "api-t", CORSOrigins: []string{"http://localhost:3000"}})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	realSim, _ := sm.(*sim.Sim)
	if w, ok := sm.(interface{ Real() *sim.Sim }); ok {
		realSim = w.Real()
	}
	return &env{t: t, srv: srv, svc: svc, sim: realSim, store: store, clock: clk}
}

type resp struct {
	Code int
	M    map[string]any
	Raw  []byte
	H    http.Header
}

func (e *env) do(method, path, role, key string, body any) resp {
	e.t.Helper()
	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		rd = strings.NewReader(b)
	default:
		j, _ := json.Marshal(b)
		rd = bytes.NewReader(j)
	}
	req, _ := http.NewRequest(method, e.srv.URL+path, rd)
	req.Header.Set("X-Actor", role+"-user")
	req.Header.Set("X-Role", role)
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(res.Body)
	r := resp{Code: res.StatusCode, Raw: raw, H: res.Header}
	_ = json.Unmarshal(raw, &r.M)
	return r
}

func (e *env) key() string { e.seq++; return fmt.Sprintf("k-%d", e.seq) }

func (e *env) expect(r resp, code int, errCode string) resp {
	e.t.Helper()
	if r.Code != code || (errCode != "" && r.M["error"] != errCode) {
		e.t.Fatalf("want %d %s, got %d %s", code, errCode, r.Code, r.Raw)
	}
	return r
}

func (e *env) attributed(scenario string) string {
	e.t.Helper()
	r := e.expect(e.do("POST", "/scenarios/"+scenario+"/run", "operator", e.key(), nil), 201, "")
	id := r.M["id"].(string)
	if r.M["status"] != "DETECTED" {
		e.t.Fatalf("status %v", r.M["status"])
	}
	if n, err := e.svc.ProcessOutbox(context.Background(), 10); err != nil || n != 1 {
		e.t.Fatalf("outbox n=%d err=%v", n, err)
	}
	return id
}

func rollback(inc map[string]any) (planID, actID string) {
	plans := inc["plans"].([]any)
	p := plans[len(plans)-1].(map[string]any)
	for _, a := range p["actions"].([]any) {
		if a.(map[string]any)["kind"] == "roll_back" {
			return p["id"].(string), a.(map[string]any)["id"].(string)
		}
	}
	return p["id"].(string), ""
}

func TestFullLifecycleScenarioD(t *testing.T) { runLifecycle(t, "D") }
func TestFullLifecycleScenarioA(t *testing.T) { runLifecycle(t, "A") }

func runLifecycle(t *testing.T, sc string) {
	e := newEnv(t, nil)
	id := e.attributed(sc)
	inc := e.expect(e.do("GET", "/incidents/"+id, "viewer", "", nil), 200, "")
	if inc.M["status"] != "ATTRIBUTED" || inc.M["severity"] != "SEV-1" {
		t.Fatalf("got %v %v", inc.M["status"], inc.M["severity"])
	}
	pl := e.expect(e.do("POST", "/incidents/"+id+"/plans", "operator", e.key(), nil), 201, "")
	if pl.M["status"] != "AWAITING_APPROVAL" {
		t.Fatalf("status %v", pl.M["status"])
	}
	planID, actID := rollback(pl.M)
	act := map[string]any{"plan_id": planID, "action_id": actID}
	// no approval -> 409 APPROVAL_MISSING
	r := e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), act), 409, "APPROVAL_MISSING")
	if r.M["current_status"] != "AWAITING_APPROVAL" {
		t.Fatalf("current_status %v", r.M)
	}
	// operator cannot approve
	r = e.expect(e.do("POST", "/incidents/"+id+"/approvals", "operator", e.key(), map[string]any{"plan_id": planID, "action_id": actID, "decision": "approve", "reason": "ok"}), 403, "FORBIDDEN")
	if r.M["required_role"] != "approver" {
		t.Fatal("required_role")
	}
	e.expect(e.do("POST", "/incidents/"+id+"/approvals", "approver", e.key(), map[string]any{"plan_id": planID, "action_id": actID, "decision": "approve", "reason": "ok"}), 200, "")
	key := e.key()
	ok := e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", key, act), 200, "")
	if ok.M["status"] != "VERIFYING" || ok.M["replayed"] != nil {
		t.Fatalf("exec: %s", ok.Raw)
	}
	// replay: same key + body -> 200 replayed, applied once
	rp := e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", key, act), 200, "")
	if rp.M["replayed"] != true || e.sim.Applied() != 1 {
		t.Fatalf("replayed=%v applied=%d", rp.M["replayed"], e.sim.Applied())
	}
	// same key, different body -> 422
	other := map[string]any{"plan_id": planID, "action_id": planID + "-A1"}
	e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", key, other), 422, "IDEMPOTENCY_MISMATCH")
	// replay recorded in history
	h := e.do("GET", "/history/"+id, "viewer", "", nil)
	if !bytes.Contains(h.Raw, []byte(domain.EvActionReplayed)) || !bytes.Contains(h.Raw, []byte(domain.EvActionExecuted)) {
		t.Fatalf("history: %s", h.Raw)
	}
	// close without verification -> 409 VERIFICATION_MISSING, refusal recorded
	e.expect(e.do("POST", "/incidents/"+id+"/closure", "operator", e.key(), map[string]any{"summary": "done"}), 409, "VERIFICATION_MISSING")
	if h = e.do("GET", "/history/"+id, "viewer", "", nil); !bytes.Contains(h.Raw, []byte(`"guard":"verification"`)) {
		t.Fatalf("refusal not recorded: %s", h.Raw)
	}
	// verification then closure
	e.expect(e.do("POST", "/incidents/"+id+"/verification", "operator", e.key(), map[string]any{"cause_removed": true, "symptom_resolved": true, "notes": "ok"}), 200, "")
	done := e.expect(e.do("POST", "/incidents/"+id+"/closure", "operator", e.key(), map[string]any{"summary": "rolled back"}), 200, "")
	if done.M["status"] != "RESOLVED" {
		t.Fatal(done.M["status"])
	}
}

func TestVerificationFailureReplansWithoutLoop(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		id := e.attributed("D")
		pl := e.do("POST", "/incidents/"+id+"/plans", "operator", e.key(), nil)
		planID, actID := rollback(pl.M)
		e.expect(e.do("POST", "/incidents/"+id+"/approvals", "approver", e.key(), map[string]any{"plan_id": planID, "action_id": actID, "decision": "approve", "reason": "ok"}), 200, "")
		e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), map[string]any{"plan_id": planID, "action_id": actID}), 200, "")
		v := e.expect(e.do("POST", "/incidents/"+id+"/verification", "operator", e.key(), map[string]any{"cause_removed": false}), 200, "")
		if v.M["status"] != "PLANNING" {
			t.Fatalf("status %v", v.M["status"])
		}
		p2 := e.expect(e.do("POST", "/incidents/"+id+"/plans", "operator", e.key(), nil), 201, "")
		plans := p2.M["plans"].([]any)
		for _, a := range plans[1].(map[string]any)["actions"].([]any) {
			if a.(map[string]any)["kind"] == "roll_back" {
				t.Fatal("already-tried rung re-planned")
			}
		}
	})
}

func TestStubReasoningNeedsReviewThenCorrection(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, noCause{})
		id := e.attributed("A")
		inc := e.do("GET", "/incidents/"+id, "viewer", "", nil)
		if inc.M["status"] != "NEEDS_REVIEW" {
			t.Fatalf("status %v", inc.M["status"])
		}
		e.expect(e.do("POST", "/incidents/"+id+"/plans", "operator", e.key(), nil), 409, "INVALID_TRANSITION")
		e.expect(e.do("POST", "/incidents/"+id+"/attribution", "operator", e.key(), map[string]any{"decision": "confirm", "reason": "x"}), 409, "INVALID_TRANSITION")
		r := e.expect(e.do("POST", "/incidents/"+id+"/attribution", "operator", e.key(), map[string]any{"decision": "correct", "reason": "operator found it",
			"correction": map[string]any{"object_kind": "DestinationRule", "object_name": "ledger-service", "field": "maxConnections", "confidence": "high"}}), 200, "")
		if r.M["status"] != "ATTRIBUTED" {
			t.Fatalf("status %v", r.M["status"])
		}
		if len(corrList(e.store)) != 1 {
			t.Fatal("correction not stored for R14")
		}
		e.expect(e.do("POST", "/incidents/"+id+"/plans", "operator", e.key(), nil), 201, "")
	})
}

func TestKillSwitchLowersAllToL0(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		for _, s := range []string{"A", "B"} {
			e.expect(e.do("POST", "/scenarios/"+s+"/run", "operator", e.key(), nil), 201, "")
		}
		r := e.expect(e.do("POST", "/control/kill-switch", "operator", e.key(), map[string]any{"engaged": true, "reason": "drill"}), 403, "FORBIDDEN")
		if r.M["required_role"] != "admin" {
			t.Fatal("required_role")
		}
		e.expect(e.do("POST", "/control/kill-switch", "admin", e.key(), map[string]any{"reason": "drill"}), 400, "VALIDATION_FAILED")
		e.expect(e.do("POST", "/control/kill-switch", "admin", e.key(), map[string]any{"engaged": true, "reason": "drill"}), 200, "")
		list := e.do("GET", "/incidents", "viewer", "", nil)
		var incs []map[string]any
		_ = json.Unmarshal(list.Raw, &incs)
		if len(incs) != 2 {
			t.Fatalf("incidents %d", len(incs))
		}
		for _, i := range incs {
			if i["autonomy"] != "L0" {
				t.Fatalf("autonomy %v", i["autonomy"])
			}
		}
		c := e.do("GET", "/control", "viewer", "", nil)
		if c.M["kill_switch"] != true {
			t.Fatal("control")
		}
		// new incidents are born at L0 while engaged
		n := e.expect(e.do("POST", "/scenarios/C/run", "operator", e.key(), nil), 201, "")
		if n.M["autonomy"] != "L0" {
			t.Fatal("new incident not L0")
		}
	})
}

func TestErrorsAndValidationOrder(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		id := e.attributed("A")
		// unknown ids -> 404, never substituted
		e.expect(e.do("GET", "/incidents/INC-999", "viewer", "", nil), 404, "NOT_FOUND")
		e.expect(e.do("POST", "/scenarios/ZZ/run", "operator", e.key(), nil), 404, "NOT_FOUND")
		e.expect(e.do("POST", "/scenarios/..%2f..%2fetc/run", "operator", e.key(), nil), 404, "")
		e.expect(e.do("GET", "/history/INC-999", "viewer", "", nil), 404, "NOT_FOUND")
		e.expect(e.do("POST", "/incidents/INC-999/plans", "operator", e.key(), nil), 404, "NOT_FOUND")
		e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), map[string]any{"plan_id": "PLAN-999", "action_id": "x"}), 404, "NOT_FOUND")
		// fields before id: invalid field + unknown id -> 400
		e.expect(e.do("POST", "/incidents/INC-999/actions", "operator", e.key(), map[string]any{}), 400, "VALIDATION_FAILED")
		e.expect(e.do("POST", "/incidents/INC-999/attribution", "viewer", e.key(), map[string]any{"decision": "bogus"}), 400, "VALIDATION_FAILED")
		// missing idempotency key is a field error
		r := e.expect(e.do("POST", "/incidents/"+id+"/plans", "operator", "", nil), 400, "VALIDATION_FAILED")
		if r.M["fields"] == nil {
			t.Fatal("fields missing")
		}
		// id resolution before role: viewer + unknown id -> 404; viewer + known id -> 403
		e.expect(e.do("POST", "/incidents/INC-999/plans", "viewer", e.key(), nil), 404, "NOT_FOUND")
		r = e.expect(e.do("POST", "/incidents/"+id+"/plans", "viewer", e.key(), nil), 403, "FORBIDDEN")
		if r.M["required_role"] != "operator" {
			t.Fatal("required_role")
		}
		// strict bodies
		e.expect(e.do("POST", "/incidents/"+id+"/attribution", "operator", e.key(), `{"decision":"confirm","reason":"r","extra":1}`), 400, "VALIDATION_FAILED")
		e.expect(e.do("POST", "/incidents/"+id+"/attribution", "operator", e.key(), `{not json`), 400, "VALIDATION_FAILED")
		e.expect(e.do("POST", "/incidents/"+id+"/closure", "operator", e.key(), `{"summary":"`+strings.Repeat("a", 2<<20)+`"}`), 400, "VALIDATION_FAILED")
		// state: closing from ATTRIBUTED w/o verification -> VERIFICATION_MISSING; execute before plan phase -> state error
		e.expect(e.do("POST", "/incidents/"+id+"/closure", "operator", e.key(), map[string]any{"summary": "x"}), 409, "VERIFICATION_MISSING")
		e.expect(e.do("POST", "/incidents/"+id+"/verification", "operator", e.key(), map[string]any{"cause_removed": true, "symptom_resolved": true}), 409, "INVALID_TRANSITION")
		e.expect(e.do("GET", "/incidents?status=BOGUS", "viewer", "", nil), 400, "VALIDATION_FAILED")
		e.expect(e.do("GET", "/observations", "viewer", "", nil), 400, "VALIDATION_FAILED")
		if o := e.expect(e.do("GET", "/observations?scenario=A", "viewer", "", nil), 200, ""); o.M["burn_rate"] == nil {
			t.Fatal("indicator")
		}
	})
}

func TestApprovalTimeoutEscalatesNeverApproves(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		id := e.attributed("A")
		e.expect(e.do("POST", "/incidents/"+id+"/plans", "operator", e.key(), nil), 201, "")
		if n, _ := e.svc.SweepApprovals(context.Background()); n != 0 {
			t.Fatal("swept too early")
		}
		e.clock.Add(11 * time.Minute)
		if n, err := e.svc.SweepApprovals(context.Background()); n != 1 || err != nil {
			t.Fatalf("n=%d err=%v", n, err)
		}
		inc := e.do("GET", "/incidents/"+id, "viewer", "", nil)
		if inc.M["status"] != "ESCALATED" {
			t.Fatalf("status %v", inc.M["status"])
		}
		for _, a := range inc.M["plans"].([]any)[0].(map[string]any)["actions"].([]any) {
			if a.(map[string]any)["state"] == "approved" {
				t.Fatal("auto-approved")
			}
		}
	})
}

func TestConcurrentSameKeyAppliesOnce(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		id := e.attributed("D")
		pl := e.do("POST", "/incidents/"+id+"/plans", "operator", e.key(), nil)
		planID, actID := rollback(pl.M)
		e.expect(e.do("POST", "/incidents/"+id+"/approvals", "approver", e.key(), map[string]any{"plan_id": planID, "action_id": actID, "decision": "approve", "reason": "ok"}), 200, "")
		var wg sync.WaitGroup
		var mu sync.Mutex
		replays, fresh := 0, 0
		for i := 0; i < 20; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				r, err := e.svc.Execute(context.Background(), app.Actor{Name: "op", Role: "operator"}, "same-key", id, app.ActionReq{PlanID: planID, ActionID: actID})
				if err != nil {
					t.Error(err)
					return
				}
				mu.Lock()
				defer mu.Unlock()
				if r.Replayed {
					replays++
				} else {
					fresh++
				}
			}()
		}
		wg.Wait()
		if fresh != 1 || replays != 19 || e.sim.Applied() != 1 {
			t.Fatalf("fresh=%d replays=%d applied=%d", fresh, replays, e.sim.Applied())
		}
	})
}

func TestOpsEndpoints(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		e.attributed("A")
		e.do("GET", "/services", "viewer", "", nil)
		if r := e.expect(e.do("GET", "/healthz", "viewer", "", nil), 200, ""); r.M["instance_id"] != "api-t" {
			t.Fatal("instance")
		}
		r := e.expect(e.do("GET", "/readyz", "viewer", "", nil), 200, "")
		if r.M["dependencies"].(map[string]any)["postgres"] != "up" {
			t.Fatal("readyz")
		}
		e.expect(e.do("GET", "/slo", "viewer", "", nil), 200, "")
		e.expect(e.do("GET", "/revisions?path=ledger", "viewer", "", nil), 200, "")
		m := e.do("GET", "/metrics", "viewer", "", nil)
		for _, name := range []string{"http_server_requests_total", `route="/healthz"`, "http_server_request_duration_seconds", "cha_pipeline_stage_duration_seconds", `cha_burn_rate{incident="INC-001"`, `stage="attribute"`, "cha_llm_breaker_state", "cha_reasoning_degraded", "cha_pipeline_heartbeat_timestamp"} {
			if !bytes.Contains(m.Raw, []byte(name)) {
				t.Errorf("metrics missing %s", name)
			}
		}
		for _, h := range []string{"X-Content-Type-Options", "X-Request-Id", "Content-Security-Policy"} {
			if r.H.Get(h) == "" {
				t.Errorf("missing header %s", h)
			}
		}
		// CORS allowlist
		req, _ := http.NewRequest("OPTIONS", e.srv.URL+"/incidents", nil)
		req.Header.Set("Origin", "http://localhost:3000")
		res, _ := http.DefaultClient.Do(req)
		if res.Header.Get("Access-Control-Allow-Origin") != "http://localhost:3000" {
			t.Error("cors allowed origin")
		}
		req.Header.Set("Origin", "http://evil.example")
		res, _ = http.DefaultClient.Do(req)
		if res.Header.Get("Access-Control-Allow-Origin") != "" {
			t.Error("cors evil origin allowed")
		}
	})
}

func TestAttributionAcrossScenarios(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		want := map[string][2]string{
			"A": {"ledger-service", "maxConnections"}, "B": {"ledger-service-canary", "canary"}, "C": {"gateway-local-ratelimit", "token_bucket"},
			"D": {"payments-to-ledger", "retries"}, "F": {"ledger-service", "maxConnections"}, "G": {"ledger-service", "maxConnections"},
		}
		for sc, w := range want {
			e := newEnv(t, nil)
			id := e.attributed(sc)
			inc := e.do("GET", "/incidents/"+id, "viewer", "", nil)
			a, _ := inc.M["attribution"].(map[string]any)
			wantStatus := "ATTRIBUTED"
			if sc == "G" { // a self-healing controller owns the object: the platform escalates instead of acting
				wantStatus = "ESCALATED"
			}
			if inc.M["status"] != wantStatus || a["object_name"] != w[0] || !strings.Contains(fmt.Sprint(a["field"]), w[1]) || a["reasoning_adapter"] != "rules" || a["status"] != "proposed" {
				t.Errorf("%s: status=%v attribution=%v", sc, inc.M["status"], a)
			}
			if a["injection_flags"] == nil {
				t.Errorf("%s: injection_flags missing", sc)
			}
		}
		e := newEnv(t, nil)
		inc := e.do("GET", "/incidents/"+e.attributed("E"), "viewer", "", nil)
		a := inc.M["attribution"].(map[string]any)
		if inc.M["severity"] != "SEV-2" || inc.M["status"] != "NEEDS_REVIEW" || !strings.Contains(fmt.Sprint(a["narrative"]), "payments-api-") {
			t.Errorf("E: sev=%v status=%v narrative=%v", inc.M["severity"], inc.M["status"], a["narrative"])
		}
	})
}

func approveAndPlan(e *env, id string) (planID, actID string) {
	pl := e.expect(e.do("POST", "/incidents/"+id+"/plans", "operator", e.key(), nil), 201, "")
	planID, actID = rollback(pl.M)
	return planID, actID
}

func (e *env) approve(id, planID, actID string) {
	e.expect(e.do("POST", "/incidents/"+id+"/approvals", "approver", e.key(), map[string]any{"plan_id": planID, "action_id": actID, "decision": "approve", "reason": "ok"}), 200, "")
}

func TestScenarioFHumanHoldProposesUntilApproved(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		id := e.attributed("F")
		pl := e.expect(e.do("POST", "/incidents/"+id+"/plans", "operator", e.key(), nil), 201, "")
		planID, actID := rollback(pl.M)
		var retryID string
		for _, a := range pl.M["plans"].([]any)[0].(map[string]any)["actions"].([]any) {
			if m := a.(map[string]any); m["kind"] == "retry_backoff" && m["requires_approval"] == false {
				retryID = m["id"].(string)
			}
		}
		act := map[string]any{"plan_id": planID, "action_id": actID}
		// approval-gated action, no approval: APPROVAL_MISSING naming the human, age and remedy
		r := e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), act), 409, "APPROVAL_MISSING")
		if d := fmt.Sprint(r.M["detail"]); !strings.Contains(d, "tanvir") || !strings.Contains(d, "22 minutes") || !strings.Contains(d, "approver role") || r.M["human"] == nil || r.M["changed_at"] == nil {
			t.Fatalf("body %s", r.Raw)
		}
		// an action that would have auto-run is held only by recency/emergency: RECENT_HUMAN_CHANGE
		if retryID == "" {
			t.Fatal("no auto-runnable action in plan")
		}
		{
			r = e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), map[string]any{"plan_id": planID, "action_id": retryID}), 409, "RECENT_HUMAN_CHANGE")
			if r.M["human"] == nil || !strings.Contains(fmt.Sprint(r.M["detail"]), "approver role") {
				t.Fatalf("body %s", r.Raw)
			}
		}
		if got := e.do("GET", "/incidents/"+id, "viewer", "", nil); got.M["status"] != "AWAITING_APPROVAL" || e.sim.Applied() != 0 {
			t.Fatalf("propose-only violated: %v applied=%d", got.M["status"], e.sim.Applied())
		}
		if h := e.do("GET", "/history/"+id, "viewer", "", nil); !bytes.Contains(h.Raw, []byte(domain.EvActionRefused)) {
			t.Fatal("refusal not recorded")
		}
		// an agent can never self-approve
		req, _ := http.NewRequest("POST", e.srv.URL+"/incidents/"+id+"/approvals", strings.NewReader(fmt.Sprintf(`{"plan_id":%q,"action_id":%q,"decision":"approve","reason":"x"}`, planID, actID)))
		req.Header.Set("X-Actor", "auto-agent")
		req.Header.Set("X-Role", "approver")
		req.Header.Set("Idempotency-Key", e.key())
		if res, _ := http.DefaultClient.Do(req); res.StatusCode != 403 {
			t.Fatalf("agent approval status %d", res.StatusCode)
		}
		// named human approval of the exact action: executes, override recorded
		e.approve(id, planID, actID)
		ok := e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), act), 200, "")
		if ok.M["status"] != "VERIFYING" || e.sim.Applied() != 1 {
			t.Fatalf("status %v applied %d", ok.M["status"], e.sim.Applied())
		}
		h := e.do("GET", "/history/"+id, "viewer", "", nil)
		for _, w := range []string{"guard_overridden", "tanvir", `"age_minutes":22`} {
			if !bytes.Contains(h.Raw, []byte(w)) {
				t.Fatalf("history missing %s: %s", w, h.Raw)
			}
		}
	})
}

func TestScenarioGSelfHealOwnedPathRefusesRollBack(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		id := e.attributed("G")
		planID, actID := approveAndPlan(e, id)
		e.approve(id, planID, actID)
		r := e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), map[string]any{"plan_id": planID, "action_id": actID}), 409, "INVALID_TRANSITION")
		if r.M["guard"] != domain.GuardSelfHeal {
			t.Fatalf("guard %v", r.M["guard"])
		}
		if got := e.do("GET", "/incidents/"+id, "viewer", "", nil); got.M["status"] != "ESCALATED" || e.sim.Applied() != 0 {
			t.Fatalf("status %v applied %d", got.M["status"], e.sim.Applied())
		}
	})
}

func TestScenarioHFailedRemediationEscalates(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		id := e.attributed("H") // rules abstain; the operator supplies the cause
		e.expect(e.do("POST", "/incidents/"+id+"/attribution", "operator", e.key(), map[string]any{"decision": "correct", "reason": "pool cap commit",
			"correction": map[string]any{"object_kind": "DestinationRule", "object_name": "ledger-service", "field": "trafficPolicy.connectionPool.tcp.maxConnections", "confidence": "medium"}}), 200, "")
		planID, actID := approveAndPlan(e, id)
		e.approve(id, planID, actID)
		act := map[string]any{"plan_id": planID, "action_id": actID}
		r := e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), act), 200, "")
		if r.M["status"] != "ESCALATED" {
			t.Fatalf("status %v", r.M["status"])
		}
		for _, a := range r.M["plans"].([]any)[0].(map[string]any)["actions"].([]any) {
			if m := a.(map[string]any); m["kind"] == "roll_back" && m["state"] != "compensated" {
				t.Fatalf("state %v", m["state"])
			}
		}
		e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), act), 409, "INVALID_TRANSITION") // no loop
	})
}

func TestDeclineMovesAttributedToNeedsReview(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		id := e.attributed("D")
		r := e.expect(e.do("POST", "/incidents/"+id+"/attribution", "operator", e.key(), map[string]any{"decision": "decline", "reason": "wrong object"}), 200, "")
		if r.M["status"] != "NEEDS_REVIEW" || r.M["attribution"].(map[string]any)["status"] != "declined" {
			t.Fatalf("%s", r.Raw)
		}
	})
}

func corrList(st ports.Store) []ports.Correction {
	c, _ := st.Corrections(context.Background())
	return c
}

func TestScenarioGFlapIndicatorAndContentionEvidence(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		id := e.attributed("G")
		inc := e.do("GET", "/incidents/"+id, "viewer", "", nil)
		ind := inc.M["indicator"].(map[string]any)
		f, ok := ind["flap"].(map[string]any)
		if !ok {
			t.Fatalf("indicator.flap missing: %v", ind)
		}
		if f["backoff_growing"] != true || len(f["revert_intervals_s"].([]any)) < 2 || f["low"].(float64) >= f["high"].(float64) || f["low"].(float64) < 0.006 || f["low"].(float64) > 0.008 {
			t.Fatalf("flap %v", f)
		}
		if !strings.Contains(fmt.Sprint(inc.M["summary"]), "flaps") {
			t.Fatalf("summary %v", inc.M["summary"])
		}
		a := inc.M["attribution"].(map[string]any)
		var cited bool
		for _, ev := range a["evidence"].([]any) {
			sum := fmt.Sprint(ev.(map[string]any)["summary"])
			if strings.Contains(sum, "two controllers contend") && strings.Contains(sum, "argocd") && strings.Contains(sum, "out-of-band") {
				cited = true
			}
		}
		if !cited || !strings.Contains(fmt.Sprint(a["narrative"]), "escalates") || inc.M["status"] != "ESCALATED" {
			t.Fatalf("contention evidence missing: %v", a)
		}
	})
}
