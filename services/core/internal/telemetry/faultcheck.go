package telemetry

import (
	"encoding/json"
	"net/http"
	"regexp"
)

var traceparentRe = regexp.MustCompile(`^[0-9a-f]{2}-[0-9a-f]{32}-[0-9a-f]{16}-[0-9a-f]{2}$`)

// FaultInput is what the caller observed about its own telemetry path.
type FaultInput struct {
	Traceparent      string  // inbound traceparent header
	SpansStarted     float64 // spans started in window
	SpansExported    float64 // spans exported in window
	MinExportRatio   float64 // below this the sampler/exporter is dropping (0 disables)
	ExemplarsPresent bool    // latency histogram carries exemplars
}

// DiagnoseFaults flags telemetry-path faults: missing/invalid traceparent,
// sampler drop, missing exemplars. Empty result means healthy.
func DiagnoseFaults(in FaultInput) []string {
	var out []string
	if !traceparentRe.MatchString(in.Traceparent) {
		out = append(out, "missing_traceparent")
	}
	if in.MinExportRatio > 0 && in.SpansStarted > 0 && in.SpansExported/in.SpansStarted < in.MinExportRatio {
		out = append(out, "sampler_drop")
	}
	if !in.ExemplarsPresent {
		out = append(out, "exemplar_missing")
	}
	return out
}

// FaultCheckHandler reports faults for the request's own traceparent; the
// remaining inputs come from fn (counters / exemplar probe).
func FaultCheckHandler(fn func() FaultInput) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		in := fn()
		in.Traceparent = r.Header.Get("traceparent")
		f := DiagnoseFaults(in)
		if f == nil {
			f = []string{}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": len(f) == 0, "faults": f})
	})
}
