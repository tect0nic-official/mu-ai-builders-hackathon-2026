package domain_test

import (
	"testing"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

func chain(t *testing.T) domain.Chain {
	t.Helper()
	c, err := domain.NewSafetyChain(domain.SafetyPolicy{
		HumanChangeHold: 30 * time.Minute, EmergencyPattern: "^EMERGENCY-",
		Controllers: []domain.Controller{{Name: "argocd", Path: "infra/mesh", SelfHeal: true}, {Name: "flux", Path: "infra/other", SelfHeal: false}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// passing returns a context every guard accepts.
func passing() *domain.SafetyContext {
	return &domain.SafetyContext{
		Now:        t0,
		Action:     domain.Action{ID: "A1", Kind: domain.ActRetryBackoff, BlastRadius: domain.BlastLow},
		TargetPath: "apps/payments/x.yaml", Autonomy: domain.L3, RequiredAutonomy: domain.L3, MaxBlast: domain.BlastMedium,
	}
}

func TestEveryGuardRefusesAndPasses(t *testing.T) {
	approved := &domain.ApprovalInfo{ActionID: "A1", Approver: "ops", Approved: true, RequestedAt: t0.Add(-time.Minute), DecidedAt: t0}
	tests := []struct {
		name     string
		mut      func(*domain.SafetyContext)
		guard    string // "" = pass
		escalate bool
	}{
		{"all pass", func(c *domain.SafetyContext) {}, "", false},
		{"human 22m ago", func(c *domain.SafetyContext) {
			c.Change = &domain.ChangeInfo{Author: "tanvir", IsHuman: true, ChangedAt: t0.Add(-22 * time.Minute), Message: "tweak"}
		}, domain.GuardHumanRecency, false},
		{"human exactly 30m (boundary: not recent)", func(c *domain.SafetyContext) {
			c.Change = &domain.ChangeInfo{Author: "tanvir", IsHuman: true, ChangedAt: t0.Add(-30 * time.Minute), Message: "tweak"}
		}, "", false},
		{"human 29m59s", func(c *domain.SafetyContext) {
			c.Change = &domain.ChangeInfo{Author: "tanvir", IsHuman: true, ChangedAt: t0.Add(-30*time.Minute + time.Second)}
		}, domain.GuardHumanRecency, false},
		{"human change in the future", func(c *domain.SafetyContext) {
			c.Change = &domain.ChangeInfo{IsHuman: true, ChangedAt: t0.Add(time.Minute)}
		}, domain.GuardHumanRecency, false},
		{"bot change recent", func(c *domain.SafetyContext) {
			c.Change = &domain.ChangeInfo{Author: "ci-bot", IsHuman: false, ChangedAt: t0.Add(-time.Minute), Message: "rollout"}
		}, "", false},
		{"emergency message", func(c *domain.SafetyContext) {
			c.Change = &domain.ChangeInfo{IsHuman: false, ChangedAt: t0.Add(-5 * time.Hour), Message: "EMERGENCY-1142: cap"}
		}, domain.GuardEmergency, false},
		{"emergency regex is anchored", func(c *domain.SafetyContext) {
			c.Change = &domain.ChangeInfo{ChangedAt: t0.Add(-5 * time.Hour), Message: "docs: mention EMERGENCY-1 process"}
		}, "", false},
		{"emergency lowercase not matched", func(c *domain.SafetyContext) {
			c.Change = &domain.ChangeInfo{ChangedAt: t0.Add(-5 * time.Hour), Message: "emergency-1 x"}
		}, "", false},
		{"self-heal path", func(c *domain.SafetyContext) { c.TargetPath = "infra/mesh/destinationrules/ledger.yaml" }, domain.GuardSelfHeal, true},
		{"self-heal exact path", func(c *domain.SafetyContext) { c.TargetPath = "infra/mesh" }, domain.GuardSelfHeal, true},
		{"self-heal prefix is segment-bound", func(c *domain.SafetyContext) { c.TargetPath = "infra/mesh-other/x.yaml" }, "", false},
		{"controller without self-heal", func(c *domain.SafetyContext) { c.TargetPath = "infra/other/x.yaml" }, "", false},
		{"sync window", func(c *domain.SafetyContext) { c.SyncWindowDenied, c.SyncWindowName = true, "freeze" }, domain.GuardSyncWindow, false},
		{"duplicate idempotency key", func(c *domain.SafetyContext) { c.DuplicateKey = true }, domain.GuardIdempotency, false},
		{"kill switch", func(c *domain.SafetyContext) { c.KillSwitch = true }, domain.GuardKillSwitch, false},
		{"blast too high", func(c *domain.SafetyContext) { c.Action.BlastRadius = domain.BlastHigh }, domain.GuardBlastRadius, false},
		{"blast unlimited when unset", func(c *domain.SafetyContext) { c.Action.BlastRadius, c.MaxBlast = domain.BlastHigh, "" }, "", false},
		{"autonomy L0", func(c *domain.SafetyContext) { c.Autonomy = domain.L0 }, domain.GuardAutonomy, false},
		{"autonomy L1 suggests only", func(c *domain.SafetyContext) { c.Autonomy = domain.L1 }, domain.GuardAutonomy, false},
		{"autonomy L2 below L3 action", func(c *domain.SafetyContext) { c.Autonomy = domain.L2 }, domain.GuardAutonomy, false},
		{"invalid autonomy treated as L0", func(c *domain.SafetyContext) { c.Autonomy = "L9" }, domain.GuardAutonomy, false},
		{"escalate action bypasses autonomy", func(c *domain.SafetyContext) { c.Autonomy = domain.L0; c.Action.Kind = domain.ActEscalate }, "", false},
		{"approval missing", func(c *domain.SafetyContext) { c.Action.RequiresApproval = true }, domain.GuardApproval, false},
		{"approval for a different action", func(c *domain.SafetyContext) {
			c.Action.RequiresApproval = true
			c.Approval = &domain.ApprovalInfo{ActionID: "A2", Approver: "ops", Approved: true}
		}, domain.GuardApproval, false},
		{"approval rejected", func(c *domain.SafetyContext) {
			c.Action.RequiresApproval = true
			c.Approval = &domain.ApprovalInfo{ActionID: "A1", Approver: "ops", Approved: false, DecidedAt: t0}
		}, domain.GuardApproval, false},
		{"approval without approver", func(c *domain.SafetyContext) {
			c.Action.RequiresApproval = true
			c.Approval = &domain.ApprovalInfo{ActionID: "A1", Approved: true}
		}, domain.GuardApproval, false},
		{"approval granted", func(c *domain.SafetyContext) { c.Action.RequiresApproval = true; c.Approval = approved }, "", false},
		{"approval timed out escalates", func(c *domain.SafetyContext) {
			c.Action.RequiresApproval = true
			c.ApprovalTimeout = 10 * time.Minute
			c.Approval = &domain.ApprovalInfo{ActionID: "A1", RequestedAt: t0.Add(-10 * time.Minute)}
		}, domain.GuardApproval, true},
		{"approval pending within timeout", func(c *domain.SafetyContext) {
			c.Action.RequiresApproval = true
			c.ApprovalTimeout = 10 * time.Minute
			c.Approval = &domain.ApprovalInfo{ActionID: "A1", RequestedAt: t0.Add(-9 * time.Minute)}
		}, domain.GuardApproval, false},
	}
	ch := chain(t)
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := passing()
			tc.mut(c)
			r := ch.Evaluate(c)
			if tc.guard == "" {
				if r != nil {
					t.Fatalf("unexpected refusal %+v", r)
				}
				return
			}
			if r == nil || r.Guard != tc.guard || r.Reason == "" || r.Escalate != tc.escalate {
				t.Fatalf("got %+v want guard %s escalate=%v", r, tc.guard, tc.escalate)
			}
			if r.Escalate && r.Guard == domain.GuardApproval && !contains(r.Reason, "never auto-approved") {
				t.Fatalf("reason %q", r.Reason)
			}
		})
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestChainOrderFirstRefusalWins(t *testing.T) {
	c := passing()
	c.Change = &domain.ChangeInfo{Author: "h", IsHuman: true, ChangedAt: t0.Add(-time.Minute), Message: "EMERGENCY-9"}
	c.KillSwitch, c.DuplicateKey, c.TargetPath = true, true, "infra/mesh/x"
	r := chain(t).Evaluate(c)
	if r.Guard != domain.GuardHumanRecency {
		t.Fatalf("got %s", r.Guard)
	}
	c.Change.IsHuman = false
	if r = chain(t).Evaluate(c); r.Guard != domain.GuardEmergency {
		t.Fatalf("got %s", r.Guard)
	}
	c.Change = nil
	if r = chain(t).Evaluate(c); r.Guard != domain.GuardSelfHeal {
		t.Fatalf("got %s", r.Guard)
	}
	c.TargetPath = "x"
	if r = chain(t).Evaluate(c); r.Guard != domain.GuardIdempotency {
		t.Fatalf("got %s", r.Guard)
	}
	c.DuplicateKey = false
	if r = chain(t).Evaluate(c); r.Guard != domain.GuardKillSwitch {
		t.Fatalf("got %s", r.Guard)
	}
}

type extraGuard struct{}

func (extraGuard) Name() string { return "extra" }
func (extraGuard) Check(*domain.SafetyContext) *domain.Refusal {
	return &domain.Refusal{Reason: "nope"}
}

func TestNewGuardNeedsNoChangeToExisting(t *testing.T) {
	ch := append(chain(t), extraGuard{})
	r := ch.Evaluate(passing())
	if r == nil || r.Guard != "extra" {
		t.Fatalf("%+v", r)
	}
}

func TestInvalidEmergencyPattern(t *testing.T) {
	_, err := domain.NewSafetyChain(domain.SafetyPolicy{EmergencyPattern: "("})
	if domain.CodeOf(err) != domain.CodeValidationFailed {
		t.Fatalf("%v", err)
	}
	ch, err := domain.NewSafetyChain(domain.SafetyPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	c := passing()
	c.Change = &domain.ChangeInfo{Message: "EMERGENCY-1", ChangedAt: t0.Add(-99 * time.Hour)}
	if r := ch.Evaluate(c); r != nil {
		t.Fatalf("pattern disabled but refused: %+v", r)
	}
}

func TestModelCannotRaiseAutonomy(t *testing.T) {
	tests := []struct{ cur, proposed, want domain.Autonomy }{
		{domain.L1, domain.L3, domain.L1}, {domain.L1, domain.L2, domain.L1}, {domain.L3, domain.L1, domain.L1},
		{domain.L2, "L9", domain.L2}, {domain.L0, domain.L3, domain.L0}, {domain.L2, domain.L2, domain.L2},
	}
	for _, tc := range tests {
		if got := domain.ClampAutonomy(tc.cur, tc.proposed); got != tc.want {
			t.Errorf("clamp(%s,%s)=%s want %s", tc.cur, tc.proposed, got, tc.want)
		}
	}
	if domain.EffectiveAutonomy(domain.L3, true) != domain.L0 || domain.EffectiveAutonomy("bogus", false) != domain.L0 || domain.EffectiveAutonomy(domain.L2, false) != domain.L2 {
		t.Fatal("effective autonomy")
	}
}
