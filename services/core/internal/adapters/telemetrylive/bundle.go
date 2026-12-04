package telemetrylive

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// Bundle groups the three query ports plus a health probe, so the adapter choice
// (fixture or live) is a single config switch.
type Bundle struct {
	Metrics ports.MetricsQuery
	Logs    ports.LogQuery
	Traces  ports.TraceQuery
	Mode    string // fixture | live
	// Health returns nil when every backend answers; otherwise an error naming the failing ones.
	Health func(ctx context.Context) error
}

// HealthOf combines named readiness probes into one health check naming every failing backend.
func HealthOf(names []string, probes []func(context.Context) error) func(context.Context) error {
	return func(ctx context.Context) error {
		var bad []string
		for i, f := range probes {
			if err := f(ctx); err != nil {
				bad = append(bad, fmt.Sprintf("%s: %v", names[i], err))
			}
		}
		if len(bad) > 0 {
			return errors.New(strings.Join(bad, "; "))
		}
		return nil
	}
}

// NewLive builds the all-live bundle from three base URLs.
func NewLive(prom, loki, tempo string, base Options) *Bundle {
	with := func(u string) Options { o := base; o.BaseURL = u; return o }
	p, l, t := NewPrometheus(with(prom)), NewLoki(with(loki)), NewTempo(with(tempo))
	return &Bundle{Metrics: p, Logs: l, Traces: t, Mode: "live",
		Health: HealthOf([]string{"prometheus", "loki", "tempo"}, []func(context.Context) error{p.Ready, l.Ready, t.Ready})}
}
