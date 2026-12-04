package bootstrap

import (
	"errors"
	"io/fs"
	"path/filepath"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/fixture"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/fault"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/rules"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/app"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/config"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

// WithFaultScenario installs the fault reasoning and agent model that fixture scenarios declaring
// reasoning_adapter "fault" (scenario R) are forced onto. No other scenario uses them.
func WithFaultScenario(d *app.Deps, env config.Env, src *fixture.Source, safety domain.SafetyPolicy) error {
	pol, err := reasoning.LoadPolicy(filepath.Join(env.ConfigDir, "agent.yaml"))
	if err != nil {
		return err
	}
	faults, err := fault.Load(filepath.Join(env.FixturesDir, "..", "agentic", "llm-faults.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil // fixture set without the agentic dir: scenario R falls back to normal reasoning
	}
	if err != nil {
		return err
	}
	d.FaultReasoning = fault.NewForced(rules.New(ContextProvider(src, safety)), faults, pol)
	d.FaultAgent = fault.AgentModel{}
	return nil
}
