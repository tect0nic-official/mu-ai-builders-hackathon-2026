package domain

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// EvSLOChanged is the history event recorded when the active SLO objective, window or ladder changes.
const EvSLOChanged = "slo_changed"

// SLOSettings is the live, versioned part of the SLO configuration that can change at runtime.
// Version 0 is the configuration file baseline (nothing has been changed since deploy).
type SLOSettings struct {
	Version    int          `json:"version"`
	Objective  float64      `json:"objective"`
	WindowDays int          `json:"window_days"`
	Ladder     []LadderTier `json:"-"`
	UpdatedBy  string       `json:"updated_by,omitempty"`
	UpdatedAt  time.Time    `json:"updated_at,omitempty"`
}

// SameSLO reports whether two settings describe the same objective, window and ladder.
func SameSLO(a, b SLOSettings) bool {
	if a.Objective != b.Objective || a.WindowDays != b.WindowDays || len(a.Ladder) != len(b.Ladder) {
		return false
	}
	for i := range a.Ladder {
		if a.Ladder[i] != b.Ladder[i] {
			return false
		}
	}
	return true
}

// LadderView renders a ladder for JSON output.
func LadderView(l []LadderTier) []map[string]any {
	out := make([]map[string]any, 0, len(l))
	for _, t := range l {
		out = append(out, map[string]any{"tier": t.Tier, "long": FormatDuration(t.Long), "short": FormatDuration(t.Short), "factor": t.Factor, "action": t.Action})
	}
	return out
}

// ParseWindow parses "5m", "1h", "1d", "3d" (time.ParseDuration plus a d suffix).
func ParseWindow(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if strings.HasSuffix(s, "d") {
		n, err := strconv.ParseFloat(strings.TrimSuffix(s, "d"), 64)
		if err != nil {
			return 0, err
		}
		return time.Duration(n * float64(24*time.Hour)), nil
	}
	return time.ParseDuration(s)
}

// TierSpec is the wire form of one ladder tier.
type TierSpec struct {
	Tier   int     `json:"tier"`
	Long   string  `json:"long"`
	Short  string  `json:"short"`
	Factor float64 `json:"factor"`
	Action string  `json:"action"`
}

const (
	maxLadderTiers = 8
	maxWindowDays  = 366
	maxLadderSpan  = 31 * 24 * time.Hour
)

// BuildLadder validates a ladder request. Field paths in the error map are ladder[i].field.
func BuildLadder(specs []TierSpec, f map[string]string) []LadderTier {
	if len(specs) == 0 {
		f["ladder"] = "must contain at least one tier"
		return nil
	}
	if len(specs) > maxLadderTiers {
		f["ladder"] = fmt.Sprintf("at most %d tiers", maxLadderTiers)
		return nil
	}
	out := make([]LadderTier, 0, len(specs))
	seen := map[int]bool{}
	for i, sp := range specs {
		p := fmt.Sprintf("ladder[%d].", i)
		t := LadderTier{Tier: sp.Tier, Factor: sp.Factor, Action: sp.Action}
		if sp.Tier <= 0 || seen[sp.Tier] {
			f[p+"tier"] = "must be a unique positive integer"
		}
		seen[sp.Tier] = true
		var err error
		if t.Long, err = ParseWindow(sp.Long); err != nil || t.Long <= 0 || t.Long > maxLadderSpan {
			f[p+"long"] = "must be a duration such as 1h or 3d (max 31d)"
		}
		if t.Short, err = ParseWindow(sp.Short); err != nil || t.Short <= 0 {
			f[p+"short"] = "must be a positive duration such as 5m"
		}
		if t.Short >= t.Long && f[p+"long"] == "" && f[p+"short"] == "" {
			f[p+"short"] = "must be shorter than long"
		}
		if !(sp.Factor > 0 && sp.Factor <= 10000) {
			f[p+"factor"] = "must be in (0, 10000]"
		}
		if sp.Action != "page" && sp.Action != "ticket" {
			f[p+"action"] = "must be page or ticket"
		}
		out = append(out, t)
	}
	return out
}

// ValidateSLOScalars checks objective and window days; nil pointers mean "unchanged".
func ValidateSLOScalars(objective *float64, windowDays *int, f map[string]string) {
	if objective != nil && !(*objective > 0 && *objective < 1) {
		f["objective"] = "must be a fraction strictly between 0 and 1, e.g. 0.999"
	}
	if windowDays != nil && (*windowDays < 1 || *windowDays > maxWindowDays) {
		f["window_days"] = fmt.Sprintf("must be between 1 and %d", maxWindowDays)
	}
}

// ---- errata 9: canary health and shed rate reported beside (not inside) the edge indicator ----

// CanaryHealth is the error rate of requests served by the canary subset. The edge SLI excludes
// them by config, but they are real user requests (statement errata 9).
type CanaryHealth struct {
	Requests  int64   `json:"requests"`
	Errors    int64   `json:"errors"`
	ErrorRate float64 `json:"error_rate"`
}

// ShedRate is the share of requests rejected by mesh-local rate limiting (load shedding).
type ShedRate struct {
	Requests int64   `json:"requests"`
	Rejected int64   `json:"rejected"`
	Rate     float64 `json:"rate"`
}

// SideSignals computes both in one O(n) pass over the service's observations.
func SideSignals(service string, obs []Observation) (CanaryHealth, ShedRate) {
	var c CanaryHealth
	var s ShedRate
	for i := range obs {
		o := &obs[i]
		if service != "" && o.Service != service {
			continue
		}
		s.Requests++
		if o.MeshRejected {
			s.Rejected++
		}
		if o.Canary {
			c.Requests++
			if o.Error {
				c.Errors++
			}
		}
	}
	if c.Requests > 0 {
		c.ErrorRate = float64(c.Errors) / float64(c.Requests)
	}
	if s.Requests > 0 {
		s.Rate = float64(s.Rejected) / float64(s.Requests)
	}
	return c, s
}

// ---- NEEDS_REVIEW asks one specific question ----

// ReviewQuestionFor names the most recent complete change and asks whether it was intentional.
// A change is complete only when its ID, Field, Previous and Current are all recorded.
// If changes exist but none is complete, it asks for the missing evidence instead.
// The question is built only from structured fields (no free-form commit text).
//
// ruledOut holds change IDs attribution already excluded; they are never asked about.
// symptoms names the observed symptoms, used when no live change remains.
func ReviewQuestionFor(changes []AttrChange, ruledOut, symptoms []string) string {
	var best, latest *AttrChange
	dropped := false
	for i := range changes {
		c := &changes[i]
		if c.ReadOnly {
			continue
		}
		if c.ID != "" && slices.Contains(ruledOut, c.ID) {
			dropped = true
			continue
		}
		if latest == nil || c.At.After(latest.At) {
			latest = c
		}
		if !changeComplete(c) {
			continue
		}
		if best == nil || c.At.After(best.At) {
			best = c
		}
	}
	if latest == nil && dropped && len(symptoms) > 0 {
		return fmt.Sprintf("No recorded change explains %s: which deploy, node or dependency incident should be checked first?", strings.Join(symptoms, ", "))
	}
	if latest == nil {
		return "No change event precedes this incident: which deploy, config change or dependency incident should be checked first?"
	}
	if best == nil {
		id := latest.ID
		if id == "" {
			id = "the latest change"
		}
		return fmt.Sprintf("Change %s has no recorded object, field or values (history may be rewritten): who can confirm what it changed, and from which source of truth?", id)
	}
	field := best.Field
	if i := strings.LastIndex(field, "."); i >= 0 {
		field = field[i+1:]
	}
	return fmt.Sprintf("Was %s's %s %s -> %s intentional?", best.ID, field, best.Previous, best.Current)
}

func changeComplete(c *AttrChange) bool {
	return c.ID != "" && c.Field != "" && c.Previous != "" && c.Current != ""
}
