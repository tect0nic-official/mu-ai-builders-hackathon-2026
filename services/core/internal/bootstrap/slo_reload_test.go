package bootstrap_test

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/bootstrap"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/config"
)

func TestHotReloadAppliesEditedSLOFile(t *testing.T) {
	t.Setenv("REASONING_ADAPTER", "rules")
	dir := t.TempDir()
	for _, f := range []string{"slo.yaml", "agent.yaml"} {
		b, err := os.ReadFile(filepath.Join("../../config", f))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, f), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rt, err := bootstrap.Build(context.Background(), config.Env{Store: "memory", ConfigDir: dir, FixturesDir: fixturesDir, TelemetryAdapter: "fixture", NotifyAdapter: "none", InstanceID: "t"}, "api", slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	ctx := context.Background()
	path := filepath.Join(dir, "slo.yaml")
	b, _ := os.ReadFile(path)
	edited := strings.Replace(string(b), "objective: 0.999", "objective: 0.99", 1)
	if edited == string(b) {
		t.Fatal("fixture edit did not apply")
	}
	if err := os.WriteFile(path, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := rt.ReloadSLO(ctx, path); err != nil {
		t.Fatal(err)
	}
	if a := rt.Svc.ActiveSLO(ctx); a.Objective != 0.99 || a.Version != 1 || a.UpdatedBy != "config-file" {
		t.Fatalf("active %+v", a)
	}
	if err := rt.ReloadSLO(ctx, path); err != nil || rt.Svc.ActiveSLO(ctx).Version != 1 { // unchanged file: no new version
		t.Fatalf("reload of unchanged file bumped version: %v", err)
	}
	// an invalid edit is rejected and the active SLO is kept
	if err := os.WriteFile(path, []byte(strings.Replace(string(b), "objective: 0.999", "objective: 7", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := rt.ReloadSLO(ctx, path); err == nil || rt.Svc.ActiveSLO(ctx).Objective != 0.99 {
		t.Fatalf("invalid file must be rejected: %v", err)
	}
	// revert to the original objective: applied again despite the earlier identical-content key
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := rt.ReloadSLO(ctx, path); err != nil || rt.Svc.ActiveSLO(ctx).Objective != 0.999 {
		t.Fatalf("revert not applied: %v %+v", err, rt.Svc.ActiveSLO(ctx))
	}
}
