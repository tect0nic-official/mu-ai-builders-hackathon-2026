// Package reasoningstub is a placeholder ports.Reasoning that never claims a cause.
// The factory swaps it for the real rules/llm/fault adapters.
package reasoningstub

import (
	"context"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

type Stub struct{}

func (Stub) Attribute(ctx context.Context, in ports.AttributionRequest) (domain.Attribution, error) {
	if err := ctx.Err(); err != nil {
		return domain.Attribution{}, err
	}
	return domain.Attribution{
		Confidence:       "insufficient_evidence",
		Narrative:        "stub reasoning adapter: no attribution attempted; operator review required",
		ReasoningAdapter: "rules",
		Status:           "proposed",
		Evidence:         []domain.Evidence{},
		RuledOut:         []domain.RuledOut{},
		InjectionFlags:   []domain.InjectionFlag{},
	}, nil
}

var _ ports.Reasoning = Stub{}
