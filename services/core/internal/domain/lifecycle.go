package domain

import "time"

// Actor kinds for transitions.
type ActorKind string

const (
	ActorHuman    ActorKind = "human"
	ActorPlatform ActorKind = "platform"
)

// TransitionContext is the evidence a transition is checked against.
type TransitionContext struct {
	Actor                ActorKind
	HasVerification      bool
	HasClosure           bool
	HasApproval          bool // named human approved the plan's action(s)
	PlanRequiresApproval bool
	RecentHumanChange    *ChangeInfo // set when the target was recently changed by a human
	Reason               string
}

var edges = map[Status][]Status{
	StatusDetected:    {StatusAttributing},
	StatusAttributing: {StatusAttributed, StatusNeedsReview},
	StatusAttributed:  {StatusPlanning, StatusNeedsReview, StatusEscalated}, // decline; or the agent loop exhausted a budget before planning
	StatusNeedsReview: {StatusAttributing},
	StatusPlanning:    {StatusAwaitingApproval, StatusExecuting, StatusEscalated},
	// AWAITING_APPROVAL -> ESCALATED is the approval-timeout path (never auto-approve).
	StatusAwaitingApproval: {StatusExecuting, StatusNeedsReview, StatusEscalated},
	StatusExecuting:        {StatusVerifying, StatusEscalated},
	StatusVerifying:        {StatusResolved, StatusPlanning, StatusEscalated},
	StatusEscalated:        {StatusPlanning, StatusAttributing}, // ->ATTRIBUTING is a reopen
	// Reopen: preserves the closure; goes back to ATTRIBUTING.
	StatusResolved: {StatusAttributing},
}

// AllStatuses lists every status.
var AllStatuses = []Status{StatusDetected, StatusAttributing, StatusAttributed, StatusNeedsReview, StatusPlanning,
	StatusAwaitingApproval, StatusExecuting, StatusVerifying, StatusResolved, StatusEscalated}

// CanTransition reports whether the edge exists, ignoring context.
func CanTransition(from, to Status) bool {
	for _, t := range edges[from] {
		if t == to {
			return true
		}
	}
	return false
}

// Transition validates from -> to. It returns a typed domain error on refusal.
// Order: edge exists, then role, then verification/closure, then approval/human-change.
func Transition(from, to Status, c TransitionContext) error {
	if !CanTransition(from, to) {
		return &InvalidTransitionError{From: from, To: to}
	}
	switch {
	case to == StatusResolved:
		if c.Actor != ActorHuman {
			return &ForbiddenError{RequiredRole: "operator", Reason: "only a human may close an incident"}
		}
		if !c.HasVerification {
			return &VerificationMissingError{Reason: "no recorded verification"}
		}
		if !c.HasClosure {
			return &VerificationMissingError{Reason: "no recorded closure"}
		}
	case (from == StatusResolved || from == StatusEscalated) && to == StatusAttributing:
		if c.Actor != ActorHuman {
			return &ForbiddenError{RequiredRole: "operator", Reason: "only a human may reopen an incident"}
		}
	case from == StatusEscalated && to == StatusPlanning:
		if c.Actor != ActorHuman {
			return &ForbiddenError{RequiredRole: "operator", Reason: "only a human may resume an escalated incident"}
		}
	case to == StatusExecuting:
		if c.PlanRequiresApproval && !c.HasApproval {
			if c.RecentHumanChange != nil {
				return &RecentHumanChangeError{Human: c.RecentHumanChange.Author, ChangedAt: c.RecentHumanChange.ChangedAt}
			}
			return &ApprovalMissingError{Status: from}
		}
		if c.RecentHumanChange != nil && !c.HasApproval {
			return &RecentHumanChangeError{Human: c.RecentHumanChange.Author, ChangedAt: c.RecentHumanChange.ChangedAt}
		}
	}
	return nil
}

// MustAwaitApproval reports whether a plan step must park in AWAITING_APPROVAL.
func MustAwaitApproval(actions []Action) bool {
	for _, a := range actions {
		if a.RequiresApproval {
			return true
		}
	}
	return false
}

// ApprovalExpired reports whether an approval request timed out (-> escalate).
func ApprovalExpired(requested, now time.Time, timeout time.Duration) bool {
	return timeout > 0 && now.Sub(requested) >= timeout
}
