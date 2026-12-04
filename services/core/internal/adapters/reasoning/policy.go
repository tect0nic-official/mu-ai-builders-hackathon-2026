package reasoning

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/guard"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

type agentFile struct {
	Autonomy struct {
		Default string `yaml:"default"`
	} `yaml:"autonomy"`
	Tools struct {
		Read    []string `yaml:"read"`
		Propose []string `yaml:"propose"`
		Write   []string `yaml:"write"`
	} `yaml:"tools"`
	Budgets struct {
		MaxAgentSteps     int `yaml:"max_agent_steps"`
		MaxIdenticalPlans int `yaml:"max_identical_plans"`
	} `yaml:"budgets"`
}

// LoadPolicy reads the guardrail policy (tool allowlist, budgets, human-set
// autonomy) from agent.yaml. Model output never contributes to it.
func LoadPolicy(path string) (guard.Policy, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return guard.Policy{}, err
	}
	var f agentFile
	if err := yaml.Unmarshal(b, &f); err != nil {
		return guard.Policy{}, fmt.Errorf("agent policy: %w", err)
	}
	a := domain.Autonomy(f.Autonomy.Default)
	if !a.Valid() {
		return guard.Policy{}, fmt.Errorf("agent policy: autonomy.default %q invalid", f.Autonomy.Default)
	}
	p := guard.Policy{MaxAgentSteps: f.Budgets.MaxAgentSteps, MaxIdenticalPlans: f.Budgets.MaxIdenticalPlans, Autonomy: a}
	p.AllowedActions = append(append(append(p.AllowedActions, f.Tools.Read...), f.Tools.Propose...), f.Tools.Write...)
	if len(p.AllowedActions) == 0 {
		return guard.Policy{}, fmt.Errorf("agent policy: empty tool allowlist")
	}
	return p, nil
}
