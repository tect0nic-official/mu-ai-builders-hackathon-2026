package domain

import "fmt"

// LadderOrder is the R4 recovery ladder, least to most invasive.
var LadderOrder = []ActionKind{ActRetryBackoff, ActRefresh, ActCircuitBreak, ActFallBack, ActRollBack, ActQuarantine, ActEscalate}

// Traits classify an action kind.
type Traits struct {
	Idempotent bool
	Reversible bool
	Blast      BlastLevel
}

var traits = map[ActionKind]Traits{
	ActRetryBackoff: {true, true, BlastLow},
	ActRefresh:      {true, true, BlastLow},
	ActCircuitBreak: {true, true, BlastMedium},
	ActFallBack:     {true, true, BlastMedium},
	ActRollBack:     {false, true, BlastHigh},
	ActQuarantine:   {false, true, BlastHigh},
	ActEscalate:     {true, true, BlastLow},
	ActShedLoad:     {true, true, BlastMedium},
}

// ClassifyAction returns the classification for kind.
func ClassifyAction(k ActionKind) (Traits, bool) { t, ok := traits[k]; return t, ok }

// RecoveryPolicy maps action kinds to the autonomy level at which they may run
// unattended (from agent.yaml autonomy.per_action). Unlisted kinds default to L2.
type RecoveryPolicy struct {
	PerAction map[ActionKind]Autonomy
}

// RequiredAutonomy is the level needed to execute k without a human.
func (p RecoveryPolicy) RequiredAutonomy(k ActionKind) Autonomy {
	if k == ActEscalate {
		return L0
	}
	if a, ok := p.PerAction[k]; ok && a.Valid() {
		return a
	}
	return L2
}

// NewAction builds a classified action. Approval is required unless the action is
// idempotent, reversible, low/medium blast and configured at L3 (or is escalate).
func (p RecoveryPolicy) NewAction(id string, k ActionKind, target string) (Action, error) {
	t, ok := traits[k]
	if !ok {
		return Action{}, &ValidationError{Fields: map[string]string{"kind": "unknown action kind " + string(k)}}
	}
	req := k != ActEscalate && (!t.Idempotent || !t.Reversible || t.Blast == BlastHigh || p.RequiredAutonomy(k) != L3)
	return Action{ID: id, Kind: k, Target: target, Idempotent: t.Idempotent, Reversible: t.Reversible,
		BlastRadius: t.Blast, RequiresApproval: req, State: ActionProposed}, nil
}

// NextRung returns the rung after `after` ("" = first), skipping rungs in skip.
func NextRung(after ActionKind, skip map[ActionKind]bool) (ActionKind, bool) {
	start := 0
	if after != "" {
		for i, k := range LadderOrder {
			if k == after {
				start = i + 1
				break
			}
		}
	}
	for _, k := range LadderOrder[start:] {
		if !skip[k] {
			return k, true
		}
	}
	return "", false
}

// BuildPlan assembles the full ladder for target; rungs listed in skip (already
// tried) are omitted. The plan always ends in escalate, so it is never empty.
func (p RecoveryPolicy) BuildPlan(planID, incidentID, target, createdBy string, skip map[ActionKind]bool) (Plan, error) {
	pl := Plan{ID: planID, IncidentID: incidentID, CreatedBy: createdBy, Status: PlanDraft}
	for _, k := range LadderOrder {
		if skip[k] && k != ActEscalate {
			continue
		}
		a, err := p.NewAction(fmt.Sprintf("%s-A%d", planID, len(pl.Actions)+1), k, target)
		if err != nil {
			return Plan{}, err
		}
		pl.Actions = append(pl.Actions, a)
	}
	for _, a := range pl.Actions {
		if a.RequiresApproval {
			pl.Status = PlanAwaitingApproval
			break
		}
	}
	return pl, nil
}
