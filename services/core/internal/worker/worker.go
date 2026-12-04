// Package worker runs the leader-elected outbox relay and approval-timeout sweep.
package worker

import (
	"context"
	"log/slog"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/app"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/telemetry"
)

const leaseName = "worker-leader"

type Worker struct {
	Svc      *app.Service
	Store    ports.Store
	Instance string
	Metrics  *telemetry.Metrics
	Log      *slog.Logger
	Tick     time.Duration // default 1s
	LeaseTTL time.Duration // default 10s
	// Probe checks the telemetry path (nil = skip). Transitions are recorded as history events.
	Probe func(ctx context.Context) error
}

// outboxStats is implemented by stores that can report queue depth and age.
type outboxStats interface {
	OutboxStats(ctx context.Context) (int, time.Duration, error)
}

// Run blocks until ctx is cancelled. Only the lease holder processes work, so two
// workers never double-handle; handlers are idempotent regardless.
func (w *Worker) Run(ctx context.Context) {
	tick, ttl := w.Tick, w.LeaseTTL
	if tick <= 0 {
		tick = time.Second
	}
	if ttl <= 0 {
		ttl = 10 * time.Second
	}
	t := time.NewTicker(tick)
	defer t.Stop()
	leader := false
	var lastSweep, lastProbe time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if w.Metrics != nil {
			w.Metrics.Heartbeat.SetToCurrentTime()
		}
		w.observe(ctx, &lastProbe)
		ok, err := w.Store.AcquireLease(ctx, leaseName, w.Instance, ttl)
		if err != nil {
			w.Log.WarnContext(ctx, "lease", "err", err)
			ok = false
		}
		if ok != leader {
			w.Log.InfoContext(ctx, "leadership changed", "leader", ok)
			leader = ok
		}
		if !leader {
			continue
		}
		if n, err := w.Svc.ProcessOutbox(ctx, 20); err != nil {
			w.Log.WarnContext(ctx, "outbox", "err", err)
		} else if n > 0 {
			w.Log.InfoContext(ctx, "outbox processed", "n", n)
		}
		if time.Since(lastSweep) >= 5*time.Second {
			lastSweep = time.Now()
			if _, err := w.Svc.SweepApprovals(ctx); err != nil {
				w.Log.WarnContext(ctx, "sweep", "err", err)
			}
		}
	}
}

// observe refreshes queue gauges and the telemetry-path state every few seconds.
func (w *Worker) observe(ctx context.Context, last *time.Time) {
	if time.Since(*last) < 5*time.Second {
		return
	}
	*last = time.Now()
	if st, ok := w.Store.(outboxStats); ok && w.Metrics != nil {
		if n, age, err := st.OutboxStats(ctx); err == nil {
			w.Metrics.QueueDepth.Set(float64(n))
			w.Metrics.QueueAge.Set(age.Seconds())
		}
	}
	if w.Probe == nil {
		return
	}
	pctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	err := w.Probe(pctx)
	detail := ""
	if err != nil {
		detail = err.Error()
	}
	if w.Metrics != nil {
		v := 1.0
		if err != nil {
			v = 0
		}
		w.Metrics.TelemetryUp.Set(v)
	}
	if changed, herr := w.Svc.NoteTelemetry(ctx, err == nil, detail); herr != nil {
		w.Log.WarnContext(ctx, "telemetry state", "err", herr)
	} else if changed {
		w.Log.WarnContext(ctx, "telemetry path state changed", "up", err == nil, "detail", detail)
	}
}
