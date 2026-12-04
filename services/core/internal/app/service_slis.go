package app

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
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
	if len(sc.Services) == 0 && len(sc.Counters) > 0 {
		return s.counterServiceSLIs(sc), nil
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

// maxCounterServices bounds the per-service evaluation fan-out for counter scenarios.
const maxCounterServices = 32

const counterSLINote = "counter-based (mesh istio_requests_total), not edge SLI"

// counterServiceSLIs derives one row per destination_service seen in the mesh request
// counters (Part II scenarios have no edge observations). Evaluation reuses the same
// counter SLO engine as the incident indicator, bound to each service in turn.
func (s *Service) counterServiceSLIs(sc *ports.Scenario) []domain.ServiceSLI {
	base := s.counterConfig()
	reqName := base.RequestsName
	if reqName == "" {
		reqName = "istio_requests_total"
	}
	seen := map[string]bool{}
	var names []string
	for _, c := range sc.Counters {
		if c.Name != reqName || c.Labels["reporter"] != "destination" {
			continue
		}
		if d := c.Labels["destination_service"]; d != "" && !seen[d] {
			seen[d] = true
			names = append(names, d)
		}
	}
	// Edge service first, then alphabetical; bounded.
	sort.Slice(names, func(i, j int) bool {
		if (names[i] == s.edge) != (names[j] == s.edge) {
			return names[i] == s.edge
		}
		return names[i] < names[j]
	})
	if len(names) > maxCounterServices {
		names = names[:maxCounterServices]
	}
	out := make([]domain.ServiceSLI, 0, len(names))
	for _, name := range names {
		cfg := base
		cfg.Service = name
		cfg.Start = sc.WindowStart
		if sc.Step > 0 {
			cfg.Step = sc.Step
		}
		row := domain.ServiceSLI{Service: name, UserPath: true, Status: domain.StatusNoData, Objective: cfg.Objective, Source: "counter", Note: counterSLINote}
		ev, err := domain.EvaluateCounters(cfg, sc.Counters)
		if err != nil || len(ev.SLIs) == 0 || ev.SLIs[0].Kind != "availability" {
			out = append(out, row)
			continue
		}
		av := ev.SLIs[0]
		row.Requests, row.Errors = av.Events, av.Errors
		if av.Events > 0 {
			er := float64(av.Errors) / float64(av.Events)
			sli := 1 - er
			row.ErrorRate, row.SLI = &er, &sli
			row.Status = domain.StatusOK
		}
		paging, burning := false, false
		for _, t := range av.Tiers {
			if row.BurnRate == nil && t.LongBurn != nil {
				b := *t.LongBurn
				row.BurnRate = &b
			}
			if t.Firing {
				if t.Action == "page" {
					paging = true
				} else {
					burning = true
				}
			}
		}
		switch {
		case paging:
			row.Status = domain.StatusPage
		case burning && row.Status == domain.StatusOK:
			row.Status = domain.StatusBurning
		}
		out = append(out, row)
	}
	return out
}
