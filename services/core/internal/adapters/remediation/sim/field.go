package sim

import (
	"context"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// SetField mirrors a GitOps-synced field value into the simulated cluster so telemetry after the
// action (PostAction) sees the same state the controller applied.
func (s *Sim) SetField(ctx context.Context, kind, name, field, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sc, err := s.src.Scenario(ctx, ports.ScenarioFrom(ctx))
	if err != nil {
		return err
	}
	c := s.cluster(ctx, sc)
	obj := kind + "/" + name
	if c.cfg[obj] == nil {
		c.cfg[obj] = map[string]string{}
	}
	c.cfg[obj][field] = value
	return nil
}

var _ ports.FieldMirror = (*Sim)(nil)
