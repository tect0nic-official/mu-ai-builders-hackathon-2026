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
	var lastSweep time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if w.Metrics != nil {
			w.Metrics.Heartbeat.SetToCurrentTime()
		}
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
