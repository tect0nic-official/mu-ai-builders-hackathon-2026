package bootstrap

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/app"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/config"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

// SLOReloadInterval is how often slo.yaml's mtime is polled (no fsnotify dependency).
const SLOReloadInterval = 5 * time.Second

// WatchSLO polls config/slo.yaml and applies a changed objective, window or ladder as a new SLO
// version (same path as PUT /slo). The idempotency key is derived from the file content, so every
// replica polling the same edit (at the same active version) converges on one new version.
func (rt *Runtime) WatchSLO(ctx context.Context, interval time.Duration) {
	path := filepath.Join(rt.Env.ConfigDir, "slo.yaml")
	if interval <= 0 {
		interval = SLOReloadInterval
	}
	last := mtime(path)
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if m := mtime(path); !m.IsZero() && !m.Equal(last) {
			last = m
			if err := rt.ReloadSLO(ctx, path); err != nil {
				rt.Log.Warn("slo hot reload rejected", "err", err)
			}
		}
	}
}

// ReloadSLO reads the file once and applies it. An invalid file is rejected and the active SLO kept.
func (rt *Runtime) ReloadSLO(ctx context.Context, path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	slo, err := config.LoadSLO(path)
	if err != nil {
		return err
	}
	edge := counterService(slo)
	sv, ok := slo.Service(edge)
	if !ok {
		return nil
	}
	req := app.SLOReq{Objective: &sv.Objective, WindowDays: &sv.WindowDays}
	for _, t := range slo.Tiers() {
		req.Ladder = append(req.Ladder, domain.TierSpec{Tier: t.Tier, Long: domain.FormatDuration(t.Long), Short: domain.FormatDuration(t.Short), Factor: t.Factor, Action: t.Action})
	}
	sum := sha256.Sum256(raw)
	key := fmt.Sprintf("cfg-%s-v%d", hex.EncodeToString(sum[:8]), rt.Svc.ActiveSLO(ctx).Version)
	_, err = rt.Svc.SetSLO(ctx, app.Actor{Name: "config-file", Role: "admin"}, key, "", req)
	if err == nil {
		rt.Log.Info("slo hot reload applied", "objective", sv.Objective)
	}
	return err
}

func mtime(path string) time.Time {
	st, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	return st.ModTime()
}
