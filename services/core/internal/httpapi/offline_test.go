package httpapi_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const recDir = "../../../../fixtures/llm-recordings"

var allScenarios = strings.Split("A,B,C,D,E,F,G,H,I,J,K,L,M,N,O,P,Q", ",")

type attr struct {
	adapter, obj, field, conf, status, narrative string
	events                                       map[string]map[string]any
	ready                                        string
}

func run(t *testing.T, sc string, envs map[string]string) attr {
	t.Helper()
	for k, v := range envs {
		t.Setenv(k, v)
	}
	e := newEnv(t, nil)
	id := e.attributed(sc)
	inc := e.do("GET", "/incidents/"+id, "viewer", "", nil)
	a, _ := inc.M["attribution"].(map[string]any)
	out := attr{adapter: fmt.Sprint(a["reasoning_adapter"]), obj: fmt.Sprint(a["object_name"]), field: fmt.Sprint(a["field"]),
		conf: fmt.Sprint(a["confidence"]), status: fmt.Sprint(inc.M["status"]), narrative: fmt.Sprint(a["narrative"]), events: map[string]map[string]any{}}
	hist, err := e.svc.History(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range hist {
		out.events[h.Type] = h.Payload
	}
	out.ready = fmt.Sprint(e.do("GET", "/readyz", "viewer", "", nil).M["dependencies"].(map[string]any)["llm"])
	return out
}

func offlineEnv(extra map[string]string) map[string]string {
	m := map[string]string{"REASONING_ADAPTER": "llm", "LLM_PROVIDERS": "gemini", "LLM_GEMINI_BASE_URL": "http://127.0.0.1:1",
		"LLM_GEMINI_MODEL": "m", "LLM_GEMINI_API_KEYS": "k", "LLM_TIMEOUT": "1s", "REASONING_FALLBACK": ""}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func TestOfflineLLMFallsBackToReplayWithSameAttribution(t *testing.T) {
	replayed := 0
	for _, sc := range allScenarios {
		want := run(t, sc, map[string]string{"REASONING_ADAPTER": "rules"})
		got := run(t, sc, offlineEnv(nil))
		if got.obj != want.obj || got.field != want.field || got.status != want.status {
			t.Errorf("%s: attribution changed offline: %v vs %v", sc, got, want)
		}
		switch got.adapter {
		case "replay":
			replayed++
			if got.ready != "degraded" && got.ready != "down" {
				t.Errorf("%s: readyz llm=%s want degraded|down", sc, got.ready)
			}
			if (got.conf != want.conf && !strings.Contains(got.narrative, "model_disagreement")) || !strings.Contains(got.narrative, "recorded model output replayed") {
				t.Errorf("%s: replay narrative/confidence: %v", sc, got)
			}
			fb := got.events["reasoning_fallback"]
			if fb == nil || fb["from"] != "llm" || fb["to"] != "replay" || fb["reason"] == "" {
				t.Errorf("%s: fallback event %v", sc, fb)
			}
		case "rules": // abstention: no candidate, the model may not invent a cause
			if got.conf != want.conf {
				t.Errorf("%s: abstention confidence changed", sc)
			}
		default:
			t.Errorf("%s: adapter %s", sc, got.adapter)
		}
	}
	if replayed < 10 {
		t.Fatalf("only %d scenarios served from replay", replayed)
	}
}

func TestReplayAdapterAloneIsOffline(t *testing.T) {
	got := run(t, "A", map[string]string{"REASONING_ADAPTER": "replay", "LLM_PROVIDERS": ""})
	if got.adapter != "replay" || got.obj != "ledger-service" || got.ready != "up" {
		t.Fatalf("%+v", got)
	}
}

func copyRecordings(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	fs, _ := filepath.Glob(filepath.Join(recDir, "*.json"))
	for _, f := range fs {
		b, _ := os.ReadFile(f)
		_ = os.WriteFile(filepath.Join(d, filepath.Base(f)), b, 0o600)
	}
	return d
}

func TestReplayInventedEvidenceRejectedFallsToRules(t *testing.T) {
	d := copyRecordings(t)
	fs, _ := filepath.Glob(filepath.Join(d, "A-*.json"))
	b, _ := os.ReadFile(fs[0])
	_ = os.WriteFile(fs[0], []byte(strings.Replace(string(b), `"CFG-014"`, `"CFG-INVENTED-999"`, 1)), 0o600)
	want := run(t, "A", map[string]string{"REASONING_ADAPTER": "rules"})
	got := run(t, "A", offlineEnv(map[string]string{"REPLAY_DIR": d}))
	if got.adapter != "rules" || got.obj != want.obj || got.field != want.field || !strings.Contains(got.narrative, "unknown_evidence_id") {
		t.Fatalf("%+v", got)
	}
	got = run(t, "A", map[string]string{"REASONING_ADAPTER": "replay", "REPLAY_DIR": d})
	if got.adapter != "rules" || got.events["reasoning_fallback"] == nil || got.ready != "degraded" {
		t.Fatalf("standalone replay: %+v", got)
	}
}

func TestReplayMissingRecordingFallsToRules(t *testing.T) {
	d := t.TempDir()
	got := run(t, "B", offlineEnv(map[string]string{"REPLAY_DIR": d}))
	if got.adapter != "rules" || got.obj != "ledger-service-canary" || !strings.Contains(got.narrative, "no recording") {
		t.Fatalf("%+v", got)
	}
}

func TestReplayFallbackDisabled(t *testing.T) {
	got := run(t, "A", offlineEnv(map[string]string{"REASONING_FALLBACK": "rules"}))
	if got.adapter != "rules" {
		t.Fatalf("%+v", got)
	}
}
