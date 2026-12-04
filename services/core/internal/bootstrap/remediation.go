package bootstrap

import (
	"path/filepath"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/fixture"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/remediation/gitpr"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/remediation/sim"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/app"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/config"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// NewRemediation builds the adapter chosen by REMEDIATION_ADAPTER (sim | gitpr) plus the Saga policy.
// Only gitpr provides the Git port the Saga needs.
func NewRemediation(env config.Env, src *fixture.Source) (ports.Remediation, ports.GitOps, app.SagaConfig, error) {
	sg, err := config.LoadSaga(filepath.Join(env.ConfigDir, "saga.yaml"))
	if err != nil {
		return nil, nil, app.SagaConfig{}, err
	}
	cfg := app.SagaConfig{Windows: sg.SyncWindows(), VerifyWindow: sg.VerifyWindow(), SyncInterval: sg.SyncInterval()}
	s := sim.New(src)
	if env.RemediationAdapter != "gitpr" {
		return s, nil, cfg, nil
	}
	g, err := gitpr.New(src, env.GitOpsRepoDir, s)
	if err != nil {
		return nil, nil, cfg, err
	}
	return g.WithBulkhead(env.BulkheadMax), g, cfg, nil
}
