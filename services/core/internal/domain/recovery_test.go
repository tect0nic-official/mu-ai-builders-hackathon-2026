package domain_test

import (
	"errors"
	"testing"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

func policy() domain.RecoveryPolicy {
	return domain.RecoveryPolicy{PerAction: map[domain.ActionKind]domain.Autonomy{
		domain.ActRetryBackoff: domain.L3, domain.ActRefresh: domain.L3, domain.ActCircuitBreak: domain.L3,
		domain.ActRollBack: domain.L2, domain.ActQuarantine: domain.L2,
	}}
}

func TestPlanLadderOrderAndClassification(t *testing.T) {
	pl, err := policy().BuildPlan("P1", "INC1", "ledger-service", "rules", nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.ActionKind{domain.ActRetryBackoff, domain.ActRefresh, domain.ActCircuitBreak, domain.ActFallBack, domain.ActRollBack, domain.ActQuarantine, domain.ActEscalate}
	if len(pl.Actions) != len(want) {
		t.Fatalf("%d actions", len(pl.Actions))
	}
	req := map[domain.ActionKind]bool{domain.ActRetryBackoff: false, domain.ActRefresh: false, domain.ActCircuitBreak: false,
		domain.ActFallBack: true /* not configured => L2 */, domain.ActRollBack: true, domain.ActQuarantine: true, domain.ActEscalate: false}
	for i, a := range pl.Actions {
		if a.Kind != want[i] || a.RequiresApproval != req[a.Kind] || a.State != domain.ActionProposed {
			t.Errorf("%d %+v", i, a)
		}
	}
	if pl.Actions[4].Idempotent || !pl.Actions[4].Reversible || pl.Actions[4].BlastRadius != domain.BlastHigh {
		t.Errorf("roll_back traits %+v", pl.Actions[4])
	}
	if pl.Status != domain.PlanAwaitingApproval || pl.Actions[0].ID != "P1-A1" {
		t.Errorf("%+v", pl)
	}
}

func TestPlanSkipTriedRungs(t *testing.T) {
	skip := map[domain.ActionKind]bool{domain.ActRetryBackoff: true, domain.ActRefresh: true, domain.ActEscalate: true}
	pl, _ := policy().BuildPlan("P2", "I", "t", "x", skip)
	if pl.Actions[0].Kind != domain.ActCircuitBreak || pl.Actions[len(pl.Actions)-1].Kind != domain.ActEscalate {
		t.Fatalf("%+v", pl.Actions)
	}
	all := map[domain.ActionKind]bool{}
	for _, k := range domain.LadderOrder {
		all[k] = true
	}
	pl, _ = policy().BuildPlan("P3", "I", "t", "x", all)
	if len(pl.Actions) != 1 || pl.Actions[0].Kind != domain.ActEscalate || pl.Status != domain.PlanDraft {
		t.Fatalf("escalate must remain: %+v", pl)
	}
}

func TestNextRung(t *testing.T) {
	if k, ok := domain.NextRung("", nil); !ok || k != domain.ActRetryBackoff {
		t.Fatal(k)
	}
	if k, _ := domain.NextRung(domain.ActRefresh, nil); k != domain.ActCircuitBreak {
		t.Fatal(k)
	}
	if k, _ := domain.NextRung(domain.ActRefresh, map[domain.ActionKind]bool{domain.ActCircuitBreak: true}); k != domain.ActFallBack {
		t.Fatal(k)
	}
	if _, ok := domain.NextRung(domain.ActEscalate, nil); ok {
		t.Fatal("nothing after escalate")
	}
}

func TestNewActionUnknownKind(t *testing.T) {
	_, err := policy().NewAction("x", "rm_rf", "t")
	var ve *domain.ValidationError
	if !errors.As(err, &ve) || domain.CodeOf(err) != domain.CodeValidationFailed {
		t.Fatalf("%v", err)
	}
}

func TestRequiredAutonomyDefaultsAndInvalidConfig(t *testing.T) {
	p := domain.RecoveryPolicy{PerAction: map[domain.ActionKind]domain.Autonomy{domain.ActRefresh: "L9"}}
	if p.RequiredAutonomy(domain.ActRefresh) != domain.L2 || p.RequiredAutonomy(domain.ActEscalate) != domain.L0 {
		t.Fatal("defaults")
	}
	// even at L3 a non-idempotent action needs approval.
	p = domain.RecoveryPolicy{PerAction: map[domain.ActionKind]domain.Autonomy{domain.ActRollBack: domain.L3}}
	a, _ := p.NewAction("a", domain.ActRollBack, "t")
	if !a.RequiresApproval {
		t.Fatal("roll_back always needs approval")
	}
}
