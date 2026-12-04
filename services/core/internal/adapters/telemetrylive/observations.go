package telemetrylive

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// MetricSchema names the edge request counter and its labels. Zero values get defaults.
// The three SLI exclusions (canary, mesh-rejected, retry attempt) are grouped as labels
// rather than hard-filtered, so the domain core applies the configured rules and can still
// report what each rule removed.
type MetricSchema struct {
	Metric, ServiceLabel, RouteLabel, OutcomeLabel, AttemptLabel, CanaryLabel, MeshLabel string
	ErrorOutcome                                                                         string
	MaxRows                                                                              int64
}

func (m *MetricSchema) defaults() {
	set := func(p *string, d string) {
		if *p == "" {
			*p = d
		}
	}
	set(&m.Metric, "http_requests_total")
	set(&m.ServiceLabel, "service")
	set(&m.RouteLabel, "route")
	set(&m.OutcomeLabel, "outcome")
	set(&m.AttemptLabel, "attempt_number")
	set(&m.CanaryLabel, "is_canary")
	set(&m.MeshLabel, "mesh_rejected")
	set(&m.ErrorOutcome, "error")
	if m.MaxRows <= 0 {
		m.MaxRows = 1_000_000
	}
}

// ObservationsExpr is the PromQL used for the edge request counts (exported so evidence links match).
func (m MetricSchema) ObservationsExpr(service string) string {
	m.defaults()
	by := strings.Join([]string{m.RouteLabel, m.ServiceLabel, m.OutcomeLabel, m.AttemptLabel, m.CanaryLabel, m.MeshLabel}, ", ")
	sel := m.Metric
	if service != "" {
		sel += "{" + m.ServiceLabel + "=" + strconv.Quote(service) + "}"
	}
	return "sum by (" + by + ") (" + sel + ")"
}

// Observations reads cumulative edge request counters as a range query and turns each
// positive step delta into that many observation rows, offset from r.Start. Counts are
// real counter movement; nothing is invented. An absent flag label reads as false and an
// absent attempt label as 1.
func (p *Prometheus) Observations(ctx context.Context, service string, r ports.TimeRange) ([]domain.Observation, error) {
	sch := p.c.o.Schema
	sch.defaults()
	samples, err := p.Query(ctx, sch.ObservationsExpr(service), r)
	if err != nil {
		return nil, err
	}
	if len(samples) >= p.c.o.MaxItems {
		return nil, fmt.Errorf("%w: sample cap %d reached, window too large", ErrMalformed, p.c.o.MaxItems)
	}
	type key string
	series := map[key][]ports.Sample{}
	for _, s := range samples {
		k := key(s.Labels[sch.RouteLabel] + "\x00" + s.Labels[sch.ServiceLabel] + "\x00" + s.Labels[sch.OutcomeLabel] + "\x00" +
			s.Labels[sch.AttemptLabel] + "\x00" + s.Labels[sch.CanaryLabel] + "\x00" + s.Labels[sch.MeshLabel])
		series[k] = append(series[k], s)
	}
	keys := make([]string, 0, len(series))
	for k := range series {
		keys = append(keys, string(k))
	}
	sort.Strings(keys)
	var out []domain.Observation
	var rows int64
	for _, k := range keys {
		ss := series[key(k)]
		sort.SliceStable(ss, func(i, j int) bool { return ss[i].At.Before(ss[j].At) })
		l := ss[0].Labels
		attempt := int32(1)
		if v := l[sch.AttemptLabel]; v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				return nil, fmt.Errorf("%w: bad %s label", ErrMalformed, sch.AttemptLabel)
			}
			attempt = int32(n)
		}
		base := domain.Observation{Route: l[sch.RouteLabel], Service: l[sch.ServiceLabel], Error: l[sch.OutcomeLabel] == sch.ErrorOutcome,
			Attempt: attempt, Canary: l[sch.CanaryLabel] == "true", MeshRejected: l[sch.MeshLabel] == "true"}
		for i := 1; i < len(ss); i++ {
			d := ss[i].Value - ss[i-1].Value
			if d < 0 { // counter reset: the new value is the count since reset
				d = ss[i].Value
			}
			n := int64(d + 0.5)
			if n <= 0 {
				continue
			}
			if rows += n; rows > sch.MaxRows {
				return nil, fmt.Errorf("%w: more than %d request rows in window", ErrMalformed, sch.MaxRows)
			}
			o := base
			o.OffsetSec = int32(ss[i-1].At.Sub(r.Start) / time.Second)
			if o.OffsetSec < 0 {
				o.OffsetSec = 0
			}
			for j := int64(0); j < n; j++ {
				out = append(out, o)
			}
		}
	}
	return out, nil
}
