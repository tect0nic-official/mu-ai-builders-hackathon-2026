// Package bootstrap wires config, adapters and use cases for cmd/api, cmd/worker and cmd/seed.
package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/fixture"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/memstore"
	notifygithub "github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/notify/github"
	notifylog "github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/notify/log"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/postgres"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/rules"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/telemetrylive"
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
	// Telemetry is the query path chosen by TELEMETRY_ADAPTER (fixture|live); Health probes it plus the collector.
	Telemetry *telemetrylive.Bundle
	// Fallbacks lists live ports currently served from fixtures (readyz degraded while non-empty).
	Fallbacks *telemetrylive.Fallbacks
	scenarios ports.ScenarioSource
	Log       *slog.Logger
	Close     func()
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
		FaultsPath: filepath.Join(env.FixturesDir, "..", "agentic", "llm-faults.json"),
		ReplayDir:  filepath.Join(env.FixturesDir, "..", "llm-recordings")})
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
		LadderAssume: slo.LadderAssumption(), RecurrenceWindow: slo.RecurrenceWindow(), ApprovalTimeout: agent.ApprovalTimeout(), ConfidenceProb: agent.Learning.ConfidenceProbability, DefaultAutonomy: autonomy(agent.Autonomy.Default), MaxAutonomy: agent.MaxAutonomy(), Budgets: agent.AgentBudgets()}
	pol.Verification = slo.VerificationPolicy()
	pol.ExecutionMode = env.ExecutionMode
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
	tw := newTelemetryWiring(env, src)
	ra, err := NewReasoning(env, agent.Reasoning.Adapter, src, pol.Safety)
	if err != nil {
		closeFn()
		return nil, err
	}
	rem, git, sagaCfg, err := NewRemediation(env, src)
	if err != nil {
		closeFn()
		return nil, err
	}
	var notifier ports.Notification
	if env.NotifyAdapter != "none" {
		notifier = NewNotifier(env, log)
	}
	deps := app.Deps{Notifier: notifier, ReasoningStatus: ReasoningStatus(ra), Store: store, Scenarios: tw.Scenarios, Reasoning: ra, Remediation: rem, Clock: clock{}, Policy: pol,
		InstanceID: env.InstanceID, Instrument: telemetry.NewInstr(m), Log: log, Git: git, Saga: sagaCfg}
	if err := WithFaultScenario(&deps, env, src, pol.Safety); err != nil {
		log.Warn("scenario R fault adapter unavailable", "err", err)
	}
	svc, err := app.New(deps)
	if err != nil {
		closeFn()
		return nil, err
	}
	tw.Fallbacks.OnFallback = func(port, reason string) { // history event telemetry_fallback {port, reason}
		_ = svc.RecordTelemetryFallback(context.WithoutCancel(ctx), port, reason)
	}
	return &Runtime{Env: env, Svc: svc, Fallbacks: tw.Fallbacks, scenarios: tw.Scenarios, Store: store, SLO: slo, Metrics: m, Log: log, Close: closeFn, Telemetry: tw.Bundle}, nil
}

// NewNotifier builds the Notification adapter chosen by NOTIFY_ADAPTER / NOTIFY_WEBHOOK_URL.
func NewNotifier(env config.Env, log *slog.Logger) ports.Notification {
	if env.NotifyAdapter == "github" {
		return notifygithub.New(notifygithub.Options{Repo: env.GithubIssueRepo, Token: env.PATToken, Log: log})
	}
	return notifylog.New(notifylog.Options{Log: log, WebhookURL: env.NotifyWebhookURL, MaxConcurrent: env.BulkheadMax, RetryRatio: float64(env.RetryBudgetPercent) / 100})
}

// TelemetryProbe checks the whole telemetry path: live backends (live mode) and the
// Collector's OTLP port (when an endpoint is configured).
func (rt *Runtime) TelemetryProbe(ctx context.Context) error {
	var bad []string
	if err := rt.Telemetry.Health(ctx); err != nil {
		bad = append(bad, err.Error())
	}
	if rt.Env.OTLPEndpoint != "" && !telemetry.DialOK(rt.Env.OTLPEndpoint) {
		bad = append(bad, "otel-collector unreachable")
	}
	if len(bad) > 0 {
		return errors.New(strings.Join(bad, "; "))
	}
	return nil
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

// Scenarios is the scenario source as wired (fixture, or fixture with live telemetry swapped in per port).
func (rt *Runtime) Scenarios() ports.ScenarioSource { return rt.scenarios }
