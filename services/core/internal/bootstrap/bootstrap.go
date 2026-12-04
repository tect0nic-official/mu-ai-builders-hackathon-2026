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
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/rules"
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

// ContextProvider feeds the reasoning adapters the incident's scenario telemetry and safety policy.
func ContextProvider(src *fixture.Source, safety domain.SafetyPolicy) rules.ContextProvider {
	return func(ctx context.Context, inc domain.Incident) (domain.AttributionInput, error) {
		return src.AttributionInput(ctx, inc.Scenario, inc.Service, safety)
	}
}

// ReasoningStatus adapts a reasoning adapter's health to the app snapshot.
func ReasoningStatus(a reasoning.Adapter) func() app.ReasoningStatus {
	return func() app.ReasoningStatus {
		st := a.Status()
		out := app.ReasoningStatus{Adapter: st.Adapter, BreakerCode: st.BreakerCode, Degraded: st.Degraded, Fallbacks: st.Fallbacks, LastRejection: st.LastRejection, Disagreements: st.Disagreements, LastDisagreement: st.LastDisagreement, Providers: map[string]int{}}
		for _, p := range st.Providers {
			out.Providers[p.Name] = p.BreakerCode
		}
		return out
	}
}

// NewReasoning builds the adapter chosen by REASONING_ADAPTER (default from agent.yaml).
func NewReasoning(env config.Env, agentAdapter string, src *fixture.Source, safety domain.SafetyPolicy) (reasoning.Adapter, error) {
	pol, err := reasoning.LoadPolicy(filepath.Join(env.ConfigDir, "agent.yaml"))
	if err != nil {
		return nil, err
	}
	cfg := reasoning.ConfigFromEnv(reasoning.Config{Adapter: agentAdapter, Provider: ContextProvider(src, safety), Policy: pol,
		FaultsPath: filepath.Join(env.FixturesDir, "..", "agentic", "llm-faults.json")})
	return reasoning.New(cfg)
}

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
	if cc, ok := slo.CounterSLO(counterService(slo)); ok {
		pol.Counters = cc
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
	ra, err := NewReasoning(env, agent.Reasoning.Adapter, src, pol.Safety)
	if err != nil {
		closeFn()
		return nil, err
	}
	svc, err := app.New(app.Deps{ReasoningStatus: ReasoningStatus(ra), Store: store, Scenarios: src, Reasoning: ra, Remediation: sim.New(src), Clock: clock{}, Policy: pol,
		InstanceID: env.InstanceID, Instrument: telemetry.NewInstr(m), Log: log})
	if err != nil {
		closeFn()
		return nil, err
	}
	return &Runtime{Env: env, Svc: svc, Store: store, SLO: slo, Metrics: m, Log: log, Close: closeFn}, nil
}

func autonomy(s string) domain.Autonomy { return domain.Autonomy(s) }

// counterService picks the edge-path service the counter SLOs apply to.
func counterService(slo *config.SLO) string {
	best := ""
	for n, sv := range slo.Services {
		if sv.EdgePath && (best == "" || n < best) {
			best = n
		}
	}
	return best
}
