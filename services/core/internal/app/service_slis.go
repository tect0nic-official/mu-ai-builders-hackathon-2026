package app

import (
	"context"
	"errors"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

// ServiceSLIConfig is the config-driven part of the per-service SLIs.
type ServiceSLIConfig struct {
	Routes    []domain.RouteService
	Objective func(service string) float64 // 0 = use the edge default
}

// ServiceSLIs computes per-service edge SLIs for a scenario. Pure reads: it works even
// when the monitored service is fully down, and a service without data is no_data.
func (s *Service) ServiceSLIs(ctx context.Context, scenario string, cfg ServiceSLIConfig) ([]domain.ServiceSLI, error) {
	if scenario == "" {
		return nil, &domain.ValidationError{Fields: map[string]string{"scenario": "required"}}
	}
	sc, err := s.d.Scenarios.Scenario(ctx, scenario)
	if err != nil {
		return nil, err
	}
	slo, ok := s.d.Policy.Services[s.edge]
	if !ok {
		return nil, errors.New("edge service missing from policy")
	}
	specs := make([]domain.ServiceSpec, 0, len(sc.Services))
	for _, sv := range sc.Services {
		sp := domain.ServiceSpec{Name: sv.Name, UserPath: sv.EdgePath}
		if cfg.Objective != nil {
			sp.Objective = cfg.Objective(sv.Name)
		}
		specs = append(specs, sp)
	}
	return domain.ComputeServiceSLIs(domain.ServiceSLIInput{Specs: specs, Routes: cfg.Routes, Default: slo.Objective, MeasuredAt: slo.MeasuredAt,
		WindowStart: sc.WindowStart, WindowEnd: sc.WindowEnd, BudgetWindow: time.Duration(slo.WindowDays) * 24 * time.Hour,
		LadderAssume: s.d.Policy.LadderAssume, Rules: s.d.Policy.Rules, Tiers: s.d.Policy.Tiers, Observations: sc.Observations})
}
