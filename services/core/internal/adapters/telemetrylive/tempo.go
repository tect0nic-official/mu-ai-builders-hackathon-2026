package telemetrylive

import (
	"context"
	"fmt"
	"net/url"
	"strconv"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// Tempo implements ports.TraceQuery over /api/traces/{id}; Search uses /api/search (TraceQL).
type Tempo struct{ c *client }

func NewTempo(o Options) *Tempo {
	if o.Name == "" {
		o.Name = "tempo"
	}
	return &Tempo{c: newClient(o)}
}

type otlpValue struct {
	StringValue string   `json:"stringValue"`
	IntValue    any      `json:"intValue"`
	BoolValue   *bool    `json:"boolValue"`
	DoubleValue *float64 `json:"doubleValue"`
}

type otlpAttr struct {
	Key   string    `json:"key"`
	Value otlpValue `json:"value"`
}

func (v otlpValue) String() string {
	switch {
	case v.StringValue != "":
		return v.StringValue
	case v.IntValue != nil:
		return fmt.Sprint(v.IntValue)
	case v.BoolValue != nil:
		return strconv.FormatBool(*v.BoolValue)
	case v.DoubleValue != nil:
		return strconv.FormatFloat(*v.DoubleValue, 'g', -1, 64)
	}
	return ""
}

// Trace fetches one trace. A missing trace yields ErrNotFound (an evidence gap, not an error to hide).
func (t *Tempo) Trace(ctx context.Context, traceID string) ([]ports.Span, error) {
	if !validTraceID(traceID) {
		return nil, fmt.Errorf("%w: invalid trace id", ErrMalformed)
	}
	var resp struct {
		Batches []struct {
			Resource struct {
				Attributes []otlpAttr `json:"attributes"`
			} `json:"resource"`
			ScopeSpans []struct {
				Spans []struct {
					TraceID      string     `json:"traceId"`
					SpanID       string     `json:"spanId"`
					ParentSpanID string     `json:"parentSpanId"`
					Kind         any        `json:"kind"`
					Attributes   []otlpAttr `json:"attributes"`
					Status       struct {
						Code any `json:"code"`
					} `json:"status"`
				} `json:"spans"`
			} `json:"scopeSpans"`
		} `json:"batches"`
	}
	if err := t.c.get(ctx, "/api/traces/"+traceID, nil, &resp); err != nil {
		return nil, err
	}
	var out []ports.Span
	for _, b := range resp.Batches {
		svc := ""
		for _, a := range b.Resource.Attributes {
			if a.Key == "service.name" {
				svc = a.Value.String()
			}
		}
		for _, ss := range b.ScopeSpans {
			for _, s := range ss.Spans {
				if s.SpanID == "" {
					return nil, fmt.Errorf("%w: span without id", ErrMalformed)
				}
				if len(out) >= t.c.o.MaxItems {
					return out, nil
				}
				attrs := map[string]string{}
				for _, a := range s.Attributes {
					attrs[a.Key] = a.Value.String()
				}
				out = append(out, ports.Span{TraceID: firstNonEmpty(s.TraceID, traceID), SpanID: s.SpanID, ParentID: s.ParentSpanID, Service: svc,
					Kind: fmt.Sprint(orEmpty(s.Kind)), Status: fmt.Sprint(orEmpty(s.Status.Code)), Attributes: attrs})
			}
		}
	}
	if len(out) == 0 {
		return nil, ErrNotFound
	}
	return out, nil
}

// Search runs a TraceQL search and returns trace ids (capped at limit/MaxItems).
func (t *Tempo) Search(ctx context.Context, traceQL string, r ports.TimeRange, limit int) ([]string, error) {
	if traceQL == "" {
		return nil, fmt.Errorf("%w: empty traceql", ErrMalformed)
	}
	if limit <= 0 || limit > t.c.o.MaxItems {
		limit = t.c.o.MaxItems
	}
	q := url.Values{"q": {traceQL}, "limit": {strconv.Itoa(limit)}}
	if !r.Start.IsZero() && r.End.After(r.Start) {
		q.Set("start", strconv.FormatInt(r.Start.Unix(), 10))
		q.Set("end", strconv.FormatInt(r.End.Unix(), 10))
	}
	var resp struct {
		Traces []struct {
			TraceID string `json:"traceID"`
		} `json:"traces"`
	}
	if err := t.c.get(ctx, "/api/search", q, &resp); err != nil {
		return nil, err
	}
	var ids []string
	for _, tr := range resp.Traces {
		if !validTraceID(tr.TraceID) {
			return nil, fmt.Errorf("%w: bad trace id in search result", ErrMalformed)
		}
		if len(ids) >= limit {
			break
		}
		ids = append(ids, tr.TraceID)
	}
	return ids, nil
}

// Ready probes /ready.
func (t *Tempo) Ready(ctx context.Context) error { return t.c.get(ctx, "/ready", nil, nil) }

func (t *Tempo) BreakerOpen() bool { return t.c.BreakerOpen() }

func orEmpty(v any) any {
	if v == nil {
		return ""
	}
	return v
}

func validTraceID(s string) bool {
	if len(s) == 0 || len(s) > 32 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}
