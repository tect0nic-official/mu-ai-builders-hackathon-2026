// Package bootstrap wires config, adapters and use cases for cmd/api, cmd/worker and cmd/seed.
package bootstrap

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/fixture"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/memstore"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/postgres"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoningstub"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/remediation/sim"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/app"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/config"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/telemetry"
)

type Runtime struct {
	Env     config.Env
	Svc     *app.Service
	Store   ports.Store
	SLO     *config.SLO
	Metrics *telemetry.Metrics
	Log     *slog.Logger
	Close   func()
}

type clock struct{}

func (clock) Now() time.Time { return time.Now().UTC() }

// reasoning is the factory seam: the rules/llm/fault adapters replace the stub here.
func reasoning(env config.Env) ports.Reasoning { return reasoningstub.Stub{} }

func Build(ctx context.Context, env config.Env, service string, log *slog.Logger) (*Runtime, error) {
	slo, err := config.LoadSLO(filepath.Join(env.ConfigDir, "slo.yaml"))
	if err != nil {
		return nil, err
	}
	agent, err := config.LoadAgent(filepath.Join(env.ConfigDir, "agent.yaml"))
	if err != nil {
		return nil, err
	}
	rules, err := slo.ExclusionRules()
	if err != nil {
		return nil, err
	}
	pol := app.Policy{Services: map[string]domain.ServiceSLO{}, Rules: rules, Tiers: slo.Tiers(), Safety: slo.SafetyPolicy(), Recovery: agent.RecoveryPolicy(),
		ApprovalTimeout: agent.ApprovalTimeout(), DefaultAutonomy: autonomy(agent.Autonomy.Default)}
	if agent.Reasoning.LLM.TimeoutSeconds > 0 {
		pol.ReasoningTimout = time.Duration(agent.Reasoning.LLM.TimeoutSeconds) * time.Second
	}
	for n := range slo.Services {
		sv, _ := slo.Service(n)
		pol.Services[n] = sv
	}
	var store ports.Store
	closeFn := func() {}
	if env.Store == "memory" {
		store = memstore.New(clock{})
	} else {
		pg, err := postgres.Open(ctx, env.DatabaseURL, clock{})
		if err != nil {
			return nil, fmt.Errorf("postgres: %w", err)
		}
		store, closeFn = pg, pg.Close
	}
	src := fixture.NewSource(env.FixturesDir)
	m := telemetry.NewMetrics(env.InstanceID)
	svc, err := app.New(app.Deps{Store: store, Scenarios: src, Reasoning: reasoning(env), Remediation: sim.New(src), Clock: clock{}, Policy: pol,
		InstanceID: env.InstanceID, Instrument: telemetry.NewInstr(m), Log: log})
	if err != nil {
		closeFn()
		return nil, err
	}
	return &Runtime{Env: env, Svc: svc, Store: store, SLO: slo, Metrics: m, Log: log, Close: closeFn}, nil
}

func autonomy(s string) domain.Autonomy { return domain.Autonomy(s) }
