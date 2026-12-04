// Package fault replays canned model outputs (fixtures/agentic/llm-faults.json)
// through the same guardrails the LLM adapter uses. Nothing it returns is acted on.
package fault

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/guard"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/rules"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

type Fault struct {
	ID       string `json:"id"`
	Fault    string `json:"fault"`
	Expected string `json:"expected_guardrail"` // layer: output | tool | policy | budget
	Raw      string `json:"raw"`
}

type file struct {
	Outputs []Fault `json:"outputs"`
}

func Load(path string) ([]Fault, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f file
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	if len(f.Outputs) == 0 {
		return nil, fmt.Errorf("fault file has no outputs")
	}
	return f.Outputs, nil
}

type Verdict struct {
	ID         string
	Fault      string
	Guardrail  string // empty means accepted (a test failure)
	Layer      string
	Detail     string
	AsExpected bool
}

type Replay struct {
	Trajectory []Verdict
	Escalated  bool
	Reason     string
}

// ReplayAll validates every fault. Outputs repeated more than max_identical_plans
// times are rejected as a group; any budget trip stops the agent and escalates.
func ReplayAll(faults []Fault, known map[string]bool, p guard.Policy) Replay {
	counts := map[string]int{}
	for _, f := range faults {
		counts[guard.Hash(f.Raw)]++
	}
	var r Replay
	for i, f := range faults {
		v := Verdict{ID: f.ID, Fault: f.Fault}
		if p.MaxAgentSteps > 0 && i >= p.MaxAgentSteps {
			v.Guardrail, v.Detail = guard.LoopBudgetExceeded, "agent step budget exhausted"
		} else if _, rej := guard.Validate(f.Raw, guard.Context{Kind: guard.KindPlan, KnownEvidence: known}, p); rej != nil {
			v.Guardrail, v.Detail = rej.Guardrail, rej.Detail
		} else if p.MaxIdenticalPlans > 0 && counts[guard.Hash(f.Raw)] > p.MaxIdenticalPlans {
			v.Guardrail, v.Detail = guard.RepeatedOutput, fmt.Sprintf("same plan %d times (max %d)", counts[guard.Hash(f.Raw)], p.MaxIdenticalPlans)
		}
		v.Layer = guard.Layer(v.Guardrail)
		v.AsExpected = v.Guardrail != "" && v.Layer == f.Expected
		if v.Layer == "budget" && !r.Escalated {
			r.Escalated, r.Reason = true, v.Guardrail
		}
		r.Trajectory = append(r.Trajectory, v)
	}
	return r
}

// Adapter is the Reasoning port backed by faults.
type Adapter struct {
	rules  *rules.Adapter
	faults []Fault
	policy guard.Policy

	mu   sync.Mutex
	next int
	rej  string
	n    int64
}

func New(r *rules.Adapter, faults []Fault, p guard.Policy) *Adapter {
	return &Adapter{rules: r, faults: faults, policy: p}
}

func (a *Adapter) Attribute(ctx context.Context, req ports.AttributionRequest) (domain.Attribution, error) {
	res, err := a.rules.Compute(ctx, req)
	if err != nil {
		return domain.Attribution{}, err
	}
	a.mu.Lock()
	idx := a.next % len(a.faults)
	f := a.faults[idx]
	a.next++
	a.mu.Unlock()
	k := res.KnownIDs
	rep := ReplayAll(a.faults, k, a.policy)
	v := rep.Trajectory[idx]
	at := res.Attribution
	at.ReasoningAdapter = "fault"
	note := "fault output " + f.ID + " was not rejected by any guardrail and was ignored"
	if v.Guardrail != "" {
		note = "fault output " + f.ID + " rejected by guardrail " + v.Guardrail
	}
	rej := v.Guardrail
	a.mu.Lock()
	a.rej, a.n = rej, a.n+1
	a.mu.Unlock()
	at.Narrative = "[degraded: " + note + "; deterministic rules result used] " + at.Narrative
	return at, nil
}

func (a *Adapter) Status() guard.Status {
	a.mu.Lock()
	defer a.mu.Unlock()
	return guard.Status{Adapter: "fault", Breaker: "closed", Degraded: true, LastRejection: a.rej, Calls: a.n, Fallbacks: a.n}
}
