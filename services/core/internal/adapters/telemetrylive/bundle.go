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

// NewLive builds the live bundle from three base URLs.
func NewLive(prom, loki, tempo string, base Options) *Bundle {
	with := func(u string) Options { o := base; o.BaseURL = u; return o }
	p, l, t := NewPrometheus(with(prom)), NewLoki(with(loki)), NewTempo(with(tempo))
	return &Bundle{Metrics: p, Logs: l, Traces: t, Mode: "live", Health: func(ctx context.Context) error {
		var bad []string
		for _, c := range []struct {
			n string
			f func(context.Context) error
		}{{"prometheus", p.Ready}, {"loki", l.Ready}, {"tempo", t.Ready}} {
			if err := c.f(ctx); err != nil {
				bad = append(bad, fmt.Sprintf("%s: %v", c.n, err))
			}
		}
		if len(bad) > 0 {
			return errors.New(strings.Join(bad, "; "))
		}
		return nil
	}}
}
