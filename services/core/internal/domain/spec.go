package domain

import (
	"fmt"
	"strings"
)

// Specification is a composable predicate over an observation (Specification pattern).
// Explain describes what removing n requests means in plain text.
type Specification interface {
	ID() string
	Matches(o *Observation) bool
	Explain(removed int64) string
}

// RuleSpec is the configured exclusion rule as a Specification.
type RuleSpec struct{ Rule ExclusionRule }

func (r RuleSpec) ID() string                  { return r.Rule.ID }
func (r RuleSpec) Matches(o *Observation) bool { return r.Rule.Enabled && r.Rule.Match.matches(o) }

// Describe renders the match criteria, for example "rollout = canary".
func (r RuleSpec) Describe() string {
	m := r.Rule.Match
	var parts []string
	if m.IsCanary != nil {
		if *m.IsCanary {
			parts = append(parts, "rollout = canary")
		} else {
			parts = append(parts, "rollout != canary")
		}
	}
	if m.MeshRejected != nil {
		parts = append(parts, fmt.Sprintf("mesh_rejected = %t", *m.MeshRejected))
	}
	if m.AttemptNumberGT != nil {
		parts = append(parts, fmt.Sprintf("retry attempt > %d", *m.AttemptNumberGT))
	}
	if len(parts) == 0 {
		return "rule " + r.Rule.ID
	}
	return strings.Join(parts, " and ")
}

func (r RuleSpec) Explain(removed int64) string {
	if !r.Rule.Enabled {
		return fmt.Sprintf("rule %s is disabled: removed 0 requests (%s would match %s)", r.Rule.ID, r.Rule.ID, r.Describe())
	}
	return fmt.Sprintf("removed %s requests: %s", FormatCount(removed), r.Describe())
}

type allOf []Specification
type anyOf []Specification
type notSpec struct{ s Specification }

// And matches when every part matches.
func And(s ...Specification) Specification { return allOf(s) }

// Or matches when any part matches.
func Or(s ...Specification) Specification { return anyOf(s) }

// Not negates a specification.
func Not(s Specification) Specification { return notSpec{s} }

func (a allOf) ID() string { return joinIDs("and", a) }
func (a allOf) Matches(o *Observation) bool {
	for _, s := range a {
		if !s.Matches(o) {
			return false
		}
	}
	return true
}
func (a allOf) Explain(n int64) string { return explainAll("and", a, n) }

func (a anyOf) ID() string { return joinIDs("or", a) }
func (a anyOf) Matches(o *Observation) bool {
	for _, s := range a {
		if s.Matches(o) {
			return true
		}
	}
	return false
}
func (a anyOf) Explain(n int64) string { return explainAll("or", a, n) }

func (n notSpec) ID() string                  { return "not(" + n.s.ID() + ")" }
func (n notSpec) Matches(o *Observation) bool { return !n.s.Matches(o) }
func (n notSpec) Explain(c int64) string      { return "not (" + n.s.Explain(c) + ")" }

func joinIDs(op string, s []Specification) string {
	ids := make([]string, len(s))
	for i := range s {
		ids[i] = s[i].ID()
	}
	return op + "(" + strings.Join(ids, ",") + ")"
}

func explainAll(op string, s []Specification, n int64) string {
	parts := make([]string, len(s))
	for i := range s {
		parts[i] = s[i].Explain(n)
	}
	return strings.Join(parts, " "+op+" ")
}

// FormatCount renders 4242 as "4,242".
func FormatCount(n int64) string {
	s := fmt.Sprintf("%d", n)
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	if neg {
		s = "-" + s
	}
	return s
}

// ---- Strategy values chosen by config ----

// Strategy is a named, explainable policy choice (budgeting method, ladder policy, autonomy level).
type Strategy interface {
	Kind() string // budgeting | ladder | autonomy
	Name() string
	Explain() string
}

// BudgetStrategy computes the budget fraction consumed by a window.
type BudgetStrategy interface {
	Strategy
	Consumed(windowFraction, burn float64) float64
}

type windowBurn struct{}

func (windowBurn) Kind() string { return "budgeting" }
func (windowBurn) Name() string { return "window_burn" }
func (windowBurn) Explain() string {
	return "budget consumed = (window / budget period) x burn rate; the rest of the period is assumed clean"
}
func (windowBurn) Consumed(w, burn float64) float64 { return w * burn }

// NewBudgetStrategy resolves the budgeting method by name ("" = window_burn).
func NewBudgetStrategy(name string) (BudgetStrategy, error) {
	switch name {
	case "", "window_burn":
		return windowBurn{}, nil
	}
	return nil, fmt.Errorf("unknown budgeting method %q", name)
}

type simple struct{ kind, name, text string }

func (s simple) Kind() string    { return s.kind }
func (s simple) Name() string    { return s.name }
func (s simple) Explain() string { return s.text }

// NewLadderStrategy resolves the ladder policy (errata 5 assumption) by name.
func NewLadderStrategy(name string) (Strategy, error) {
	switch name {
	case AssumeStrict:
		return simple{"ladder", name, "a ladder window longer than the data is not evaluated"}, nil
	case AssumeSustained:
		return simple{"ladder", name, "a ladder window longer than the data assumes the burn was sustained"}, nil
	case AssumeCleanPrior:
		return simple{"ladder", name, "a ladder window longer than the data assumes the prior period was clean"}, nil
	}
	return nil, fmt.Errorf("unknown ladder policy %q", name)
}

// NewAutonomyStrategy resolves the autonomy level (L0-L3).
func NewAutonomyStrategy(a Autonomy) (Strategy, error) {
	switch a {
	case L0:
		return simple{"autonomy", "L0", "observe only: the platform proposes nothing it can run"}, nil
	case L1:
		return simple{"autonomy", "L1", "suggest: actions are proposed, a human executes"}, nil
	case L2:
		return simple{"autonomy", "L2", "act with approval: low-risk actions run, risky ones wait for an approver"}, nil
	case L3:
		return simple{"autonomy", "L3", "act within guardrails: the safety chain still gates every action"}, nil
	}
	return nil, fmt.Errorf("unknown autonomy %q", a)
}
