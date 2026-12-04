package httpapi_test

import (
	"bufio"
	"context"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/bootstrap"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/config"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/httpapi"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/telemetry"
)

// loadDotEnv sets unset variables from the worktree .env without ever printing values.
func loadDotEnv(t *testing.T) {
	f, err := os.Open("../../../../.env")
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "=")
		if ok && !strings.HasPrefix(k, "#") && os.Getenv(k) == "" {
			t.Setenv(k, v)
		}
	}
}

// Live smoke against a real provider. Skipped unless LLM_GEMINI_API_KEYS is available.
func TestLiveLLMAttributionScenarioA(t *testing.T) {
	loadDotEnv(t)
	if os.Getenv("LLM_GEMINI_API_KEYS") == "" {
		t.Skip("LLM_GEMINI_API_KEYS not set")
	}
	t.Setenv("REASONING_ADAPTER", "llm")
	t.Setenv("STORE", "memory")
	t.Setenv("CONFIG_DIR", "../../config")
	t.Setenv("FIXTURES_DIR", "../../../../fixtures/corrected")
	cfgEnv, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	rt, err := bootstrap.Build(context.Background(), cfgEnv, "api", telemetry.NewLogger("test", "t"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(httpapi.NewRouter(httpapi.Options{Service: rt.Svc, SLO: rt.SLO, Metrics: rt.Metrics, Instance: "live"}))
	defer srv.Close()
	e := &env{t: t, srv: srv}
	r := e.expect(e.do("POST", "/scenarios/A/run", "operator", "live-1", nil), 201, "")
	id := r.M["id"].(string)
	if n, err := rt.Svc.ProcessOutbox(context.Background(), 5); err != nil || n != 1 {
		t.Fatalf("outbox n=%d err=%v", n, err)
	}
	inc := e.do("GET", "/incidents/"+id, "viewer", "", nil)
	a, _ := inc.M["attribution"].(map[string]any)
	if a == nil || a["reasoning_adapter"] != "llm" || a["object_name"] != "ledger-service" || !strings.Contains(a["field"].(string), "maxConnections") {
		t.Fatalf("status=%v adapter=%v object=%v field=%v", inc.M["status"], a["reasoning_adapter"], a["object_name"], a["field"])
	}
}
