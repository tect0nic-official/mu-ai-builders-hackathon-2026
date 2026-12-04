package config

import (
	"strings"
	"testing"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

func TestShippedConfigsLoad(t *testing.T) {
	slo, err := LoadSLO("../../config/slo.yaml")
	if err != nil {
		t.Fatal(err)
	}
	sv, ok := slo.Service("payments-api")
	if !ok || sv.Objective != 0.999 || sv.WindowDays != 30 {
		t.Fatalf("%+v", sv)
	}
	tiers := slo.Tiers()
	if len(tiers) != 4 || tiers[0].Long != time.Hour || tiers[0].Short != 5*time.Minute || tiers[3].Long != 72*time.Hour || tiers[0].Factor != 14.4 {
		t.Fatalf("%+v", tiers)
	}
	rules, _ := slo.ExclusionRules()
	if len(rules) != 3 {
		t.Fatal(len(rules))
	}
	sp := slo.SafetyPolicy()
	if sp.HumanChangeHold != 30*time.Minute || sp.EmergencyPattern != "^EMERGENCY-" || len(sp.Controllers) != 1 {
		t.Fatalf("%+v", sp)
	}
	if _, ok := slo.Service("nope"); ok {
		t.Fatal("unknown service")
	}
	ag, err := LoadAgent("../../config/agent.yaml")
	if err != nil {
		t.Fatal(err)
	}
	rp := ag.RecoveryPolicy()
	if rp.RequiredAutonomy(domain.ActRetryBackoff) != domain.L3 || rp.RequiredAutonomy(domain.ActCircuitBreak) != domain.L3 || rp.RequiredAutonomy(domain.ActRollBack) != domain.L2 {
		t.Fatalf("%+v", rp)
	}
	if ag.ApprovalTimeout() != 10*time.Minute || ag.Autonomy.Default != "L1" || ag.Budgets.MaxActionsPerHour != 3 {
		t.Fatalf("%+v", ag)
	}
}

func TestParseDuration(t *testing.T) {
	for in, want := range map[string]time.Duration{"5m": 5 * time.Minute, "1h": time.Hour, "1d": 24 * time.Hour, "3d": 72 * time.Hour, "30s": 30 * time.Second} {
		if got, err := ParseDuration(in); err != nil || got != want {
			t.Errorf("%s: %v %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "x", "0d", "-1h", "dd", "5"} {
		if _, err := ParseDuration(bad); err == nil {
			t.Errorf("%q should fail", bad)
		}
	}
}

func TestParseSLORejects(t *testing.T) {
	base := "services:\n  s: {objective: 0.999, window_days: 30}\n"
	tests := []struct{ name, in, want string }{
		{"ok", base, ""},
		{"empty", "", "no services"},
		{"bad yaml", "services: [", "slo"},
		{"objective 1", "services:\n  s: {objective: 1, window_days: 30}\n", "objective"},
		{"objective 0", "services:\n  s: {objective: 0, window_days: 30}\n", "objective"},
		{"zero window", "services:\n  s: {objective: 0.99, window_days: 0}\n", "window_days"},
		{"short > long", base + "burn_rate_ladder:\n  - {tier: 1, long: 5m, short: 1h, factor: 2}\n", "ladder"},
		{"bad factor", base + "burn_rate_ladder:\n  - {tier: 1, long: 1h, short: 5m, factor: 0}\n", "ladder"},
		{"unknown match key", base + "exclusions:\n  - {id: x, enabled: true, match: {bogus: true}}\n", "unknown match key"},
		{"empty match", base + "exclusions:\n  - {id: x, enabled: true, match: {}}\n", "needs id and match"},
		{"wrong type", base + "exclusions:\n  - {id: x, enabled: true, match: {is_canary: 3}}\n", "bool"},
		{"negative hold", base + "safety: {human_change_hold_minutes: -1}\n", "hold"},
	}
	for _, tc := range tests {
		_, err := ParseSLO([]byte(tc.in))
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
	if _, err := LoadSLO("/nonexistent/slo.yaml"); err == nil {
		t.Error("missing file")
	}
}

func TestParseAgentRejects(t *testing.T) {
	for name, in := range map[string]string{
		"bad default":    "autonomy: {default: L9}\n",
		"bad per action": "autonomy: {default: L1, per_action: {refresh: LX}}\n",
		"auto approve":   "autonomy: {default: L1}\napprovals: {on_timeout: approve}\n",
	} {
		if _, err := ParseAgent([]byte(in)); err == nil {
			t.Errorf("%s should fail", name)
		}
	}
	if _, err := LoadAgent("/nonexistent"); err == nil {
		t.Error("missing file")
	}
}
