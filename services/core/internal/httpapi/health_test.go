package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func okBackend(t *testing.T, code int) *httptest.Server {
	t.Helper()
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }))
	t.Cleanup(b.Close)
	return b
}

func getHealth(t *testing.T, o Options, pingErr error) (int, healthReport) {
	t.Helper()
	o.ReasoningHealth = func() string { return "up" }
	s := &server{o: o, ping: func(context.Context) error { return pingErr }}
	rec := httptest.NewRecorder()
	s.health(rec, httptest.NewRequest("GET", "/health", nil))
	var rep healthReport
	if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	return rec.Code, rep
}

func TestHealthAllUp(t *testing.T) {
	b := okBackend(t, 200)
	code, rep := getHealth(t, Options{PrometheusURL: b.URL, LokiURL: b.URL, TempoURL: b.URL, GrafanaURL: b.URL, WorkerURL: b.URL, CollectorURL: b.URL}, nil)
	if code != 200 || rep.Status != "ok" {
		t.Fatalf("%d %+v", code, rep)
	}
	for _, k := range []string{"postgres", "llm", "collector", "prometheus", "loki", "tempo", "grafana", "worker"} {
		if rep.Checks[k].Status != "up" {
			t.Fatalf("%s: %+v", k, rep.Checks[k])
		}
	}
}

func TestHealthPostgresDown(t *testing.T) {
	b := okBackend(t, 200)
	code, rep := getHealth(t, Options{PrometheusURL: b.URL}, errors.New("boom"))
	if code != 503 || rep.Status != "down" || rep.Checks["postgres"].Status != "down" {
		t.Fatalf("%d %+v", code, rep)
	}
}

func TestHealthBackend500Degraded(t *testing.T) {
	good, bad := okBackend(t, 200), okBackend(t, 500)
	code, rep := getHealth(t, Options{PrometheusURL: good.URL, LokiURL: bad.URL}, nil)
	if code != 200 || rep.Status != "degraded" || rep.Checks["loki"].Status != "down" || rep.Checks["prometheus"].Status != "up" {
		t.Fatalf("%d %+v", code, rep)
	}
}

func TestHealthEmptyURLUnknownNotDegraded(t *testing.T) {
	code, rep := getHealth(t, Options{}, nil)
	if code != 200 || rep.Status != "ok" || rep.Checks["tempo"].Status != "unknown" || rep.Checks["worker"].Status != "unknown" {
		t.Fatalf("%d %+v", code, rep)
	}
}
