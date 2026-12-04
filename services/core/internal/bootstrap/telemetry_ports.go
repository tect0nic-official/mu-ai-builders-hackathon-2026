package bootstrap

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/fixture"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/telemetrylive"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/config"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// liveScenarios serves scenarios from the fixture source and swaps the metrics, logs and
// traces of each one for live data on the ports configured as live (per-port config only).
type liveScenarios struct {
	ports.ScenarioSource
	enr *telemetrylive.Enricher
}

func (l liveScenarios) Scenario(ctx context.Context, id string) (*ports.Scenario, error) {
	sc, err := l.ScenarioSource.Scenario(ctx, id)
	if err != nil {
		return nil, err
	}
	return l.enr.Apply(ctx, sc), nil
}

// telemetryWiring is the result of resolving TELEMETRY_ADAPTER and the per-port overrides.
type telemetryWiring struct {
	Scenarios ports.ScenarioSource
	Bundle    *telemetrylive.Bundle
	Fallbacks *telemetrylive.Fallbacks
}

// newTelemetryWiring chooses fixture or live per port. All three fixture means the source is
// returned unchanged.
func newTelemetryWiring(env config.Env, src *fixture.Source) telemetryWiring {
	fb := &telemetrylive.Fallbacks{}
	q := fixture.Queries{Src: src}
	b := &telemetrylive.Bundle{Metrics: q, Logs: q, Traces: q, Mode: "fixture", Health: func(context.Context) error { return nil }}
	if env.MetricsAdapter != "live" && env.LogsAdapter != "live" && env.TracesAdapter != "live" {
		return telemetryWiring{Scenarios: src, Bundle: b, Fallbacks: fb}
	}
	base := telemetrylive.Options{MaxConcurrent: env.BulkheadMax, RetryRatio: float64(env.RetryBudgetPercent) / 100}
	with := func(u string) telemetrylive.Options { o := base; o.BaseURL = u; return o }
	enr := &telemetrylive.Enricher{Explore: telemetrylive.Explorer{BaseURL: env.GrafanaURL}, NowWindow: env.LiveWindow == "now", Fallbacks: fb, Now: time.Now}
	var probes []func(context.Context) error // only the live ports' backends are probed
	var names []string
	if env.MetricsAdapter == "live" {
		p := telemetrylive.NewPrometheus(with(env.PrometheusURL))
		enr.Metrics, b.Metrics = p, p
		probes, names = append(probes, p.Ready), append(names, "prometheus")
	}
	if env.LogsAdapter == "live" {
		l := telemetrylive.NewLoki(with(env.LokiURL))
		enr.Logs, b.Logs = l, l
		probes, names = append(probes, l.Ready), append(names, "loki")
	}
	if env.TracesAdapter == "live" {
		t := telemetrylive.NewTempo(with(env.TempoURL))
		enr.Traces, b.Traces = t, t
		probes, names = append(probes, t.Ready), append(names, "tempo")
	}
	probe := telemetrylive.HealthOf(names, probes)
	b.Mode, b.Health = "live", func(ctx context.Context) error { // readyz degraded while any port serves fixtures
		err := probe(ctx)
		if d := fb.Degraded(); len(d) > 0 {
			err = errors.Join(err, errors.New("fixture fallback: "+strings.Join(d, ", ")))
		}
		return err
	}
	return telemetryWiring{Scenarios: liveScenarios{ScenarioSource: src, enr: enr}, Bundle: b, Fallbacks: fb}
}
