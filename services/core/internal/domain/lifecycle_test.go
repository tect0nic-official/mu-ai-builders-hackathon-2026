package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

var legal = map[[2]domain.Status]bool{
	{domain.StatusDetected, domain.StatusAttributing}:         true,
	{domain.StatusAttributing, domain.StatusAttributed}:       true,
	{domain.StatusAttributing, domain.StatusNeedsReview}:      true,
	{domain.StatusAttributed, domain.StatusPlanning}:          true,
	{domain.StatusAttributed, domain.StatusNeedsReview}:       true,
	{domain.StatusNeedsReview, domain.StatusAttributing}:      true,
	{domain.StatusPlanning, domain.StatusAwaitingApproval}:    true,
	{domain.StatusPlanning, domain.StatusExecuting}:           true,
	{domain.StatusPlanning, domain.StatusEscalated}:           true,
	{domain.StatusAwaitingApproval, domain.StatusExecuting}:   true,
	{domain.StatusAwaitingApproval, domain.StatusNeedsReview}: true,
	{domain.StatusAwaitingApproval, domain.StatusEscalated}:   true,
	{domain.StatusExecuting, domain.StatusVerifying}:          true,
	{domain.StatusExecuting, domain.StatusEscalated}:          true,
	{domain.StatusVerifying, domain.StatusResolved}:           true,
	{domain.StatusVerifying, domain.StatusPlanning}:           true,
	{domain.StatusVerifying, domain.StatusEscalated}:          true,
	{domain.StatusEscalated, domain.StatusPlanning}:           true,
	{domain.StatusResolved, domain.StatusAttributing}:         true,
	{domain.StatusAttributed, domain.StatusEscalated}:         true,
	{domain.StatusEscalated, domain.StatusAttributing}:        true, // reopen
}

// full context that satisfies every precondition.
func ok() domain.TransitionContext {
	return domain.TransitionContext{Actor: domain.ActorHuman, HasVerification: true, HasClosure: true, HasApproval: true, PlanRequiresApproval: true}
}

func TestEveryIllegalTransitionRefused(t *testing.T) {
	n := 0
	for _, from := range domain.AllStatuses {
		for _, to := range domain.AllStatuses {
			err := domain.Transition(from, to, ok())
			if legal[[2]domain.Status{from, to}] {
				if err != nil {
					t.Errorf("%s->%s should be legal: %v", from, to, err)
				}
				continue
			}
			n++
			var ie *domain.InvalidTransitionError
			if !errors.As(err, &ie) || ie.From != from || ie.To != to || domain.CodeOf(err) != domain.CodeInvalidTransition {
				t.Errorf("%s->%s: %v", from, to, err)
			}
		}
	}
	if n != 10*10-len(legal) {
		t.Fatalf("checked %d illegal", n)
	}
}

func TestUnknownStatusInvalid(t *testing.T) {
	if domain.CanTransition("BOGUS", domain.StatusPlanning) || domain.CanTransition(domain.StatusDetected, "BOGUS") {
		t.Fatal("unknown status must not transition")
	}
}

func TestClosureRules(t *testing.T) {
	tests := []struct {
		name string
		mut  func(*domain.TransitionContext)
		code string
	}{
		{"ok", func(*domain.TransitionContext) {}, ""},
		{"platform may not close", func(c *domain.TransitionContext) { c.Actor = domain.ActorPlatform }, domain.CodeForbidden},
		{"no verification", func(c *domain.TransitionContext) { c.HasVerification = false }, domain.CodeVerificationMissing},
		{"no closure record", func(c *domain.TransitionContext) { c.HasClosure = false }, domain.CodeVerificationMissing},
		{"empty actor", func(c *domain.TransitionContext) { c.Actor = "" }, domain.CodeForbidden},
	}
	for _, tc := range tests {
		c := ok()
		tc.mut(&c)
		err := domain.Transition(domain.StatusVerifying, domain.StatusResolved, c)
		if domain.CodeOf(err) != tc.code {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
	// only reachable from VERIFYING, even with full context.
	for _, from := range domain.AllStatuses {
		if from == domain.StatusVerifying {
			continue
		}
		if domain.Transition(from, domain.StatusResolved, ok()) == nil {
			t.Errorf("%s -> RESOLVED must be invalid", from)
		}
	}
}

func TestApprovalAndRecentHumanChange(t *testing.T) {
	human := &domain.ChangeInfo{Author: "tanvir", IsHuman: true, ChangedAt: t0}
	tests := []struct {
		name     string
		from     domain.Status
		c        domain.TransitionContext
		wantCode string
	}{
		{"approval required, missing", domain.StatusAwaitingApproval, domain.TransitionContext{PlanRequiresApproval: true}, domain.CodeApprovalMissing},
		{"approval given", domain.StatusAwaitingApproval, domain.TransitionContext{PlanRequiresApproval: true, HasApproval: true}, ""},
		{"no approval needed", domain.StatusPlanning, domain.TransitionContext{}, ""},
		{"recent human change w/o approval", domain.StatusPlanning, domain.TransitionContext{RecentHumanChange: human}, domain.CodeRecentHumanChange},
		{"recent human change + approval required", domain.StatusPlanning, domain.TransitionContext{RecentHumanChange: human, PlanRequiresApproval: true}, domain.CodeRecentHumanChange},
		{"recent human change approved", domain.StatusPlanning, domain.TransitionContext{RecentHumanChange: human, HasApproval: true}, ""},
	}
	for _, tc := range tests {
		err := domain.Transition(tc.from, domain.StatusExecuting, tc.c)
		if domain.CodeOf(err) != tc.wantCode {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
	err := domain.Transition(domain.StatusPlanning, domain.StatusExecuting, domain.TransitionContext{RecentHumanChange: human})
	var rh *domain.RecentHumanChangeError
	if !errors.As(err, &rh) || rh.Human != "tanvir" || !rh.ChangedAt.Equal(t0) {
		t.Fatalf("%v", err)
	}
}

func TestHumanOnlyResumeAndReopen(t *testing.T) {
	p := domain.TransitionContext{Actor: domain.ActorPlatform}
	if domain.CodeOf(domain.Transition(domain.StatusEscalated, domain.StatusPlanning, p)) != domain.CodeForbidden {
		t.Fatal("platform must not resume")
	}
	if domain.CodeOf(domain.Transition(domain.StatusResolved, domain.StatusAttributing, p)) != domain.CodeForbidden {
		t.Fatal("platform must not reopen")
	}
	h := domain.TransitionContext{Actor: domain.ActorHuman}
	if domain.Transition(domain.StatusEscalated, domain.StatusPlanning, h) != nil || domain.Transition(domain.StatusResolved, domain.StatusAttributing, h) != nil {
		t.Fatal("human may resume and reopen")
	}
}

func TestMustAwaitApprovalAndExpiry(t *testing.T) {
	if domain.MustAwaitApproval(nil) || !domain.MustAwaitApproval([]domain.Action{{}, {RequiresApproval: true}}) {
		t.Fatal("MustAwaitApproval")
	}
	if !domain.ApprovalExpired(t0, t0.Add(10*time.Minute), 10*time.Minute) || domain.ApprovalExpired(t0, t0.Add(9*time.Minute), 10*time.Minute) || domain.ApprovalExpired(t0, t0.Add(time.Hour), 0) {
		t.Fatal("ApprovalExpired")
	}
}

func TestErrorCodes(t *testing.T) {
	cases := map[string]error{
		domain.CodeValidationFailed:      &domain.ValidationError{},
		domain.CodeNotFound:              &domain.NotFoundError{Kind: "incident", ID: "x"},
		domain.CodeForbidden:             &domain.ForbiddenError{},
		domain.CodeApprovalMissing:       &domain.ApprovalMissingError{},
		domain.CodeInvalidTransition:     &domain.InvalidTransitionError{},
		domain.CodeRecentHumanChange:     &domain.RecentHumanChangeError{},
		domain.CodeVerificationMissing:   &domain.VerificationMissingError{},
		domain.CodeIdempotencyMismatch:   &domain.IdempotencyMismatchError{},
		domain.CodeDependencyUnavailable: &domain.DependencyUnavailableError{},
	}
	for code, err := range cases {
		wrapped := errors.Join(errors.New("ctx"), err)
		if domain.CodeOf(wrapped) != code || err.Error() == "" {
			t.Errorf("%s", code)
		}
	}
	if domain.CodeOf(errors.New("plain")) != "" || domain.CodeOf(nil) != "" {
		t.Fatal("non-domain error has no code")
	}
	if len(domain.HistoryEventTypes) != 13 {
		t.Fatal("history events")
	}
}
