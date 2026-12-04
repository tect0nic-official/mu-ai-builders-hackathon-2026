package telemetrylive

import (
	"context"
	"errors"
	"strings"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// Gap kinds reported by JoinLogsToTraces. They surface as evidence gaps; the
// platform never fills them in.
const (
	GapNoTraceID      = "log_without_trace_id"
	GapMissingTrace   = "trace_not_found"
	GapLabelMismatch  = "service_label_mismatch"
	GapBackendFailure = "trace_backend_unavailable"
)

// Gap is one place where the log-to-trace join could not be completed.
type Gap struct {
	Kind    string `json:"kind"`
	LogID   string `json:"log_id"`
	TraceID string `json:"trace_id,omitempty"`
	Detail  string `json:"detail"`
}

// JoinLogsToTraces looks up the trace for each distinct trace id in lines (at most maxTraces
// lookups) and returns the spans found plus every gap. A log whose service label differs
// from every span service in its trace is reported as a label mismatch.
func JoinLogsToTraces(ctx context.Context, lines []ports.LogLine, tq ports.TraceQuery, maxTraces int) (map[string][]ports.Span, []Gap) {
	if maxTraces <= 0 {
		maxTraces = 50
	}
	traces := map[string][]ports.Span{}
	missing := map[string]string{} // trace id -> gap kind
	var gaps []Gap
	lookups := 0
	for _, ln := range lines {
		if ln.TraceID == "" {
			gaps = append(gaps, Gap{Kind: GapNoTraceID, LogID: ln.ID, Detail: "log line carries no trace_id"})
			continue
		}
		if _, ok := traces[ln.TraceID]; !ok {
			if kind, bad := missing[ln.TraceID]; bad {
				gaps = append(gaps, Gap{Kind: kind, LogID: ln.ID, TraceID: ln.TraceID, Detail: "same trace already failed to resolve"})
				continue
			}
			if lookups >= maxTraces {
				gaps = append(gaps, Gap{Kind: GapMissingTrace, LogID: ln.ID, TraceID: ln.TraceID, Detail: "lookup budget exhausted; trace not fetched"})
				continue
			}
			lookups++
			spans, err := tq.Trace(ctx, ln.TraceID)
			switch {
			case err == nil:
				traces[ln.TraceID] = spans
			case errors.Is(err, ErrNotFound):
				missing[ln.TraceID] = GapMissingTrace
			default:
				missing[ln.TraceID] = GapBackendFailure
			}
			if kind, bad := missing[ln.TraceID]; bad {
				gaps = append(gaps, Gap{Kind: kind, LogID: ln.ID, TraceID: ln.TraceID, Detail: "trace could not be retrieved (sampled out, not yet ingested, or backend down)"})
				continue
			}
		}
		if ln.Service != "" && !hasService(traces[ln.TraceID], ln.Service) {
			gaps = append(gaps, Gap{Kind: GapLabelMismatch, LogID: ln.ID, TraceID: ln.TraceID, Detail: "log service label " + ln.Service + " matches no span service in the trace"})
		}
	}
	return traces, gaps
}

func hasService(spans []ports.Span, svc string) bool {
	for _, s := range spans {
		if strings.EqualFold(s.Service, svc) {
			return true
		}
	}
	return false
}
