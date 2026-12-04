package telemetrylive

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

var win = ports.TimeRange{Start: time.Unix(1700000000, 0), End: time.Unix(1700003600, 0)}

func srv(t *testing.T, h http.HandlerFunc) string {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return s.URL
}

func TestPromQuerySuccessAndBound(t *testing.T) {
	var gotStep string
	u := srv(t, func(w http.ResponseWriter, r *http.Request) {
		gotStep = r.URL.Query().Get("step")
		_, _ = fmt.Fprint(w, `{"status":"success","data":{"resultType":"matrix","result":[{"metric":{"__name__":"up","job":"x"},"values":[[1700000000,"1"],[1700000015,"0"],[1700000030,"1"]]}]}}`)
	})
	p := NewPrometheus(Options{BaseURL: u, MaxItems: 2})
	got, err := p.Query(context.Background(), "up", win)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Labels["job"] != "x" || got[1].Value != 0 {
		t.Fatalf("bounded result wrong: %+v", got)
	}
	if gotStep == "" || gotStep == "0" {
		t.Fatalf("step %q", gotStep)
	}
}

func TestPromRejectsBadInputAndUnsupportedObservations(t *testing.T) {
	p := NewPrometheus(Options{BaseURL: "http://127.0.0.1:1"})
	if _, err := p.Query(context.Background(), "", win); !errors.Is(err, ErrMalformed) {
		t.Fatalf("empty expr: %v", err)
	}
	if _, err := p.Observations(context.Background(), "svc", win); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("unreachable backend must be unavailable, got %v", err)
	}
}

func TestMalformedResponses(t *testing.T) {
	for name, body := range map[string]string{
		"not json":    `<html>`,
		"wrong type":  `{"status":"success","data":{"resultType":"vector","result":[]}}`,
		"bad sample":  `{"status":"success","data":{"resultType":"matrix","result":[{"metric":{},"values":[[1,"abc"]]}]}}`,
		"error state": `{"status":"error"}`,
	} {
		t.Run(name, func(t *testing.T) {
			u := srv(t, func(w http.ResponseWriter, r *http.Request) { _, _ = fmt.Fprint(w, body) })
			if _, err := NewPrometheus(Options{BaseURL: u}).Query(context.Background(), "up", win); !errors.Is(err, ErrMalformed) {
				t.Fatalf("want malformed, got %v", err)
			}
		})
	}
}

func TestOversizeBodyRejected(t *testing.T) {
	u := srv(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(make([]byte, 5000)) })
	_, err := NewPrometheus(Options{BaseURL: u, MaxBytes: 1000}).Query(context.Background(), "up", win)
	if !errors.Is(err, ErrMalformed) {
		t.Fatalf("got %v", err)
	}
}

func TestTimeoutIsUnavailable(t *testing.T) {
	u := srv(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	})
	_, err := NewPrometheus(Options{BaseURL: u, Timeout: 50 * time.Millisecond}).Query(context.Background(), "up", win)
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("got %v", err)
	}
}

func TestBreakerOpensOn5xxAndRecovers(t *testing.T) {
	var calls atomic.Int32
	var healthy atomic.Bool
	u := srv(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if !healthy.Load() {
			http.Error(w, "boom", http.StatusServiceUnavailable)
			return
		}
		_, _ = fmt.Fprint(w, `{"status":"success","data":{"resultType":"matrix","result":[]}}`)
	})
	now := time.Unix(1700000000, 0)
	p := NewPrometheus(Options{BaseURL: u, FailureThreshold: 2, OpenFor: 10 * time.Second, Now: func() time.Time { return now }})
	for i := 0; i < 2; i++ {
		if _, err := p.Query(context.Background(), "up", win); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	before := calls.Load()
	if _, err := p.Query(context.Background(), "up", win); !errors.Is(err, ErrUnavailable) || calls.Load() != before {
		t.Fatalf("open breaker must short-circuit without a request (calls %d->%d, err %v)", before, calls.Load(), err)
	}
	if !p.BreakerOpen() {
		t.Fatal("breaker should be open")
	}
	healthy.Store(true)
	now = now.Add(11 * time.Second)
	if _, err := p.Query(context.Background(), "up", win); err != nil {
		t.Fatalf("half-open probe should succeed: %v", err)
	}
	if p.BreakerOpen() {
		t.Fatal("breaker should have closed")
	}
}

func TestLokiParsesLinesAndTraceID(t *testing.T) {
	u := srv(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/loki/api/v1/query_range" {
			t.Errorf("unexpected request %s", r.URL)
		}
		_, _ = fmt.Fprint(w, `{"status":"success","data":{"resultType":"streams","result":[
		 {"stream":{"service_name":"gw","level":"error","trace_id":"abc123"},"values":[["1700000002000000000","second"],["1700000001000000000","first"]]},
		 {"stream":{"service_name":"gw"},"values":[["1700000003000000000","{\"trace_id\":\"def456\",\"msg\":\"x\"}"]]}]}}`)
	})
	got, err := NewLoki(Options{BaseURL: u}).Logs(context.Background(), `{service_name="gw"}`, win, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Message != "first" || got[0].TraceID != "abc123" || got[0].Level != "error" {
		t.Fatalf("got %+v", got)
	}
	got, _ = NewLoki(Options{BaseURL: u}).Logs(context.Background(), `{a="b"}`, win, 10)
	if got[2].TraceID != "def456" {
		t.Fatalf("json trace_id not extracted: %+v", got)
	}
}

func TestLokiMalformed(t *testing.T) {
	u := srv(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"status":"success","data":{"resultType":"streams","result":[{"stream":{},"values":[["notanumber","x"]]}]}}`)
	})
	if _, err := NewLoki(Options{BaseURL: u}).Logs(context.Background(), `{a="b"}`, win, 5); !errors.Is(err, ErrMalformed) {
		t.Fatalf("got %v", err)
	}
}

const traceBody = `{"batches":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"gw"}}]},"scopeSpans":[{"spans":[
 {"traceId":"abc123","spanId":"s1","parentSpanId":"","kind":"SPAN_KIND_SERVER","status":{"code":"STATUS_CODE_ERROR"},"attributes":[{"key":"http.response.status_code","value":{"intValue":"503"}}]}]}]}]}`

func TestTempoTraceSearchAndNotFound(t *testing.T) {
	u := srv(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/traces/abc123":
			_, _ = fmt.Fprint(w, traceBody)
		case "/api/search":
			if r.URL.Query().Get("q") == "" {
				t.Error("traceql missing")
			}
			_, _ = fmt.Fprint(w, `{"traces":[{"traceID":"abc123"},{"traceID":"def456"}]}`)
		default:
			http.NotFound(w, r)
		}
	})
	tp := NewTempo(Options{BaseURL: u})
	spans, err := tp.Trace(context.Background(), "abc123")
	if err != nil || len(spans) != 1 || spans[0].Service != "gw" || spans[0].Attributes["http.response.status_code"] != "503" {
		t.Fatalf("spans %+v err %v", spans, err)
	}
	if _, err := tp.Trace(context.Background(), "ffff"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v", err)
	}
	if _, err := tp.Trace(context.Background(), "../etc"); !errors.Is(err, ErrMalformed) {
		t.Fatalf("path injection must be rejected: %v", err)
	}
	ids, err := tp.Search(context.Background(), `{ status = error }`, win, 1)
	if err != nil || len(ids) != 1 {
		t.Fatalf("ids %v err %v", ids, err)
	}
}

func TestJoinReportsGapsNeverInvents(t *testing.T) {
	u := srv(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/traces/abc123" {
			_, _ = fmt.Fprint(w, traceBody)
			return
		}
		http.NotFound(w, r)
	})
	lines := []ports.LogLine{
		{ID: "1", Service: "gw", TraceID: "abc123"},
		{ID: "2", Service: "payments", TraceID: "abc123"}, // label mismatch
		{ID: "3", Service: "gw", TraceID: "dead01"},       // missing trace
		{ID: "4", Service: "gw"},                          // no trace id
		{ID: "5", Service: "gw", TraceID: "dead01"},       // repeated miss, one lookup
	}
	traces, gaps := JoinLogsToTraces(context.Background(), lines, NewTempo(Options{BaseURL: u}), 10)
	if len(traces) != 1 {
		t.Fatalf("traces %v", traces)
	}
	kinds := map[string]int{}
	for _, g := range gaps {
		kinds[g.Kind]++
	}
	if kinds[GapLabelMismatch] != 1 || kinds[GapMissingTrace] != 2 || kinds[GapNoTraceID] != 1 || len(gaps) != 4 {
		t.Fatalf("gaps %+v", gaps)
	}
}

func TestJoinBackendDown(t *testing.T) {
	tp := NewTempo(Options{BaseURL: "http://127.0.0.1:1", Timeout: 200 * time.Millisecond})
	_, gaps := JoinLogsToTraces(context.Background(), []ports.LogLine{{ID: "1", TraceID: "abc"}}, tp, 5)
	if len(gaps) != 1 || gaps[0].Kind != GapBackendFailure {
		t.Fatalf("gaps %+v", gaps)
	}
}

func TestBundleHealthNamesFailingBackend(t *testing.T) {
	ok := srv(t, func(w http.ResponseWriter, r *http.Request) { _, _ = fmt.Fprint(w, "ready") })
	bad := srv(t, func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", http.StatusServiceUnavailable) })
	b := NewLive(ok, bad, ok, Options{})
	err := b.Health(context.Background())
	if err == nil || !contains(err.Error(), "loki") || contains(err.Error(), "tempo") {
		t.Fatalf("got %v", err)
	}
	if err := NewLive(ok, ok, ok, Options{}).Health(context.Background()); err != nil {
		t.Fatal(err)
	}
}

var contains = strings.Contains
