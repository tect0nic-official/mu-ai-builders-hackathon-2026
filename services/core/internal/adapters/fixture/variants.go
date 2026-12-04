package fixture

import (
	"context"
	"strings"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// R6 variants: "<base>-down" is the base scenario with the monitored service fully down
// (every user request fails); "<base>-dark" has no observations at all (no data).
func splitVariant(id string) (base, variant string, ok bool) {
	for _, v := range []string{"down", "dark"} {
		if b, found := strings.CutSuffix(id, "-"+v); found && b != "" {
			return b, v, true
		}
	}
	return "", "", false
}

// variantLocked must be called with s.mu held.
func (s *Source) variantLocked(ctx context.Context, id, base, variant string) (*ports.Scenario, error) {
	s.mu.Unlock()
	b, err := s.Scenario(ctx, base)
	s.mu.Lock()
	if err != nil {
		return nil, err
	}
	if sc, ok := s.cache[id]; ok {
		return sc, nil
	}
	cp := *b
	cp.ID, cp.Title = id, b.Title+" ("+variant+": monitored service "+map[string]string{"down": "fully down, 100% 5xx", "dark": "sends no data"}[variant]+")"
	if variant == "dark" {
		cp.Observations = nil
	} else {
		cp.Observations = make([]domain.Observation, len(b.Observations))
		copy(cp.Observations, b.Observations)
		for i := range cp.Observations {
			cp.Observations[i].Error = true
			cp.Observations[i].Canary, cp.Observations[i].MeshRejected = false, false
			cp.Observations[i].Attempt = 1
		}
	}
	if r, ok := s.raw[base]; ok {
		s.raw[id] = r
	}
	s.cache[id] = &cp
	return &cp, nil
}
