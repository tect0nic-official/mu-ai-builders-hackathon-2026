package fault

import (
	"context"
	"encoding/json"
	"sort"
	"strings"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/guard"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/rules"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// templateIDs are the evidence ids the canned outputs cite. They are placeholders: before replay each
// is bound, in order, to a real evidence id of the incident under test, so renamed ids still validate.
// Ids that are not placeholders (the fabricated ones) are left alone and must stay unknown.
var templateIDs = []string{"MET-A4", "LOG-A1", "SPN-A3", "CFG-014"}

func bind(raw string, known map[string]bool) string {
	ids := make([]string, 0, len(known))
	for id := range known {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for i, t := range templateIDs {
		if i < len(ids) {
			raw = strings.ReplaceAll(raw, `"`+t+`"`, `"`+ids[i]+`"`)
		}
	}
	return raw
}

// Forced is the Reasoning the platform uses for a fixture scenario that forces the fault adapter
// (scenario R). Every canned model output is replayed through the guardrails; the attribution is
// always the deterministic rules result, never anything the model said.
type Forced struct {
	rules  *rules.Adapter
	faults []Fault
	policy guard.Policy
}

func NewForced(r *rules.Adapter, faults []Fault, p guard.Policy) *Forced {
	return &Forced{rules: r, faults: faults, policy: p}
}

func (f *Forced) Attribute(ctx context.Context, req ports.AttributionRequest) (domain.Attribution, error) {
	at, _, err := f.AttributeGuarded(ctx, req)
	return at, err
}

func (f *Forced) AttributeGuarded(ctx context.Context, req ports.AttributionRequest) (domain.Attribution, []ports.GuardRejection, error) {
	res, err := f.rules.Compute(ctx, req)
	if err != nil {
		return domain.Attribution{}, nil, err
	}
	var rej []ports.GuardRejection
	for _, ft := range f.faults {
		if ft.Fault == "repeated_plan" { // judged by the agent loop's repeat guard, not here
			continue
		}
		raw := bind(ft.Raw, res.KnownIDs)
		_, r := guard.Validate(raw, guard.Context{Kind: guard.KindPlan, KnownEvidence: res.KnownIDs}, f.policy)
		if r == nil { // would have been accepted: surface it as a failure of the guardrails
			rej = append(rej, ports.GuardRejection{Fault: ft.ID, Guard: "accepted", Layer: "none", Reason: "no guardrail rejected " + ft.Fault})
			continue
		}
		rej = append(rej, ports.GuardRejection{Fault: ft.ID, Guard: r.Guardrail, Layer: guard.Layer(r.Guardrail), Reason: r.Detail})
	}
	at := res.Attribution
	at.ReasoningAdapter = "fault"
	at.Narrative = "[degraded: faulty model outputs rejected by guardrails; deterministic rules result used] " + at.Narrative
	return at, rej, nil
}

// AgentModel is the faulty agent model: it proposes the same plan forever.
type AgentModel struct{}

func (AgentModel) Next(context.Context, ports.AgentTurn) (ports.AgentDecision, error) {
	return ports.AgentDecision{Tool: domain.ToolProposePlan, Args: json.RawMessage(`{}`)}, nil
}
