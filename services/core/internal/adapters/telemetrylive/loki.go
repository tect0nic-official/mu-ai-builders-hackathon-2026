package telemetrylive

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// Loki implements ports.LogQuery over /loki/api/v1/query_range (LogQL).
type Loki struct{ c *client }

func NewLoki(o Options) *Loki {
	if o.Name == "" {
		o.Name = "loki"
	}
	return &Loki{c: newClient(o)}
}

// Logs returns up to limit lines (capped at MaxItems), oldest first. Log text is
// untrusted data; trace_id is taken from the structured stream labels or, failing
// that, from a JSON body field.
func (l *Loki) Logs(ctx context.Context, query string, r ports.TimeRange, limit int) ([]ports.LogLine, error) {
	if query == "" || !r.End.After(r.Start) {
		return nil, fmt.Errorf("%w: empty query or empty range", ErrMalformed)
	}
	if limit <= 0 || limit > l.c.o.MaxItems {
		limit = l.c.o.MaxItems
	}
	q := url.Values{"query": {query}, "start": {strconv.FormatInt(r.Start.UnixNano(), 10)}, "end": {strconv.FormatInt(r.End.UnixNano(), 10)},
		"limit": {strconv.Itoa(limit)}, "direction": {"forward"}}
	var resp struct {
		Status string `json:"status"`
		Data   struct {
			ResultType string `json:"resultType"`
			Result     []struct {
				Stream map[string]string `json:"stream"`
				Values [][]string        `json:"values"`
			} `json:"result"`
		} `json:"data"`
	}
	if err := l.c.get(ctx, "/loki/api/v1/query_range", q, &resp); err != nil {
		return nil, err
	}
	if resp.Status != "success" || resp.Data.ResultType != "streams" {
		return nil, fmt.Errorf("%w: status=%q type=%q", ErrMalformed, resp.Status, resp.Data.ResultType)
	}
	var out []ports.LogLine
	for _, s := range resp.Data.Result {
		for _, v := range s.Values {
			if len(v) < 2 {
				return nil, fmt.Errorf("%w: bad log entry", ErrMalformed)
			}
			ns, err := strconv.ParseInt(v[0], 10, 64)
			if err != nil {
				return nil, fmt.Errorf("%w: bad log timestamp", ErrMalformed)
			}
			ln := ports.LogLine{ID: v[0], At: time.Unix(0, ns).UTC(), Message: v[1],
				Service: firstNonEmpty(s.Stream["service_name"], s.Stream["service"]), Level: firstNonEmpty(s.Stream["level"], s.Stream["severity_text"], s.Stream["detected_level"]),
				TraceID: firstNonEmpty(s.Stream["trace_id"], s.Stream["traceid"])}
			if ln.TraceID == "" && strings.HasPrefix(strings.TrimSpace(v[1]), "{") {
				var body struct {
					TraceID string `json:"trace_id"`
				}
				if json.Unmarshal([]byte(v[1]), &body) == nil {
					ln.TraceID = body.TraceID
				}
			}
			out = append(out, ln)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// Ready probes /ready.
func (l *Loki) Ready(ctx context.Context) error { return l.c.get(ctx, "/ready", nil, nil) }

func (l *Loki) BreakerOpen() bool { return l.c.BreakerOpen() }

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
