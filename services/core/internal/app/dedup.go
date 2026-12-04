package app

import (
	"context"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

// withDedup fills the §8 observation-dedup view: many raw alerts, one incident,
// the shared cause as primary and the rest linked as symptoms. Computed on read.
func (s *Service) withDedup(ctx context.Context, i domain.Incident) domain.Incident {
	i.Symptoms = []domain.Symptom{}
	if s.d.Scenarios == nil || i.Scenario == "" {
		return i
	}
	sc, err := s.d.Scenarios.Scenario(ctx, i.Scenario)
	if err != nil || sc == nil {
		return i
	}
	cause := ""
	if a := i.Attribution; a != nil && a.Confidence != domain.ConfInsufficient {
		cause = a.ObjectName
	}
	d := domain.CollapseStorm(sc.Alerts, s.d.Policy.Safety.ObsBucket, cause)
	i.ObservationsTotal, i.Deduplicated, i.Symptoms = d.Total, d.Deduplicated, d.Symptoms
	return i
}
