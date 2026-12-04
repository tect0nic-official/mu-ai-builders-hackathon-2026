package bootstrap_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/fixture"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/app"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/bootstrap"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/config"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/telemetry"
)

const fixturesDir = "../../../../fixtures/corrected"

type fakes struct {
	prom, loki, tempo     *httptest.Server
	promHits, lokiHits    atomic.Int32
	tempoHits             atomic.Int32
	promMode, lokiMode    atomic.Value // "", "500", "malformed", "slow"
	traceID, svc, logText string
}

// newFakes serves scenario A's request rows as cumulative per-minute Prometheus counters, so the
// live path sees exactly the traffic the fixture holds.
func newFakes(t *testing.T) *fakes {
	t.Helper()
	sc, err := fixture.NewSource(fixturesDir).Scenario(context.Background(), "A")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakes{traceID: "abcdef0123456789abcdef0123456789", svc: "renamed-svc-7", logText: "upstream connect error"}
	f.promMode.Store("")
	f.lokiMode.Store("")
	type key struct {
		route, svc string
		errd       bool
		attempt    int32
		canary, ms bool
	}
	groups := map[key][]int32{}
	for _, o := range sc.Observations {
		k := key{o.Route, o.Service, o.Error, o.Attempt, o.Canary, o.MeshRejected}
		groups[k] = append(groups[k], o.OffsetSec)
	}
	f.prom = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/query_range" {
			w.WriteHeader(200)
			return
		}
		f.promHits.Add(1)
		switch f.promMode.Load() {
		case "500":
			w.WriteHeader(500)
			return
		case "malformed":
			_, _ = fmt.Fprint(w, `{"status":"success","data":{"resultType":"vector","result":[]}}`)
			return
		case "slow":
			time.Sleep(300 * time.Millisecond)
		}
		start := r.URL.Query().Get("start")
		var st float64
		_, _ = fmt.Sscanf(start, "%f", &st)
		var res []string
		for k, offs := range groups {
			var vals []string
			for m := 0; m <= 5; m++ {
				n := 0
				for _, o := range offs {
					if int(o) < m*60 {
						n++
					}
				}
				vals = append(vals, fmt.Sprintf(`[%d,"%d"]`, int64(st)+int64(m*60), n))
			}
			outcome := "success"
			if k.errd {
				outcome = "error"
			}
			res = append(res, fmt.Sprintf(`{"metric":{"route":%q,"service":%q,"outcome":%q,"attempt_number":"%d","is_canary":"%t","mesh_rejected":"%t"},"values":[%s]}`,
				k.route, k.svc, outcome, k.attempt, k.canary, k.ms, strings.Join(vals, ",")))
		}
		sort.Strings(res)
		_, _ = fmt.Fprintf(w, `{"status":"success","data":{"resultType":"matrix","result":[%s]}}`, strings.Join(res, ","))
	}))
	f.loki = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/loki/api/v1/query_range" {
			w.WriteHeader(200)
			return
		}
		f.lokiHits.Add(1)
		switch f.lokiMode.Load() {
		case "500":
			w.WriteHeader(503)
			return
		case "malformed":
			_, _ = fmt.Fprint(w, `not json`)
			return
		}
		_, _ = fmt.Fprintf(w, `{"status":"success","data":{"resultType":"streams","result":[{"stream":{"service_name":%q,"trace_id":%q},"values":[["1700000000000000001",%q]]}]}}`, f.svc, f.traceID, f.logText)
	}))
	f.tempo = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/traces/") {
			w.WriteHeader(200)
			return
		}
		f.tempoHits.Add(1)
		_, _ = fmt.Fprintf(w, `{"batches":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":%q}}]},"scopeSpans":[{"spans":[{"traceId":%q,"spanId":"s1","status":{"code":"STATUS_CODE_ERROR"}}]}]}]}`, f.svc, f.traceID)
	}))
	t.Cleanup(func() { f.prom.Close(); f.loki.Close(); f.tempo.Close() })
	return f
}

func build(t *testing.T, f *fakes, metrics, logs, traces string) *bootstrap.Runtime {
	t.Helper()
	t.Setenv("REASONING_ADAPTER", "rules")
	env := config.Env{ConfigDir: "../../config", FixturesDir: fixturesDir, Store: "memory", InstanceID: "t", TelemetryAdapter: "fixture",
		MetricsAdapter: metrics, LogsAdapter: logs, TracesAdapter: traces, LiveWindow: "now", GrafanaURL: "http://grafana.test:3000",
		PrometheusURL: f.prom.URL, LokiURL: f.loki.URL, TempoURL: f.tempo.URL}
	rt, err := bootstrap.Build(context.Background(), env, "api", telemetry.NewLogger("test", "t"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)
	return rt
}

func observe(t *testing.T, rt *bootstrap.Runtime) domain.Indicator {
	t.Helper()
	ind, err := rt.Svc.Observe(context.Background(), "A")
	if err != nil {
		t.Fatal(err)
	}
	return ind
}

func TestSameIncidentFixtureVsLive(t *testing.T) {
	f := newFakes(t)
	fx, lv := observe(t, build(t, f, "fixture", "fixture", "fixture")), observe(t, build(t, f, "live", "live", "live"))
	if f.promHits.Load() == 0 {
		t.Fatal("live metrics path never queried Prometheus")
	}
	if fx.RawRequests != lv.RawRequests || fx.RawErrors != lv.RawErrors || fx.BurnRate != lv.BurnRate || fx.UserVisible != lv.UserVisible {
		t.Fatalf("fixture %+v != live %+v", fx, lv)
	}
	if r := fmt.Sprintf("%.1f", lv.UserVisible.ErrorRate*100); r != "14.2" {
		t.Fatalf("A user-visible error rate = %s%%, want 14.2%%", r)
	}
	if b := int(lv.BurnRate + 0.5); b != 142 {
		t.Fatalf("A burn = %v, want 142", lv.BurnRate)
	}
	if len(lv.Exclusions) != 3 {
		t.Fatalf("exclusions must still be reported per rule, got %d", len(lv.Exclusions))
	}
}

func TestPerPortSwapOnlyTouchesThatPort(t *testing.T) {
	f := newFakes(t)
	rt := build(t, f, "fixture", "live", "fixture")
	sc, err := rt.Scenarios().Scenario(context.Background(), "A")
	if err != nil {
		t.Fatal(err)
	}
	if f.promHits.Load() != 0 || f.tempoHits.Load() != 0 || f.lokiHits.Load() == 0 {
		t.Fatalf("prom=%d loki=%d tempo=%d", f.promHits.Load(), f.lokiHits.Load(), f.tempoHits.Load())
	}
	logs := 0
	for _, e := range sc.Evidence {
		if e.Kind == "log" {
			logs++
			if !strings.HasPrefix(e.Ref, "http://grafana.test:3000/explore") || !strings.Contains(e.Summary, f.svc) {
				t.Fatalf("live log evidence %+v", e)
			}
		}
	}
	if logs != 1 {
		t.Fatalf("log evidence = %d", logs)
	}
}

func TestLiveEvidenceUsesBackendIdsAndGrafanaLinks(t *testing.T) {
	f := newFakes(t)
	rt := build(t, f, "live", "live", "live")
	sc, err := rt.Scenarios().Scenario(context.Background(), "A")
	if err != nil {
		t.Fatal(err)
	}
	var trace, metric bool
	for _, e := range sc.Evidence {
		if e.ID == "LOG-A1" {
			t.Fatalf("fixture log id leaked into live evidence: %+v", e)
		}
		if e.Kind == "trace" && strings.Contains(e.Summary, f.traceID) && strings.Contains(e.Ref, "/explore") {
			trace = true
		}
		if e.ID == "MET-LIVE-1" && strings.Contains(e.Ref, "grafana.test") {
			metric = true
		}
	}
	if !trace || !metric || sc.TraceSpans != 1 {
		t.Fatalf("trace=%v metric=%v spans=%d", trace, metric, sc.TraceSpans)
	}
}

func TestFallbackOnBackendFailureRecordsHistoryAndDegradesReadyz(t *testing.T) {
	for name, mode := range map[string]string{"5xx": "500", "malformed": "malformed"} {
		t.Run(name, func(t *testing.T) {
			f := newFakes(t)
			f.promMode.Store(mode)
			rt := build(t, f, "live", "fixture", "fixture")
			want := observe(t, build(t, newFakes(t), "fixture", "fixture", "fixture"))
			got := observe(t, rt)
			if got.RawRequests != want.RawRequests || got.BurnRate != want.BurnRate {
				t.Fatalf("fallback must serve fixture data: %+v vs %+v", got, want)
			}
			hist, err := rt.Svc.History(context.Background(), app.PlatformEntity)
			if err != nil {
				t.Fatal(err)
			}
			var n int
			for _, h := range hist {
				if h.Type == app.EvTelemetryFallback && h.Payload["port"] == "metrics" && h.Payload["reason"] != "" {
					n++
				}
			}
			if n != 1 {
				t.Fatalf("telemetry_fallback events = %d (%v)", n, hist)
			}
			observe(t, rt) // still failing: no duplicate event
			if err := rt.Telemetry.Health(context.Background()); err == nil || !strings.Contains(err.Error(), "fixture fallback: metrics") {
				t.Fatalf("readyz must be degraded: %v", err)
			}
			f.promMode.Store("") // recovery clears the degraded state
			observe(t, rt)
			if err := rt.Telemetry.Health(context.Background()); err != nil {
				t.Fatalf("expected healthy after recovery: %v", err)
			}
		})
	}
}

func TestLogsFallbackKeepsFixtureEvidence(t *testing.T) {
	f := newFakes(t)
	f.lokiMode.Store("500")
	rt := build(t, f, "fixture", "live", "live")
	sc, err := rt.Scenarios().Scenario(context.Background(), "A")
	if err != nil {
		t.Fatal(err)
	}
	var fixtureLog bool
	for _, e := range sc.Evidence {
		fixtureLog = fixtureLog || (e.Kind == "log" && e.ID == "LOG-A1")
	}
	if !fixtureLog || len(rt.Fallbacks.Degraded()) != 1 {
		t.Fatalf("fixture log kept=%v degraded=%v", fixtureLog, rt.Fallbacks.Degraded())
	}
}

// Contract: fixture and live adapters answer the same port questions with the same domain types.
func TestPortContractFixtureAndLive(t *testing.T) {
	f := newFakes(t)
	rtF, rtL := build(t, f, "fixture", "fixture", "fixture"), build(t, f, "live", "live", "live")
	ctx := ports.ContextWithScenario(context.Background(), "A")
	r := ports.TimeRange{Start: time.Now().Add(-5 * time.Minute), End: time.Now()}
	of, err := rtF.Telemetry.Metrics.Observations(ctx, "", r)
	if err != nil {
		t.Fatal(err)
	}
	ol, err := rtL.Telemetry.Metrics.Observations(ctx, "", r)
	if err != nil {
		t.Fatal(err)
	}
	if len(of) != len(ol) {
		t.Fatalf("observations: fixture %d live %d", len(of), len(ol))
	}
	for name, b := range map[string]struct{ L ports.LogQuery }{"fixture": {rtF.Telemetry.Logs}, "live": {rtL.Telemetry.Logs}} {
		if _, err := b.L.Logs(ctx, "", ports.TimeRange{}, 5); err == nil {
			t.Fatalf("%s: empty query and range must error", name)
		}
	}
	for name, tq := range map[string]ports.TraceQuery{"fixture": rtF.Telemetry.Traces, "live": rtL.Telemetry.Traces} {
		if _, err := tq.Trace(ctx, "not-a-trace-id"); err == nil {
			t.Fatalf("%s: unknown trace id must error, never return invented spans", name)
		}
	}
}
