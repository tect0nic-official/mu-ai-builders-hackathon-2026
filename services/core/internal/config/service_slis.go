package config

import "github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"

// ServiceSLIs configures per-service edge SLIs: which route belongs to which service,
// and optional per-service objective overrides (default: the edge service objective).
type ServiceSLIs struct {
	RouteServices []struct {
		Prefix  string `yaml:"prefix"`
		Service string `yaml:"service"`
	} `yaml:"route_services"`
	Objectives map[string]float64 `yaml:"objectives"`
}

func (s *SLO) RouteServices() []domain.RouteService {
	out := make([]domain.RouteService, 0, len(s.ServiceSLIs.RouteServices))
	for _, r := range s.ServiceSLIs.RouteServices {
		out = append(out, domain.RouteService{Prefix: r.Prefix, Service: r.Service})
	}
	return out
}

func (s *SLO) ServiceObjective(name string) float64 { return s.ServiceSLIs.Objectives[name] }
