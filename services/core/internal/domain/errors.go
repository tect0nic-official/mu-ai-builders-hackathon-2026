package domain

import (
	"errors"
	"fmt"
	"time"
)

// Contract error codes (docs/API_CONTRACT.md).
const (
	CodeValidationFailed      = "VALIDATION_FAILED"
	CodeNotFound              = "NOT_FOUND"
	CodeForbidden             = "FORBIDDEN"
	CodeApprovalMissing       = "APPROVAL_MISSING"
	CodeInvalidTransition     = "INVALID_TRANSITION"
	CodeRecentHumanChange     = "RECENT_HUMAN_CHANGE"
	CodeVerificationMissing   = "VERIFICATION_MISSING"
	CodeIdempotencyMismatch   = "IDEMPOTENCY_MISMATCH"
	CodeDependencyUnavailable = "DEPENDENCY_UNAVAILABLE"
)

// Error is implemented by every typed domain error.
type Error interface {
	error
	Code() string
}

type ValidationError struct{ Fields map[string]string }

func (e *ValidationError) Error() string { return fmt.Sprintf("validation failed: %v", e.Fields) }
func (*ValidationError) Code() string    { return CodeValidationFailed }

type NotFoundError struct{ Kind, ID string }

func (e *NotFoundError) Error() string { return fmt.Sprintf("%s %q not found", e.Kind, e.ID) }
func (*NotFoundError) Code() string    { return CodeNotFound }

type ForbiddenError struct{ RequiredRole, Reason string }

func (e *ForbiddenError) Error() string {
	return fmt.Sprintf("forbidden: %s (requires %s)", e.Reason, e.RequiredRole)
}
func (*ForbiddenError) Code() string { return CodeForbidden }

type ApprovalMissingError struct{ Status Status }

func (e *ApprovalMissingError) Error() string { return "approval missing for action" }
func (*ApprovalMissingError) Code() string    { return CodeApprovalMissing }

type InvalidTransitionError struct{ From, To Status }

func (e *InvalidTransitionError) Error() string {
	return fmt.Sprintf("invalid transition %s -> %s", e.From, e.To)
}
func (*InvalidTransitionError) Code() string { return CodeInvalidTransition }

type RecentHumanChangeError struct {
	Human     string
	ChangedAt time.Time
}

func (e *RecentHumanChangeError) Error() string {
	return fmt.Sprintf("recent human change by %s at %s", e.Human, e.ChangedAt.UTC().Format(time.RFC3339))
}
func (*RecentHumanChangeError) Code() string { return CodeRecentHumanChange }

type VerificationMissingError struct{ Reason string }

func (e *VerificationMissingError) Error() string { return "verification missing: " + e.Reason }
func (*VerificationMissingError) Code() string    { return CodeVerificationMissing }

type IdempotencyMismatchError struct{ Key string }

func (e *IdempotencyMismatchError) Error() string {
	return fmt.Sprintf("idempotency key %q reused with a different request", e.Key)
}
func (*IdempotencyMismatchError) Code() string { return CodeIdempotencyMismatch }

type DependencyUnavailableError struct{ Dependency string }

func (e *DependencyUnavailableError) Error() string { return e.Dependency + " unavailable" }
func (*DependencyUnavailableError) Code() string    { return CodeDependencyUnavailable }

// CodeOf returns the contract code of err, or "" when err is not a domain error.
func CodeOf(err error) string {
	var de Error
	if errors.As(err, &de) {
		return de.Code()
	}
	return ""
}

var (
	ErrInvalidObjective  = &ValidationError{Fields: map[string]string{"objective": "must be in (0,1)"}}
	ErrUnknownExclusion  = errors.New("unknown exclusion rule")
	ErrTooManyExclusions = errors.New("too many exclusion rules")
)
