package fixture

import (
	"context"
	"errors"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// ErrNoFixtureData: the fixture path has no data for this query kind (never fabricated).
var ErrNoFixtureData = errors.New("fixture adapter has no data for this query")

// Queries serves the telemetry ports from scenario fixtures (TELEMETRY_ADAPTER=fixture).
type Queries struct{ Src *Source }

// Observations returns the scenario's observations for a service ("" = all);
// the scenario id comes from ports.ContextWithScenario.
func (q Queries) Observations(ctx context.Context, service string, _ ports.TimeRange) ([]domain.Observation, error) {
	sc, err := q.Src.Scenario(ctx, ports.ScenarioFrom(ctx))
	if err != nil {
		return nil, err
	}
	var out []domain.Observation
	for _, o := range sc.Observations {
		if service == "" || o.Service == service {
			out = append(out, o)
		}
	}
	return out, nil
}

func (Queries) Query(context.Context, string, ports.TimeRange) ([]ports.Sample, error) {
	return nil, ErrNoFixtureData
}

func (Queries) Logs(context.Context, string, ports.TimeRange, int) ([]ports.LogLine, error) {
	return nil, ErrNoFixtureData
}

func (Queries) Trace(context.Context, string) ([]ports.Span, error) { return nil, ErrNoFixtureData }

// Changes serves ports.ChangeEvents from the scenario's recorded changes (scenario id from
// ports.ContextWithScenario); objectName "" returns every change in the range.
func (q Queries) Changes(ctx context.Context, r ports.TimeRange, objectName string) ([]ports.Change, error) {
	sc, err := q.Src.Scenario(ctx, ports.ScenarioFrom(ctx))
	if err != nil {
		return nil, err
	}
	var out []ports.Change
	for _, c := range sc.Changes {
		if objectName != "" && c.ObjectName != objectName {
			continue
		}
		if (!r.Start.IsZero() && c.At.Before(r.Start)) || (!r.End.IsZero() && c.At.After(r.End)) {
			continue
		}
		out = append(out, c)
	}
	return out, nil
}

var (
	_ ports.MetricsQuery = Queries{}
	_ ports.LogQuery     = Queries{}
	_ ports.TraceQuery   = Queries{}
	_ ports.ChangeEvents = Queries{}
)
