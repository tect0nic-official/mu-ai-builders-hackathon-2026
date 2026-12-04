package reasoning

import (
	"context"
	"strings"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/guard"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/llm"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/replay"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/rules"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// chain is llm -> replay -> rules. The llm adapter's breaker, timeout and key pool are
// untouched; when it degrades to rules, recorded model output is tried (through the same
// guard) before the deterministic rules narrative is accepted. Status stays the llm
// adapter's, so readiness remains truthful (degraded/down).
type chain struct {
	llm    *llm.Adapter
	rules  *rules.Adapter
	replay *replay.Adapter
	order  []string // fallback steps after llm: replay, rules
}

func (c *chain) Status() guard.Status { return c.llm.Status() }

func (c *chain) Attribute(ctx context.Context, req ports.AttributionRequest) (domain.Attribution, error) {
	at, err := c.llm.Attribute(ctx, req)
	if err != nil || at.ReasoningAdapter != "rules" || !strings.HasPrefix(at.Narrative, "[degraded:") {
		return at, err
	}
	for _, step := range c.order {
		switch step {
		case "replay":
			res, rerr := c.rules.Compute(ctx, req)
			if rerr != nil {
				return at, nil
			}
			got, reason, ok := c.replay.Lookup(req.Incident.ID, res, req.Incident.Scenario)
			if ok {
				why, _, _ := strings.Cut(strings.TrimPrefix(at.Narrative, "[degraded: "), "; deterministic rules")
				got.Narrative = "[fallback: llm unavailable (" + why + "); recorded model output replayed] " + got.Narrative
				return got, nil
			}
			at.Narrative = "[replay unavailable: " + reason + "] " + at.Narrative
		case "rules":
			return at, nil
		}
	}
	return at, nil
}
