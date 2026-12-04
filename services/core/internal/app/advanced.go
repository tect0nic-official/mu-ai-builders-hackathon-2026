package app

import (
	"context"
	"fmt"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// counterConfig is the policy's counter configuration bound to the edge service.
func (s *Service) counterConfig() domain.CounterSLOConfig {
	cfg := s.d.Policy.Counters
	cfg.Service = s.edge
	if sv, ok := s.d.Policy.Services[s.edge]; ok {
		cfg.Objective = sv.Objective
		if sv.BudgetingMethod != "" {
			cfg.Method = sv.BudgetingMethod
		}
	}
	if len(cfg.Tiers) == 0 {
		cfg.Tiers = s.d.Policy.Tiers
	}
	return cfg
}

// observeCounters evaluates a Part II scenario's counters and derives the
// incident indicator and severity from the evaluation.
func (s *Service) observeCounters(sc *ports.Scenario) (domain.Indicator, *domain.SLOEval, domain.Severity, error) {
	cfg := s.counterConfig()
	cfg.Start = sc.WindowStart
	if sc.Step > 0 {
		cfg.Step = sc.Step
	}
	ev, err := domain.EvaluateCounters(cfg, sc.Counters)
	if err != nil {
		return domain.Indicator{}, nil, "", err
	}
	ev.EvidenceGaps = evidenceGaps(sc, ev)
	ind := domain.Indicator{Service: s.edge, MeasuredAt: s.d.Policy.Services[s.edge].MeasuredAt, Objective: cfg.Objective,
		WindowStart: sc.WindowStart, WindowEnd: sc.WindowEnd, Exclusions: []domain.ExclusionResult{}, Ladder: []domain.LadderResult{}}
	if len(ev.SLIs) == 0 || ev.SLIs[0].Kind != "availability" {
		ind.NoData = true
		return ind, &ev, domain.Sev3, nil
	}
	av := ev.SLIs[0]
	ind.RawRequests, ind.RawErrors = av.Events, av.Errors
	if av.Events > 0 {
		ind.RawErrorRate = float64(av.Errors) / float64(av.Events)
	}
	ind.UserVisible = domain.UserVisible{Requests: av.Events, Errors: av.Errors, ErrorRate: ind.RawErrorRate}
	paging, subsetFire := false, false
	for _, t := range av.Tiers {
		ind.Ladder = append(ind.Ladder, domain.LadderResult{Tier: t.Tier, Factor: t.Factor, Long: t.Long, Short: t.Short,
			LongBurn: t.LongBurn, ShortBurn: t.ShortBurn, Firing: t.Firing, InsufficientData: t.State == "no_data" || t.State == "insufficient_data"})
		if t.LongBurn != nil && ind.BurnRate == 0 {
			ind.BurnRate = *t.LongBurn
		}
	}
	for _, a := range ev.Alerts {
		if a.Action != "page" {
			continue
		}
		if a.Kind == "burn" && a.Key == "" {
			paging = true
		} else {
			subsetFire = true
		}
	}
	if period := time.Duration(s.d.Policy.Services[s.edge].WindowDays) * 24 * time.Hour; period > 0 {
		ind.BudgetConsumed = ind.RawErrorRate / (1 - cfg.Objective) * float64(time.Duration(ev.Points)*cfg.Step) / float64(period)
	}
	sev := domain.Sev3
	switch {
	case paging:
		sev = domain.Sev1
	case subsetFire:
		sev = domain.Sev2
	}
	return ind, &ev, sev, nil
}

// SLOExport renders the configured SLOs as OpenSLO YAML or Prometheus rules.
func (s *Service) SLOExport(format string) (string, error) {
	cfg := s.counterConfig()
	switch format {
	case "openslo":
		return domain.ExportOpenSLO(cfg), nil
	case "prometheus":
		return domain.ExportPrometheus(cfg), nil
	}
	return "", &domain.ValidationError{Fields: map[string]string{"format": fmt.Sprintf("unsupported %q; use openslo or prometheus", format)}}
}

// EvaluateScenarioSLO recomputes the counter evaluation (e.g. after an objective change).
func (s *Service) EvaluateScenarioSLO(ctx context.Context, id string) (*domain.SLOEval, error) {
	sc, err := s.d.Scenarios.Scenario(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(sc.Counters) == 0 {
		return nil, &domain.ValidationError{Fields: map[string]string{"scenario": "has no counter series"}}
	}
	_, ev, _, err := s.observeCounters(sc)
	return ev, err
}

func evidenceGaps(sc *ports.Scenario, ev domain.SLOEval) []string {
	var out []string
	if sc.TraceSpans == 0 {
		out = append(out, "traces: no spans retained (sampled out or never ingested)")
	}
	logs := 0
	for _, e := range sc.Evidence {
		if e.Kind == "log" {
			logs++
		}
	}
	if logs == 0 {
		out = append(out, "logs: no proxy or application log lines in the window")
	}
	if len(sc.Changes) == 0 {
		out = append(out, "changes: no change events with a field-level diff")
	}
	for _, g := range ev.Gaps {
		out = append(out, fmt.Sprintf("metrics: scrape gap %s to %s (%d points)", g.Start.Format(time.RFC3339), g.End.Format(time.RFC3339), g.Points))
	}
	return out
}
