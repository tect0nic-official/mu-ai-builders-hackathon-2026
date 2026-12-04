// Package testsupport holds fixture and config helpers shared by reasoning tests.
package testsupport

import (
	"context"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/fixture"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/guard"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/rules"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/config"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

func RepoRoot() string {
	_, f, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(f), "..", "..", "..", "..", "..", "..")
}

func CoreConfig() string { return filepath.Join(RepoRoot(), "services", "core", "config") }

func SafetyPolicy(t testing.TB) domain.SafetyPolicy {
	t.Helper()
	s, err := config.LoadSLO(filepath.Join(CoreConfig(), "slo.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return s.SafetyPolicy()
}

// GuardPolicy builds the guard policy from agent.yaml.
func GuardPolicy(t testing.TB) guard.Policy {
	t.Helper()
	p, err := reasoning.LoadPolicy(filepath.Join(CoreConfig(), "agent.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func Provider(sc *fixture.Scenario, service string, pol domain.SafetyPolicy) rules.ContextProvider {
	return func(context.Context, domain.Incident) (domain.AttributionInput, error) {
		return sc.AttributionInput(service, pol), nil
	}
}
