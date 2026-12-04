package telemetrylive

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// Telemetry port names used in fallback events.
const (
	PortMetrics = "metrics"
	PortLogs    = "logs"
	PortTraces  = "traces"
)

// Fallbacks tracks which live ports are currently served from fixtures. A port is
// degraded from its first live failure until its next live success. OnFallback fires
// once per entry into (or change of reason within) the degraded state.
type Fallbacks struct {
	mu         sync.Mutex
	reason     map[string]string
	OnFallback func(port, reason string)
}

func (f *Fallbacks) fail(port string, err error) {
	if f == nil {
		return
	}
	reason := Reason(err)
	f.mu.Lock()
	if f.reason == nil {
		f.reason = map[string]string{}
	}
	changed := f.reason[port] != reason
	f.reason[port] = reason
	cb := f.OnFallback
	f.mu.Unlock()
	if changed && cb != nil {
		cb(port, reason)
	}
}

func (f *Fallbacks) ok(port string) {
	if f == nil {
		return
	}
	f.mu.Lock()
	delete(f.reason, port)
	f.mu.Unlock()
}

// Degraded lists "port: reason" for every port currently on fixtures (sorted).
func (f *Fallbacks) Degraded() []string {
	if f == nil {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for p, r := range f.reason {
		out = append(out, p+": "+r)
	}
	sort.Strings(out)
	return out
}

// Reason classifies a live adapter error into a short stable code (no URLs or payloads).
func Reason(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrMalformed):
		return "malformed_response"
	case errors.Is(err, ErrUnavailable) && strings.Contains(err.Error(), "circuit breaker"):
		return "breaker_open"
	case errors.Is(err, ErrUnavailable) && strings.Contains(err.Error(), "timeout"):
		return "timeout"
	case errors.Is(err, ErrUnavailable):
		return "unavailable"
	case errors.Is(err, errNoData):
		return "no_data"
	}
	return "error"
}

var errNoData = errors.New("live backend returned no data for the window")

// Enricher swaps the metrics, logs and traces of a fixture scenario for live data, port
// by port. A nil port stays on the fixture. A live failure keeps the fixture content for
// that port and is recorded through Fallbacks; nothing is invented.
type Enricher struct {
	Metrics   ports.MetricsQuery // nil = fixture
	Logs      ports.LogQuery     // nil = fixture
	Traces    ports.TraceQuery   // nil = fixture
	Schema    MetricSchema
	Explore   Explorer
	LogLabel  string // stream label holding the service name, default service_name
	LogLimit  int    // evidence log lines, default 20
	MaxTraces int    // trace lookups per scenario, default 5
	Now       func() time.Time
	// NowWindow queries [now-length, now] instead of the scenario's own window.
	NowWindow bool
	Fallbacks *Fallbacks
}

// Apply returns a copy of base with live data swapped in. base is never mutated.
func (e *Enricher) Apply(ctx context.Context, base *ports.Scenario) *ports.Scenario {
	sc := *base
	r := ports.TimeRange{Start: base.WindowStart, End: base.WindowEnd}
	if e.NowWindow {
		now := time.Now
		if e.Now != nil {
			now = e.Now
		}
		end := now().UTC()
		r = ports.TimeRange{Start: end.Add(-base.WindowEnd.Sub(base.WindowStart)), End: end}
	}
	if e.Metrics != nil && len(base.Counters) == 0 { // counter scenarios keep fixture counters
		e.applyMetrics(ctx, &sc, r)
	}
	var lines []ports.LogLine
	if e.Logs != nil {
		lines = e.applyLogs(ctx, &sc, r)
	}
	if e.Traces != nil {
		e.applyTraces(ctx, &sc, lines)
	}
	return &sc
}

func (e *Enricher) applyMetrics(ctx context.Context, sc *ports.Scenario, r ports.TimeRange) {
	obs, err := e.Metrics.Observations(ctx, "", r)
	if err == nil && len(obs) == 0 {
		err = errNoData
	}
	if err != nil {
		e.Fallbacks.fail(PortMetrics, err)
		return
	}
	e.Fallbacks.ok(PortMetrics)
	sc.Observations = obs
	var errs int
	for i := range obs {
		if obs[i].Error {
			errs++
		}
	}
	expr := e.Schema.ObservationsExpr("")
	sc.Evidence = append(append([]domain.Evidence{}, sc.Evidence...), domain.Evidence{ID: "MET-LIVE-1", Kind: "metric", Ref: e.Explore.Metrics(expr, r), Label: domain.LabelMeasured,
		Summary: fmt.Sprintf("live edge requests=%d errors=%d (%s)", len(obs), errs, expr)})
}

func (e *Enricher) applyLogs(ctx context.Context, sc *ports.Scenario, r ports.TimeRange) []ports.LogLine {
	label, limit := e.LogLabel, e.LogLimit
	if label == "" {
		label = "service_name"
	}
	if limit <= 0 {
		limit = 20
	}
	sel := ".+"
	if len(sc.Services) > 0 {
		names := make([]string, len(sc.Services))
		for i, s := range sc.Services {
			names[i] = regexp.QuoteMeta(s.Name)
		}
		sel = strings.Join(names, "|")
	}
	q := "{" + label + "=~" + fmt.Sprintf("%q", sel) + "}"
	lines, err := e.Logs.Logs(ctx, q, r, limit)
	if err != nil {
		e.Fallbacks.fail(PortLogs, err)
		return nil
	}
	e.Fallbacks.ok(PortLogs)
	ev := make([]domain.Evidence, 0, len(sc.Evidence)+len(lines))
	for _, x := range sc.Evidence {
		if x.Kind != "log" {
			ev = append(ev, x)
		}
	}
	link := e.Explore.Logs(q, r)
	for _, l := range lines {
		msg := l.Message
		if len(msg) > 240 {
			msg = msg[:240]
		}
		ev = append(ev, domain.Evidence{ID: "LOG-L" + l.ID, Kind: "log", Ref: link, Label: domain.LabelMeasured, Summary: strings.TrimSpace(l.Service + " " + msg)})
	}
	sc.Evidence = ev
	return lines
}

func (e *Enricher) applyTraces(ctx context.Context, sc *ports.Scenario, lines []ports.LogLine) {
	max := e.MaxTraces
	if max <= 0 {
		max = 5
	}
	seen := map[string]bool{}
	var ev []domain.Evidence
	total := 0
	for _, l := range lines {
		if l.TraceID == "" || seen[l.TraceID] || len(seen) >= max {
			continue
		}
		seen[l.TraceID] = true
		spans, err := e.Traces.Trace(ctx, l.TraceID)
		if errors.Is(err, ErrNotFound) {
			continue // sampled out or not ingested yet: an evidence gap, not a failure
		}
		if err != nil {
			e.Fallbacks.fail(PortTraces, err)
			return
		}
		svcs, bad := map[string]bool{}, 0
		for _, s := range spans {
			svcs[s.Service] = true
			if strings.Contains(strings.ToUpper(s.Status), "ERROR") || s.Status == "2" {
				bad++
			}
		}
		total += len(spans)
		ev = append(ev, domain.Evidence{ID: "TRC-L" + l.TraceID, Kind: "trace", Ref: e.Explore.Trace(l.TraceID), Label: domain.LabelMeasured,
			Summary: fmt.Sprintf("trace %s: %d spans across %d services, %d error spans", l.TraceID, len(spans), len(svcs), bad)})
	}
	e.Fallbacks.ok(PortTraces)
	if len(ev) > 0 {
		sc.Evidence = append(append([]domain.Evidence{}, sc.Evidence...), ev...)
		sc.TraceSpans = total
	}
}
