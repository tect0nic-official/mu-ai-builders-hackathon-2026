package contract_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/contract"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/fixture"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/memstore"
	notifylog "github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/notify/log"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/postgres"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/fault"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/llm"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/replay"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/rules"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/testsupport"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/remediation/gitpr"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/remediation/sim"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/telemetrylive"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

var fixturesDir = filepath.Join(testsupport.RepoRoot(), "fixtures", "corrected")

func scenarioCtx() context.Context { return ports.ContextWithScenario(context.Background(), "A") }

// liveFake answers the Prometheus, Loki and Tempo HTTP APIs with valid, empty-ish bodies.
func liveFake(t *testing.T) string {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/v1/query_range"):
			_, _ = fmt.Fprint(w, `{"status":"success","data":{"resultType":"matrix","result":[]}}`)
		case strings.HasPrefix(r.URL.Path, "/loki/api/v1/query_range"):
			_, _ = fmt.Fprint(w, `{"status":"success","data":{"resultType":"streams","result":[{"stream":{"service_name":"gw"},"values":[["1700000001000000000","a"],["1700000002000000000","b"],["1700000003000000000","c"]]}]}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(s.Close)
	return s.URL
}

func TestMetricsQueryContract(t *testing.T) {
	src := fixture.NewSource(fixturesDir)
	t.Run("fixture", func(t *testing.T) { contract.MetricsQuery(t, scenarioCtx(), fixture.Queries{Src: src}) })
	t.Run("live-prometheus", func(t *testing.T) {
		contract.MetricsQuery(t, context.Background(), telemetrylive.NewPrometheus(telemetrylive.Options{BaseURL: liveFake(t), Name: "contract-prom"}))
	})
}

func TestLogQueryContract(t *testing.T) {
	t.Run("fixture", func(t *testing.T) {
		contract.LogQuery(t, scenarioCtx(), fixture.Queries{Src: fixture.NewSource(fixturesDir)})
	})
	t.Run("live-loki", func(t *testing.T) {
		contract.LogQuery(t, context.Background(), telemetrylive.NewLoki(telemetrylive.Options{BaseURL: liveFake(t), Name: "contract-loki"}))
	})
}

func TestTraceQueryContract(t *testing.T) {
	t.Run("fixture", func(t *testing.T) {
		contract.TraceQuery(t, scenarioCtx(), fixture.Queries{Src: fixture.NewSource(fixturesDir)})
	})
	t.Run("live-tempo", func(t *testing.T) {
		contract.TraceQuery(t, context.Background(), telemetrylive.NewTempo(telemetrylive.Options{BaseURL: liveFake(t), Name: "contract-tempo"}))
	})
}

func TestChangeEventsContract(t *testing.T) {
	t.Run("fixture", func(t *testing.T) {
		contract.ChangeEvents(t, scenarioCtx(), fixture.Queries{Src: fixture.NewSource(fixturesDir)}, "ledger-service")
	})
}

func TestRemediationContract(t *testing.T) {
	t.Run("sim", func(t *testing.T) {
		act := domain.Action{ID: "P-A1", Kind: domain.ActRollBack, Target: "DestinationRule/ledger-service", Idempotent: true, Reversible: true}
		contract.Remediation(t, scenarioCtx(), sim.New(fixture.NewSource(fixturesDir)), act)
	})
	t.Run("gitpr", func(t *testing.T) {
		src := fixture.NewSource(fixturesDir)
		g, err := gitpr.New(src, filepath.Join(t.TempDir(), "gitops.git"), sim.New(src))
		if err != nil {
			t.Fatal(err)
		}
		act := domain.Action{ID: "P-A1", Kind: domain.ActRollBack, Target: "DestinationRule/ledger-service", Idempotent: true, Reversible: true}
		contract.Remediation(t, scenarioCtx(), g, act)
	})
}

func reasoningRequest(t *testing.T) (ports.AttributionRequest, rules.ContextProvider) {
	t.Helper()
	sc, err := fixture.LoadFile(filepath.Join(fixturesDir, "scenario-A.compact.json"))
	if err != nil {
		t.Fatal(err)
	}
	return ports.AttributionRequest{Incident: domain.Incident{ID: "INC-1", Service: "payments-api", Scenario: "A"}}, testsupport.Provider(sc, "payments-api", testsupport.SafetyPolicy(t))
}

func TestReasoningContract(t *testing.T) {
	req, prov := reasoningRequest(t)
	pol := testsupport.GuardPolicy(t)
	t.Run("rules", func(t *testing.T) { contract.Reasoning(t, context.Background(), rules.New(prov), req) })
	t.Run("fault", func(t *testing.T) {
		faults, err := fault.Load(filepath.Join(testsupport.RepoRoot(), "fixtures", "agentic", "llm-faults.json"))
		if err != nil {
			t.Fatal(err)
		}
		contract.Reasoning(t, context.Background(), fault.New(rules.New(prov), faults, pol), req)
	})
	t.Run("replay", func(t *testing.T) {
		contract.Reasoning(t, context.Background(), replay.New(rules.New(prov), filepath.Join(testsupport.RepoRoot(), "fixtures", "llm-recordings"), pol), req)
	})
	t.Run("llm-fake-server", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			_, _ = fmt.Fprint(w, `{"choices":[{"message":{"content":"{\"chosen_candidate_index\":0,\"narrative\":\"pool limit lowered\"}"}}]}`)
		}))
		defer srv.Close()
		a := llm.New(rules.New(prov), llm.Config{Providers: []llm.Provider{{Name: "p", BaseURL: srv.URL, Model: "m"}}, Timeout: 2 * time.Second, Policy: pol})
		contract.Reasoning(t, context.Background(), a, req)
	})
	t.Run("llm-down-degrades-not-panics", func(t *testing.T) {
		a := llm.New(rules.New(prov), llm.Config{Providers: []llm.Provider{{Name: "p", BaseURL: "http://127.0.0.1:1", Model: "m"}}, Timeout: 200 * time.Millisecond, Policy: pol})
		contract.Reasoning(t, context.Background(), a, req)
	})
}

func TestNotificationContract(t *testing.T) {
	quiet := slog.New(slog.NewJSONHandler(io.Discard, nil))
	t.Run("log", func(t *testing.T) { contract.Notification(t, notifylog.New(notifylog.Options{Log: quiet})) })
	t.Run("log+webhook", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
		defer srv.Close()
		contract.Notification(t, notifylog.New(notifylog.Options{Log: quiet, WebhookURL: srv.URL, MaxConcurrent: 32}))
	})
}

type wall struct{}

func (wall) Now() time.Time { return time.Now().UTC() }

func TestStoreContract(t *testing.T) {
	t.Run("memstore", func(t *testing.T) { contract.Store(t, memstore.New(wall{})) })
	t.Run("postgres", func(t *testing.T) {
		url := os.Getenv("TEST_DATABASE_URL")
		if url == "" {
			t.Skip("TEST_DATABASE_URL not set")
		}
		st, err := postgres.Open(context.Background(), url, wall{})
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		contract.Store(t, st)
	})
}
