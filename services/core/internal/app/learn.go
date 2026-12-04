package app

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

// calibrationReporter is implemented by instruments that export R14 calibration gauges.
type calibrationReporter interface {
	Calibration(bucket string, accuracy float64)
}

func (s *Service) corrections(ctx context.Context) ([]domain.CorrectionRecord, error) {
	cs, err := s.d.Store.Corrections(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.CorrectionRecord, 0, len(cs))
	for _, c := range cs {
		if c.Field != "attribution" {
			continue
		}
		r := domain.CorrectionRecord{IncidentID: c.IncidentID, Actor: c.Actor, Reason: c.Reason, At: c.At}
		if json.Unmarshal(c.From, &r.From) != nil {
			continue
		}
		if len(c.To) > 0 && string(c.To) != "null" {
			var to domain.Attribution
			if json.Unmarshal(c.To, &to) != nil {
				continue
			}
			r.To = &to
		}
		out = append(out, r)
	}
	return out, nil
}

// Calibration reports per-confidence-bucket accuracy and the Brier score over reviewed attributions.
func (s *Service) Calibration(ctx context.Context) (domain.Calibration, error) {
	incs, err := s.d.Store.ListIncidents(ctx, "", "", "")
	if err != nil {
		return domain.Calibration{}, err
	}
	recs, err := s.corrections(ctx)
	if err != nil {
		return domain.Calibration{}, err
	}
	cal := domain.ComputeCalibration(incs, recs, s.d.Policy.ConfidenceProb)
	if rep, ok := s.d.Instrument.(calibrationReporter); ok {
		for _, b := range cal.Buckets {
			rep.Calibration(b.Confidence, b.Accuracy)
		}
		if cal.Brier != nil {
			rep.Calibration("brier", *cal.Brier)
		}
	}
	return cal, nil
}

// Review builds the post-incident review. The narrative polish is optional and guarded:
// it can only add a bounded Narrative field and never alters the deterministic sections.
func (s *Service) Review(ctx context.Context, id string) (domain.PIR, error) {
	inc, err := s.Incident(ctx, id)
	if err != nil {
		return domain.PIR{}, err
	}
	hist, err := s.d.Store.History(ctx, id)
	if err != nil {
		return domain.PIR{}, err
	}
	recs, err := s.corrections(ctx)
	if err != nil {
		return domain.PIR{}, err
	}
	pir := domain.BuildPIR(inc, hist, recs)
	if s.d.Polisher != nil {
		pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if n, perr := s.d.Polisher(pctx, pir.Markdown); perr == nil {
			n = strings.TrimSpace(n)
			if len(n) > 0 && len(n) <= 4000 {
				pir.Narrative = n
			}
		}
	}
	return pir, nil
}
