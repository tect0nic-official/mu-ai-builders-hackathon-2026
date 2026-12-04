package domain

import (
	"fmt"
	"math"
	"time"
)

const maxExclusions = 10

// WindowCount is the user-visible traffic inside the trailing window of length Window.
type WindowCount struct {
	Window   time.Duration
	Requests int64
	Errors   int64
	Covered  time.Duration // how much of Window the data actually spans
}

// SLIInput configures one edge SLI computation. Everything comes from configuration.
type SLIInput struct {
	Service      string // when set, rows of other services are ignored
	MeasuredAt   string
	Objective    float64
	WindowStart  time.Time
	WindowEnd    time.Time
	BudgetWindow time.Duration // e.g. 30d
	LadderAssume string        // strict|sustained|clean_prior (see ladder.go)
	Rules        []ExclusionRule
	Tiers        []LadderTier
	Observations []Observation
}

// SLIResult is the indicator plus the per-window counts the ladder used.
type SLIResult struct {
	Indicator Indicator
	Windows   []WindowCount
}

// ApplyExclusionOverrides returns rules with enabled flags overridden by id.
// An id that matches no rule yields ErrUnknownExclusion.
func ApplyExclusionOverrides(rules []ExclusionRule, overrides map[string]bool) ([]ExclusionRule, error) {
	out := append([]ExclusionRule(nil), rules...)
	seen := 0
	for i := range out {
		if v, ok := overrides[out[i].ID]; ok {
			out[i].Enabled = v
			seen++
		}
	}
	if seen != len(overrides) {
		for id := range overrides {
			found := false
			for _, r := range rules {
				if r.ID == id {
					found = true
					break
				}
			}
			if !found {
				return nil, fmt.Errorf("%w: %q", ErrUnknownExclusion, id)
			}
		}
	}
	return out, nil
}

func (m ExclusionMatch) criteria() int {
	n := 0
	if m.IsCanary != nil {
		n++
	}
	if m.MeshRejected != nil {
		n++
	}
	if m.AttemptNumberGT != nil {
		n++
	}
	return n
}

func (m *ExclusionMatch) matches(o *Observation) bool {
	if m.IsCanary != nil && o.Canary != *m.IsCanary {
		return false
	}
	if m.MeshRejected != nil && o.MeshRejected != *m.MeshRejected {
		return false
	}
	if m.AttemptNumberGT != nil && o.Attempt <= *m.AttemptNumberGT {
		return false
	}
	return true
}

func safeDiv(n, d float64) float64 {
	if d == 0 {
		return 0
	}
	v := n / d
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

// BurnRate = error_rate / (1 - objective). Invalid objectives yield an error.
func BurnRate(errorRate, objective float64) (float64, error) {
	if !(objective > 0 && objective < 1) {
		return 0, ErrInvalidObjective
	}
	return safeDiv(errorRate, 1-objective), nil
}

// ComputeSLI evaluates the R1 edge indicator in a single pass over the observations.
// Each row is matched against the enabled rules once; counts are accumulated per
// match-mask so the "error rate without rule X" for every rule falls out of the
// same pass. Removed counts attribute a row to the first enabled rule that matches.
func ComputeSLI(in SLIInput) (SLIResult, error) {
	var zero SLIResult
	if !(in.Objective > 0 && in.Objective < 1) {
		return zero, ErrInvalidObjective
	}
	n := len(in.Rules)
	if n > maxExclusions {
		return zero, ErrTooManyExclusions
	}
	for _, r := range in.Rules {
		if r.Match.criteria() == 0 {
			return zero, fmt.Errorf("%w: %q has no match criteria", ErrUnknownExclusion, r.ID)
		}
	}
	var enabled uint32
	for i, r := range in.Rules {
		if r.Enabled {
			enabled |= 1 << i
		}
	}
	type cell struct{ total, errs int64 }
	counts := make([]cell, 1<<n)

	spanSec := int64(in.WindowEnd.Sub(in.WindowStart) / time.Second)
	wins := make([]WindowCount, len(in.Tiers)*2)
	for i, t := range in.Tiers {
		wins[2*i].Window, wins[2*i+1].Window = t.Long, t.Short
	}
	// de-duplicate windows
	uniq := wins[:0]
	for _, w := range wins {
		dup := false
		for _, u := range uniq {
			if u.Window == w.Window {
				dup = true
				break
			}
		}
		if !dup {
			uniq = append(uniq, w)
		}
	}
	wins = uniq
	winStart := make([]int64, len(wins))
	for i := range wins {
		winStart[i] = spanSec - int64(wins[i].Window/time.Second)
		c := wins[i].Window
		if sp := time.Duration(spanSec) * time.Second; sp < c {
			c = sp
		}
		wins[i].Covered = c
	}

	for i := range in.Observations {
		o := &in.Observations[i]
		if in.Service != "" && o.Service != in.Service {
			continue
		}
		var mask uint32
		for j := 0; j < n; j++ {
			if in.Rules[j].Match.matches(o) {
				mask |= 1 << j
			}
		}
		c := &counts[mask]
		c.total++
		var e int64
		if o.Error {
			e = 1
			c.errs++
		}
		if mask&enabled == 0 {
			ts := int64(o.OffsetSec)
			for k := range wins {
				if ts >= winStart[k] {
					wins[k].Requests++
					wins[k].Errors += e
				}
			}
		}
	}

	var rawTotal, rawErrs, uvTotal, uvErrs int64
	removed := make([]int64, n)
	for mask := range counts {
		c := counts[mask]
		rawTotal += c.total
		rawErrs += c.errs
		m := uint32(mask) & enabled
		if m == 0 {
			uvTotal += c.total
			uvErrs += c.errs
		} else {
			removed[lowestBit(m)] += c.total
		}
	}
	excl := make([]ExclusionResult, n)
	for j, r := range in.Rules {
		without := enabled &^ (1 << j)
		var t, e int64
		for mask := range counts {
			if uint32(mask)&without == 0 {
				t += counts[mask].total
				e += counts[mask].errs
			}
		}
		excl[j] = ExclusionResult{ID: r.ID, Enabled: r.Enabled, Removed: removed[j], ErrorRateWithoutRule: safeDiv(float64(e), float64(t)), Explanation: RuleSpec{Rule: r}.Explain(removed[j])}
	}

	uvRate := safeDiv(float64(uvErrs), float64(uvTotal))
	burn, _ := BurnRate(uvRate, in.Objective)
	budget := safeDiv(float64(in.WindowEnd.Sub(in.WindowStart)), float64(in.BudgetWindow)) * burn

	ind := Indicator{
		Service: in.Service, MeasuredAt: in.MeasuredAt, Objective: in.Objective,
		WindowStart: in.WindowStart, WindowEnd: in.WindowEnd,
		RawRequests: rawTotal, RawErrors: rawErrs, RawErrorRate: safeDiv(float64(rawErrs), float64(rawTotal)),
		Exclusions:  excl,
		UserVisible: UserVisible{Requests: uvTotal, Errors: uvErrs, ErrorRate: uvRate},
		BurnRate:    burn, BudgetConsumed: budget, NoData: uvTotal == 0,
	}
	ind.Ladder = EvaluateLadder(in.Tiers, in.Objective, wins, in.LadderAssume)
	ind.LadderAssumption = in.LadderAssume
	if ind.LadderAssumption == "" {
		ind.LadderAssumption = AssumeStrict
	}
	ind.LadderAssumptionNote = AssumptionNote(ind.LadderAssumption)
	ApplyBudget(&ind, in.BudgetWindow)
	return SLIResult{Indicator: ind, Windows: wins}, nil
}

func lowestBit(m uint32) int {
	i := 0
	for m&1 == 0 {
		m >>= 1
		i++
	}
	return i
}

// ApplyBudget fills budget remaining over the budget period. Budget in minutes is
// period x (1 - objective) (99.9% over 30d = 43.2 min). Consumed = BudgetConsumed
// (window/period x burn); the rest of the period is assumed clean, so remaining is
// 1 - consumed (floored at 0).
func ApplyBudget(ind *Indicator, period time.Duration) {
	if period <= 0 {
		return
	}
	ind.BudgetPeriodMinutes = period.Minutes()
	ind.BudgetTotalMinutes = ind.BudgetPeriodMinutes * (1 - ind.Objective)
	ind.BudgetConsumedMinutes = ind.BudgetConsumed * ind.BudgetTotalMinutes
	rem := 1 - ind.BudgetConsumed
	if rem < 0 {
		rem = 0
	}
	ind.BudgetRemainingFraction = rem
	ind.BudgetRemainingMinutes = rem * ind.BudgetTotalMinutes
}

// ClosureBudget charges an incident by its duration: burn x duration / period
// (statement l.756: closure records the budget consumed; "22 min at 14.2% ~ 7%").
// Returns consumed fraction, consumed minutes, remaining fraction (floored at 0), remaining minutes.
func ClosureBudget(burn, objective float64, period, duration time.Duration) (consumed, consumedMin, remaining, remainingMin float64) {
	if period <= 0 || duration < 0 {
		return 0, 0, 1, 0
	}
	totalMin := period.Minutes() * (1 - objective)
	consumed = burn * float64(duration) / float64(period)
	remaining = 1 - consumed
	if remaining < 0 {
		remaining = 0
	}
	return consumed, consumed * totalMin, remaining, remaining * totalMin
}
