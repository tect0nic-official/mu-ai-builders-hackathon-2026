// Package rules is the deterministic Reasoning adapter: domain attribution plus
// a template narrative that states what is unknown. It needs no network.
package rules

import (
	"context"
	"fmt"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/guard"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// ContextProvider supplies the telemetry and policy context for an incident.
type ContextProvider func(ctx context.Context, inc domain.Incident) (domain.AttributionInput, error)

type Adapter struct{ provider ContextProvider }

// New returns the rules adapter. provider may be nil; then only req.Changes are used.
func New(provider ContextProvider) *Adapter { return &Adapter{provider: provider} }

// Compute returns the full deterministic result (candidates, signals, known ids).
func (a *Adapter) Compute(ctx context.Context, req ports.AttributionRequest) (domain.AttributionResult, error) {
	if err := ctx.Err(); err != nil {
		return domain.AttributionResult{}, err
	}
	in := domain.AttributionInput{Service: req.Incident.Service}
	if a.provider != nil {
		p, err := a.provider(ctx, req.Incident)
		if err != nil {
			return domain.AttributionResult{}, fmt.Errorf("attribution context: %w", err)
		}
		in = p
	}
	if len(in.Changes) == 0 {
		for _, c := range req.Changes {
			in.Changes = append(in.Changes, domain.AttrChange{
				ID: c.ID, Source: c.Source, Repo: c.Repository, Path: c.Path, ObjectKind: c.ObjectKind,
				ObjectName: c.ObjectName, Field: c.Field, Previous: c.PreviousValue, Current: c.CurrentValue,
				Commit: c.ID, Author: c.Author, Message: c.Message, At: c.At, MergedAt: c.MergedAt, SyncedAt: c.SyncedAt, IsEmergency: c.IsEmergency,
			})
		}
	}
	return domain.Attribute(in), nil
}

func (a *Adapter) Attribute(ctx context.Context, req ports.AttributionRequest) (domain.Attribution, error) {
	r, err := a.Compute(ctx, req)
	if err != nil {
		return domain.Attribution{}, err
	}
	return r.Attribution, nil
}

func (a *Adapter) Status() guard.Status {
	return guard.Status{Adapter: "rules", Breaker: "closed"}
}
