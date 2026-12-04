// Package chaos kills the worker, Collector and LLM mid-incident and checks that no action is
// lost or duplicated (Statement section 19). Needs Postgres: set TEST_DATABASE_URL (migrated).
package chaos_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/bootstrap"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/config"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/httpapi"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/worker"
)

type api struct {
	rt  *bootstrap.Runtime
	srv *httptest.Server
}

type stack struct {
	t         *testing.T
	url       string
	pool      *pgxpool.Pool
	apis      []*api
	collector *httptest.Server
	colAddr   string
	llmMode   atomic.Value // "hang" | "500"
	llmHits   atomic.Int64
	seq       atomic.Int64
	workers   int
	cancelW   context.CancelFunc
	doneW     chan struct{}
}

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func newStack(t *testing.T, adapter string) *stack {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	s := &stack{t: t, url: url}
	s.llmMode.Store("hang")
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	s.pool = pool
	// fake LLM: hangs or answers 500, never a usable completion
	llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.llmHits.Add(1)
		if s.llmMode.Load() == "hang" {
			select {
			case <-r.Context().Done():
			case <-time.After(10 * time.Second):
			}
			return
		}
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	t.Cleanup(llm.Close)
	s.startCollector("127.0.0.1:0")
	t.Cleanup(func() { s.stopCollector() })

	t.Setenv("REASONING_ADAPTER", adapter)
	t.Setenv("LLM_PROVIDERS", "fakellm")
	t.Setenv("LLM_FAKELLM_BASE_URL", llm.URL)
	t.Setenv("LLM_FAKELLM_MODEL", "m")
	t.Setenv("LLM_FAKELLM_API_KEY", "k")
	t.Setenv("LLM_TIMEOUT", "400ms")
	for i := 1; i <= 2; i++ {
		s.apis = append(s.apis, s.newAPI(fmt.Sprintf("chaos-api-%d", i)))
	}
	return s
}

func (s *stack) env(instance string) config.Env {
	return config.Env{Store: "postgres", ExecutionMode: "outbox", DatabaseURL: s.url, ConfigDir: "../../config", FixturesDir: "../../../../fixtures/corrected",
		InstanceID: instance, TelemetryAdapter: "fixture", OTLPEndpoint: "http://" + s.colAddr}
}

func (s *stack) newAPI(instance string) *api {
	rt, err := bootstrap.Build(context.Background(), s.env(instance), "api", quiet())
	if err != nil {
		s.t.Fatal(err)
	}
	srv := httptest.NewServer(httpapi.NewRouter(httpapi.Options{Service: rt.Svc, SLO: rt.SLO, Metrics: rt.Metrics, Instance: instance, CollectorURL: rt.Env.OTLPEndpoint, Log: quiet()}))
	s.t.Cleanup(func() { srv.Close(); rt.Close() })
	return &api{rt: rt, srv: srv}
}

func (s *stack) startCollector(addr string) {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		s.t.Fatal(err)
	}
	c := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }))
	c.Listener = l
	c.Start()
	s.collector, s.colAddr = c, l.Addr().String()
}

func (s *stack) stopCollector() {
	if s.collector != nil {
		s.collector.Close()
		s.collector = nil
	}
}

func (s *stack) startWorker() {
	s.workers++
	rt, err := bootstrap.Build(context.Background(), s.env(fmt.Sprintf("chaos-worker-%d", s.workers)), "worker", quiet())
	if err != nil {
		s.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	w := &worker.Worker{Svc: rt.Svc, Store: rt.Store, Instance: rt.Env.InstanceID, Metrics: rt.Metrics, Log: quiet(),
		Tick: 100 * time.Millisecond, LeaseTTL: time.Second, Probe: rt.TelemetryProbe}
	go func() { defer close(done); w.Run(ctx) }()
	s.cancelW, s.doneW = cancel, done
	s.t.Cleanup(func() { s.killWorker(); rt.Close() })
}

func (s *stack) killWorker() {
	if s.cancelW != nil {
		s.cancelW()
		<-s.doneW
		s.cancelW = nil
	}
}

type resp struct {
	Code int
	M    map[string]any
	Raw  []byte
}

func (s *stack) do(a *api, method, path, role, key string, body any) resp {
	s.t.Helper()
	var rd io.Reader
	if body != nil {
		j, _ := json.Marshal(body)
		rd = bytes.NewReader(j)
	}
	req, _ := http.NewRequest(method, a.srv.URL+path, rd)
	req.Header.Set("X-Actor", role+"-user")
	req.Header.Set("X-Role", role)
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Error(err)
		return resp{}
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(res.Body)
	r := resp{Code: res.StatusCode, Raw: raw}
	_ = json.Unmarshal(raw, &r.M)
	return r
}

func (s *stack) key() string { return fmt.Sprintf("chaos-%d-%d", time.Now().UnixNano(), s.seq.Add(1)) }

func (s *stack) must(r resp, code int) resp {
	s.t.Helper()
	if r.Code != code {
		s.t.Fatalf("want %d got %d: %s", code, r.Code, r.Raw)
	}
	return r
}

func (s *stack) waitStatus(a *api, id, want string, d time.Duration) map[string]any {
	s.t.Helper()
	deadline := time.Now().Add(d)
	var m map[string]any
	for time.Now().Before(deadline) {
		m = s.do(a, "GET", "/incidents/"+id, "viewer", "", nil).M
		if m["status"] == want {
			return m
		}
		time.Sleep(100 * time.Millisecond)
	}
	s.t.Fatalf("incident %s never reached %s (last %v)", id, want, m["status"])
	return nil
}

func (s *stack) waitReady(a *api, want string, d time.Duration) {
	s.t.Helper()
	deadline := time.Now().Add(d)
	var last string
	for time.Now().Before(deadline) {
		last = fmt.Sprint(s.do(a, "GET", "/readyz", "viewer", "", nil).M["status"])
		if last == want {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
	s.t.Fatalf("readyz never %s (last %s)", want, last)
}

type outcome struct {
	id, status, severity, attrObject, attrField string
	execs, outboxDelivered, outboxTotal         int
	events                                      []string
}

func (s *stack) count(q string, args ...any) int {
	var n int
	if err := s.pool.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		s.t.Fatal(err)
	}
	return n
}

func (s *stack) summarize(id string, inc map[string]any) outcome {
	s.t.Helper()
	o := outcome{id: id, status: fmt.Sprint(inc["status"]), severity: fmt.Sprint(inc["severity"])}
	if at, ok := inc["attribution"].(map[string]any); ok {
		o.attrObject, o.attrField = fmt.Sprint(at["object_name"]), fmt.Sprint(at["field"])
	}
	o.execs = s.count(`SELECT count(*) FROM action_executions WHERE incident_id=$1`, id)
	o.outboxTotal = s.count(`SELECT count(*) FROM outbox WHERE aggregate=$1`, id)
	o.outboxDelivered = s.count(`SELECT count(*) FROM outbox WHERE aggregate=$1 AND published_at IS NOT NULL`, id)
	var hist []map[string]any
	_ = json.Unmarshal(s.do(s.apis[0], "GET", "/history/"+id, "viewer", "", nil).Raw, &hist)
	seen := map[string]bool{}
	for _, h := range hist {
		hid := fmt.Sprint(h["id"])
		if seen[hid] {
			s.t.Errorf("duplicate history event id %s", hid)
		}
		seen[hid] = true
		o.events = append(o.events, fmt.Sprint(h["type"]))
	}
	return o
}

func countOf(ev []string, typ string) int {
	n := 0
	for _, e := range ev {
		if e == typ {
			n++
		}
	}
	return n
}

// lastRollback returns the plan and roll_back action ids of the newest plan.
func lastRollback(inc map[string]any) (string, string) {
	plans := inc["plans"].([]any)
	p := plans[len(plans)-1].(map[string]any)
	for _, a := range p["actions"].([]any) {
		if a.(map[string]any)["kind"] == "roll_back" {
			return p["id"].(string), a.(map[string]any)["id"].(string)
		}
	}
	return p["id"].(string), ""
}

// lifecycle runs scenario A to RESOLVED. hook(phase) is called at the chaos injection points.
func (s *stack) lifecycle(hook func(phase string)) outcome {
	t := s.t
	a1, a2 := s.apis[0], s.apis[1]
	hook("before-run")
	r := s.must(s.do(a1, "POST", "/scenarios/A/run", "operator", s.key(), nil), 201)
	id := r.M["id"].(string)
	hook("after-run")
	s.waitStatus(a2, id, "ATTRIBUTED", 30*time.Second)
	pl := s.must(s.do(a2, "POST", "/incidents/"+id+"/plans", "operator", s.key(), nil), 201)
	planID, actID := lastRollback(pl.M)
	act := map[string]any{"plan_id": planID, "action_id": actID}
	s.must(s.do(a1, "POST", "/incidents/"+id+"/approvals", "approver", s.key(), map[string]any{"plan_id": planID, "action_id": actID, "decision": "approve", "reason": "chaos"}), 200)
	hook("after-approve")
	key := s.key()
	var wg sync.WaitGroup
	var replays, firsts, other atomic.Int64
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			res := s.do(s.apis[i%2], "POST", "/incidents/"+id+"/actions", "operator", key, act)
			switch {
			case res.Code == 200 && res.M["replayed"] == true:
				replays.Add(1)
			case res.Code == 202:
				firsts.Add(1)
			default:
				other.Add(1)
				t.Logf("parallel execute %d -> %d %s", i, res.Code, res.Raw)
			}
		}(i)
	}
	wg.Wait()
	if firsts.Load() != 1 || replays.Load() != 19 || other.Load() != 0 {
		t.Errorf("parallel execute: first=%d replays=%d other=%d (want 1/19/0)", firsts.Load(), replays.Load(), other.Load())
	}
	hook("after-execute")                             // 202 queued: a hook may kill the worker between enqueue and execute
	s.waitStatus(a1, id, "VERIFYING", 90*time.Second) // the (restarted) worker executes it exactly once
	s.must(s.do(a1, "POST", "/incidents/"+id+"/verification", "operator", s.key(), map[string]any{"cause_removed": true, "symptom_resolved": true, "notes": "ok"}), 200)
	s.must(s.do(a2, "POST", "/incidents/"+id+"/closure", "operator", s.key(), map[string]any{"summary": "rolled back"}), 200)
	inc := s.waitStatus(a1, id, "RESOLVED", 10*time.Second)
	// the worker must have drained the outbox (restarted worker picks up leftovers)
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) && s.count(`SELECT count(*) FROM outbox WHERE aggregate=$1 AND published_at IS NULL`, id) > 0 {
		time.Sleep(200 * time.Millisecond)
	}
	return s.summarize(id, inc)
}

func TestChaosWorkerCollectorLLMKilledMidIncident(t *testing.T) {
	// Baseline: no chaos, rules reasoning, healthy collector, worker alive throughout.
	base := newStack(t, "rules")
	base.startWorker()
	want := base.lifecycle(func(string) {})
	if want.status != "RESOLVED" || want.execs != 1 || want.outboxTotal == 0 || want.outboxDelivered != want.outboxTotal {
		t.Fatalf("baseline unhealthy: %+v", want)
	}
	base.killWorker()

	// Chaos run: LLM adapter whose provider hangs then 500s; fallback chain replay -> rules.
	s := newStack(t, "llm")
	a1 := s.apis[0]
	s.waitReady(a1, "ready", 10*time.Second)
	// the worker is dead and the collector is down before the incident is even attributed
	s.stopCollector()
	got := s.lifecycle(func(phase string) {
		switch phase {
		case "before-run":
			s.waitReady(a1, "degraded", 15*time.Second) // collector down, worker dead
		case "after-run":
			// attribution outbox is pending while the worker is dead; restart it with the LLM hanging
			if s.count(`SELECT count(*) FROM outbox WHERE published_at IS NULL`) == 0 {
				t.Error("expected undelivered outbox while worker is dead")
			}
			s.startWorker()
		case "after-approve":
			// mid-incident: kill the worker, LLM flips to 500, collector comes back, then the worker restarts
			s.killWorker()
			s.llmMode.Store("500")
			s.startCollector(s.colAddr)
			s.waitReady(a1, "ready", 20*time.Second) // readyz recovers
			s.startWorker()
		case "after-execute":
			s.killWorker() // die again right after the action; verification/closure must not depend on it
			s.startWorker()
		}
	})
	if s.llmHits.Load() == 0 {
		t.Error("fake LLM was never contacted: fallback path not exercised")
	}
	if got.status != want.status || got.severity != want.severity {
		t.Errorf("final state differs: chaos %s/%s vs baseline %s/%s", got.status, got.severity, want.status, want.severity)
	}
	if got.attrObject != want.attrObject || got.attrField != want.attrField {
		t.Errorf("attribution changed: chaos %s.%s vs baseline %s.%s", got.attrObject, got.attrField, want.attrObject, want.attrField)
	}
	if got.execs != 1 {
		t.Errorf("action_executions = %d, want exactly 1", got.execs)
	}
	if got.outboxDelivered != got.outboxTotal {
		t.Errorf("outbox delivered %d of %d (lost message)", got.outboxDelivered, got.outboxTotal)
	}
	if n := countOf(got.events, "action_executed"); n != 1 {
		t.Errorf("action_executed history events = %d, want 1 (%v)", n, got.events)
	}
	if n := countOf(got.events, "approval_granted"); n != 1 {
		t.Errorf("approval_granted events = %d, want 1 (approval lost or duplicated)", n)
	}
	if countOf(got.events, "reasoning_fallback") == 0 {
		t.Errorf("no reasoning_fallback event: LLM outage did not fall back (%v)", got.events)
	}
	for _, typ := range []string{"incident_detected", "cause_attributed", "plan_proposed"} {
		if n := countOf(got.events, typ); n > 1 {
			t.Errorf("%s duplicated %d times: %v", typ, n, got.events)
		}
	}
	if countOf(got.events, "action_executed") != countOf(want.events, "action_executed") {
		t.Errorf("history shape differs: chaos %v baseline %v", got.events, want.events)
	}
	if !strings.Contains(strings.Join(got.events, ","), "action_replayed") {
		t.Errorf("replays not recorded in history: %v", got.events)
	}
	s.waitReady(a1, "ready", 20*time.Second)
	t.Logf("baseline events: %v", want.events)
	t.Logf("chaos events:    %v", got.events)
}
