package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/fixture"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/memstore"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoningstub"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/remediation/sim"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/app"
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

// goodReasoning proposes the latest change in the window with real evidence ids.
type goodReasoning struct{}

func (goodReasoning) Attribute(_ context.Context, in ports.AttributionRequest) (domain.Attribution, error) {
	if len(in.Changes) == 0 {
		return domain.Attribution{Confidence: "insufficient_evidence", ReasoningAdapter: "rules"}, nil
	}
	c := in.Changes[0]
	for _, x := range in.Changes {
		if x.At.After(c.At) {
			c = x
		}
	}
	return domain.Attribution{ObjectKind: c.ObjectKind, ObjectName: c.ObjectName, Field: c.Field, PreviousValue: c.PreviousValue, CurrentValue: c.CurrentValue,
		ChangeEvent: c.ID, ChangeSource: "git", Author: c.Author, ChangedAt: c.At, Confidence: "high", ReasoningAdapter: "rules",
		Evidence: []domain.Evidence{{ID: c.ID, Kind: "change", Ref: c.ID, Summary: "latest change", Label: domain.LabelMeasured}}}, nil
}

type env struct {
	t     *testing.T
	srv   *httptest.Server
	svc   *app.Service
	sim   *sim.Sim
	store *memstore.Store
	clock *fakeClock
	seq   int
}

func newEnv(t *testing.T, r ports.Reasoning) *env {
	t.Helper()
	slo, err := config.LoadSLO("../../config/slo.yaml")
	if err != nil {
		t.Fatal(err)
	}
	agent, err := config.LoadAgent("../../config/agent.yaml")
	if err != nil {
		t.Fatal(err)
	}
	rules, _ := slo.ExclusionRules()
	pol := app.Policy{Services: map[string]domain.ServiceSLO{}, Rules: rules, Tiers: slo.Tiers(), Safety: slo.SafetyPolicy(), Recovery: agent.RecoveryPolicy(),
		ApprovalTimeout: agent.ApprovalTimeout(), DefaultAutonomy: domain.Autonomy(agent.Autonomy.Default)}
	for n := range slo.Services {
		pol.Services[n], _ = slo.Service(n)
	}
	clk := &fakeClock{t: time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)}
	store := memstore.New(clk)
	src := fixture.NewSource("../../../../fixtures/corrected")
	sm := sim.New(src)
	m := telemetry.NewMetrics("api-t")
	svc, err := app.New(app.Deps{Instrument: telemetry.NewInstr(m), Store: store, Scenarios: src, Reasoning: r, Remediation: sm, Clock: clk, Policy: pol, InstanceID: "api-t"})
	if err != nil {
		t.Fatal(err)
	}
	h := httpapi.NewRouter(httpapi.Options{Service: svc, SLO: slo, Metrics: m, Instance: "api-t", CORSOrigins: []string{"http://localhost:3000"}})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &env{t: t, srv: srv, svc: svc, sim: sm, store: store, clock: clk}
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
	defer res.Body.Close()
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

func TestScenarioAFullLifecycle(t *testing.T) {
	e := newEnv(t, goodReasoning{})
	id := e.attributed("A")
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
	e := newEnv(t, goodReasoning{})
	id := e.attributed("A")
	pl := e.do("POST", "/incidents/"+id+"/plans", "operator", e.key(), nil)
	planID, actID := rollback(pl.M)
	e.expect(e.do("POST", "/incidents/"+id+"/approvals", "approver", e.key(), map[string]any{"plan_id": planID, "action_id": actID, "decision": "approve", "reason": "ok"}), 200, "")
	e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), map[string]any{"plan_id": planID, "action_id": actID}), 200, "")
	v := e.expect(e.do("POST", "/incidents/"+id+"/verification", "operator", e.key(), map[string]any{"cause_removed": true, "symptom_resolved": false}), 200, "")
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
}

func TestScenarioHFailedRemediationEscalates(t *testing.T) {
	e := newEnv(t, goodReasoning{})
	id := e.attributed("H")
	pl := e.do("POST", "/incidents/"+id+"/plans", "operator", e.key(), nil)
	planID, actID := rollback(pl.M)
	e.expect(e.do("POST", "/incidents/"+id+"/approvals", "approver", e.key(), map[string]any{"plan_id": planID, "action_id": actID, "decision": "approve", "reason": "ok"}), 200, "")
	r := e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), map[string]any{"plan_id": planID, "action_id": actID}), 200, "")
	if r.M["status"] != "ESCALATED" {
		t.Fatalf("status %v", r.M["status"])
	}
	for _, a := range r.M["plans"].([]any)[0].(map[string]any)["actions"].([]any) {
		m := a.(map[string]any)
		if m["kind"] == "roll_back" && m["state"] != "compensated" {
			t.Fatalf("state %v", m["state"])
		}
	}
	// no loop: executing again is refused
	e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), map[string]any{"plan_id": planID, "action_id": actID}), 409, "INVALID_TRANSITION")
}

func TestStubReasoningNeedsReviewThenCorrection(t *testing.T) {
	e := newEnv(t, reasoningstub.Stub{})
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
	if len(e.store.Corrections()) != 1 {
		t.Fatal("correction not stored for R14")
	}
	e.expect(e.do("POST", "/incidents/"+id+"/plans", "operator", e.key(), nil), 201, "")
}

func TestKillSwitchLowersAllToL0(t *testing.T) {
	e := newEnv(t, goodReasoning{})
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
}

func TestErrorsAndValidationOrder(t *testing.T) {
	e := newEnv(t, goodReasoning{})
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
}

func TestSelfHealRefusalRecordedAndEscalates(t *testing.T) {
	e := newEnv(t, goodReasoning{})
	id := e.attributed("G")
	pl := e.do("POST", "/incidents/"+id+"/plans", "operator", e.key(), nil)
	planID := pl.M["plans"].([]any)[0].(map[string]any)["id"].(string)
	var circuit string
	for _, a := range pl.M["plans"].([]any)[0].(map[string]any)["actions"].([]any) {
		if a.(map[string]any)["kind"] == "circuit_break" {
			circuit = a.(map[string]any)["id"].(string)
		}
	}
	e.expect(e.do("POST", "/incidents/"+id+"/approvals", "approver", e.key(), map[string]any{"plan_id": planID, "action_id": circuit, "decision": "approve", "reason": "ok"}), 200, "")
	r := e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), map[string]any{"plan_id": planID, "action_id": circuit}), 409, "INVALID_TRANSITION")
	if r.M["guard"] != domain.GuardSelfHeal {
		t.Fatalf("guard %v", r.M["guard"])
	}
	got := e.do("GET", "/incidents/"+id, "viewer", "", nil)
	if got.M["status"] != "ESCALATED" {
		t.Fatalf("status %v", got.M["status"])
	}
	if h := e.do("GET", "/history/"+id, "viewer", "", nil); !bytes.Contains(h.Raw, []byte(domain.EvActionRefused)) {
		t.Fatal("refusal not in history")
	}
}

func TestApprovalTimeoutEscalatesNeverApproves(t *testing.T) {
	e := newEnv(t, goodReasoning{})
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
}

func TestConcurrentSameKeyAppliesOnce(t *testing.T) {
	e := newEnv(t, goodReasoning{})
	id := e.attributed("A")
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
}

func TestOpsEndpoints(t *testing.T) {
	e := newEnv(t, goodReasoning{})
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
}
