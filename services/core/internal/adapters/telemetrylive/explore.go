package telemetrylive

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// Explorer builds Grafana Explore deep links so a judge can open the real query behind evidence.
// Datasource uids default to the provisioned ones (prom, loki, tempo).
type Explorer struct{ BaseURL, Prom, Loki, Tempo string }

func (e Explorer) link(ds, def string, q map[string]any, r *ports.TimeRange) string {
	if e.BaseURL == "" {
		return ""
	}
	if ds == "" {
		ds = def
	}
	q["refId"] = "A"
	q["datasource"] = map[string]string{"uid": ds}
	left := map[string]any{"datasource": ds, "queries": []any{q}}
	if r != nil && !r.Start.IsZero() {
		left["range"] = map[string]string{"from": strconv.FormatInt(r.Start.UnixMilli(), 10), "to": strconv.FormatInt(r.End.UnixMilli(), 10)}
	}
	b, _ := json.Marshal(left)
	return strings.TrimRight(e.BaseURL, "/") + "/explore?orgId=1&left=" + url.QueryEscape(string(b))
}

func (e Explorer) Metrics(expr string, r ports.TimeRange) string {
	return e.link(e.Prom, "prom", map[string]any{"expr": expr}, &r)
}

func (e Explorer) Logs(expr string, r ports.TimeRange) string {
	return e.link(e.Loki, "loki", map[string]any{"expr": expr}, &r)
}

func (e Explorer) Trace(traceID string) string {
	return e.link(e.Tempo, "tempo", map[string]any{"queryType": "traceql", "query": traceID}, nil)
}
