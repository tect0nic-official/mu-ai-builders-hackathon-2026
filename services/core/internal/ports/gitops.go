package ports

import (
	"context"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

// RevertRequest names the attributed field change to revert at field level.
type RevertRequest struct {
	Scenario, Key, IncidentID, ObjectKind, ObjectName, Field string
	AttributedValue                                          string // value the attributed change wrote
	RevertTo                                                 string // value to restore
	Title                                                    string
}

// ClusterObservation is the cluster field value after the verification window.
type ClusterObservation struct {
	Value     string
	Regressed bool // the controller drifted the field away from the expected value
	After     time.Duration
	Reason    string
}

// GitOps is the Git pull-request port the R11 Saga drives. Every method is idempotent per key
// and has a compensation counterpart. Merge conflicts surface as *domain.RevertConflict.
type GitOps interface {
	OpenRevertPR(ctx context.Context, r RevertRequest) (domain.PullRequest, error)
	MergePR(ctx context.Context, prID, key string) (domain.PullRequest, error)
	ClosePR(ctx context.Context, prID string) error
	UnmergePR(ctx context.Context, prID string) error
	// Sync is the simulated GitOps controller reconciling the repository into cluster state.
	Sync(ctx context.Context, scenario, key string) (revision string, err error)
	Unsync(ctx context.Context, scenario, key string) error
	Observe(ctx context.Context, scenario, kind, name, field string, window time.Duration) (ClusterObservation, error)
}

// FieldMirror is implemented by remediation adapters whose cluster state can be set directly, so
// the Saga's sync step keeps post-action telemetry consistent with Git.
type FieldMirror interface {
	SetField(ctx context.Context, kind, name, field, value string) error
}
