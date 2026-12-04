package telemetrylive

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// Prometheus implements ports.MetricsQuery over /api/v1/query_range (PromQL).
type Prometheus struct{ c *client }

func NewPrometheus(o Options) *Prometheus {
	if o.Name == "" {
		o.Name = "prometheus"
	}
	return &Prometheus{c: newClient(o)}
}

// Query runs a PromQL range query. Results are capped at MaxItems samples.
func (p *Prometheus) Query(ctx context.Context, expr string, r ports.TimeRange) ([]ports.Sample, error) {
	if expr == "" || !r.End.After(r.Start) {
		return nil, fmt.Errorf("%w: empty expression or empty range", ErrMalformed)
	}
	q := url.Values{"query": {expr}, "start": {ts(r.Start)}, "end": {ts(r.End)}, "step": {strconv.Itoa(int(stepFor(r.Start, r.End, 15*time.Second, 500).Seconds()))}}
	var resp struct {
		Status string `json:"status"`
		Data   struct {
			ResultType string `json:"resultType"`
			Result     []struct {
				Metric map[string]string `json:"metric"`
				Values [][2]any          `json:"values"`
			} `json:"result"`
		} `json:"data"`
	}
	if err := p.c.get(ctx, "/api/v1/query_range", q, &resp); err != nil {
		return nil, err
	}
	if resp.Status != "success" || resp.Data.ResultType != "matrix" {
		return nil, fmt.Errorf("%w: status=%q type=%q", ErrMalformed, resp.Status, resp.Data.ResultType)
	}
	var out []ports.Sample
	for _, s := range resp.Data.Result {
		for _, v := range s.Values {
			t, ok1 := v[0].(float64)
			vs, ok2 := v[1].(string)
			f, err := strconv.ParseFloat(vs, 64)
			if !ok1 || !ok2 || err != nil {
				return nil, fmt.Errorf("%w: bad sample", ErrMalformed)
			}
			if len(out) >= p.c.o.MaxItems {
				return out, nil
			}
			sec := int64(t)
			out = append(out, ports.Sample{Name: s.Metric["__name__"], Labels: s.Metric, Value: f, At: time.Unix(sec, int64((t-float64(sec))*1e9)).UTC()})
		}
	}
	return out, nil
}

// Observations: Prometheus holds aggregates, not per-request rows. Inventing rows
// from counters would fabricate evidence, so this path reports ErrUnsupported and the
// caller records an evidence gap (per-request rows come from the trace path or fixtures).
func (p *Prometheus) Observations(context.Context, string, ports.TimeRange) ([]domain.Observation, error) {
	return nil, fmt.Errorf("%w: prometheus has aggregates only", ErrUnsupported)
}

// Ready probes /-/ready.
func (p *Prometheus) Ready(ctx context.Context) error { return p.c.get(ctx, "/-/ready", nil, nil) }

func (p *Prometheus) BreakerOpen() bool { return p.c.BreakerOpen() }

func ts(t time.Time) string { return strconv.FormatFloat(float64(t.UnixNano())/1e9, 'f', 3, 64) }
