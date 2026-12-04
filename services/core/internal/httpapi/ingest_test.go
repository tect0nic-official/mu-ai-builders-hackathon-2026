package httpapi_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func kolapataBody(cols []string, rows [][]any) string {
	m := map[string]any{
		"scenario": "Kolapata", "title": "live",
		"window":               map[string]any{"start": "2026-12-04T09:50:00Z", "end": "2026-12-04T10:00:00Z", "requests_per_second": 10, "step_seconds": 1},
		"context":              map[string]any{"edge_path": "gateway-edge", "decision_time": "2026-12-04T10:00:00Z", "services": []any{map[string]any{"id": "payments-api", "owner": "pay", "edge_path": true}}},
		"request_observations": map[string]any{"columns": cols, "rows": rows},
		"config_revisions": []any{map[string]any{"id": "r1", "commit_sha": "abc123", "repository": "kolapata", "path": "deploy/pay.yaml", "object_kind": "Deployment",
			"object_name": "payments-api", "field": "replicas", "previous_value": "3", "current_value": "1", "author": "dev@kolapata.io", "committed_at": "2026-12-04T09:55:00Z", "source": "git"}},
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func liveRows(cols []string) [][]any {
	base := map[string]any{"timestamp": "", "route": "/v1/pay", "service": "payments-api", "outcome": "ok", "attempt_number": 1, "is_canary": false, "mesh_rejected": false, "latency_ms": 40}
	var rows [][]any
	for i := 0; i < 200; i++ {
		v := map[string]any{}
		for k, x := range base {
			v[k] = x
		}
		v["timestamp"] = fmt.Sprintf("2026-12-04T09:59:%02dZ", i%60)
		if i%2 == 0 {
			v["outcome"] = "error"
		}
		row := make([]any, len(cols))
		for j, c := range cols {
			row[j] = v[c]
		}
		rows = append(rows, row)
	}
	return rows
}

func TestLiveIngestKolapata(t *testing.T) {
	orders := [][]string{
		{"timestamp", "route", "service", "outcome", "attempt_number", "is_canary", "mesh_rejected", "latency_ms"},
		{"latency_ms", "mesh_rejected", "is_canary", "attempt_number", "outcome", "service", "route", "timestamp"},
	}
	var rates []any
	for _, cols := range orders {
		e := newEnv(t, nil)
		r := e.expect(e.do("POST", "/scenarios/Kolapata/run", "operator", e.key(), kolapataBody(cols, liveRows(cols))), 201, "")
		if id, _ := r.M["id"].(string); !strings.HasPrefix(id, "INC") || r.M["scenario"] != "Kolapata" {
			t.Fatalf("bad incident %s", r.Raw)
		}
		ind := r.M["indicator"].(map[string]any)
		rates = append(rates, ind["raw_error_rate"])
		if ind["raw_error_rate"].(float64) <= 0 {
			t.Fatalf("expected errors reflected: %s", r.Raw)
		}
		// A-R still behave as before on the same server.
		e.expect(e.do("POST", "/scenarios/A/run", "operator", e.key(), nil), 201, "")
		// Empty / garbage bodies are validation errors, not panics.
		e.expect(e.do("POST", "/scenarios/Kolapata/run", "operator", e.key(), ""), 400, "")
		e.expect(e.do("POST", "/scenarios/Kolapata/run", "operator", e.key(), "{not json"), 400, "")
		e.expect(e.do("POST", "/scenarios/Kolapata/run", "operator", e.key(), "{}"), 400, "")
	}
	if rates[0] != rates[1] {
		t.Fatalf("column order changed result: %v", rates)
	}
}
