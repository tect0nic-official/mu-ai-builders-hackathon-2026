package app

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// sloState is the live objective/window/ladder. nil cur means the configuration file baseline.
type sloState struct {
	mu     sync.RWMutex
	cur    *domain.SLOSettings
	pinned bool // recompute copies never re-read the store
}

func (s *Service) baseline() domain.SLOSettings {
	sv := s.d.Policy.Services[s.edge]
	return domain.SLOSettings{Objective: sv.Objective, WindowDays: sv.WindowDays, Ladder: s.d.Policy.Tiers}
}

// activeSLO is the effective setting: the stored override when present, else config.
func (s *Service) activeSLO() domain.SLOSettings {
	s.slo.mu.RLock()
	defer s.slo.mu.RUnlock()
	if s.slo.cur != nil {
		return *s.slo.cur
	}
	return s.baseline()
}

// edgeSLO is the edge service's SLO with the live objective and window applied.
func (s *Service) edgeSLO() (domain.ServiceSLO, bool) {
	sv, ok := s.d.Policy.Services[s.edge]
	if !ok {
		return sv, false
	}
	a := s.activeSLO()
	sv.Objective, sv.WindowDays = a.Objective, a.WindowDays
	return sv, true
}

func (s *Service) tiers() []domain.LadderTier { return s.activeSLO().Ladder }

// refreshSLO adopts a newer stored version (written by this or another replica).
func (s *Service) refreshSLO(ctx context.Context) {
	if s.slo.pinned {
		return
	}
	st, ok := s.d.Store.(interface {
		ActiveSLO(context.Context) (domain.SLOSettings, bool, error)
	})
	if !ok {
		return
	}
	cur, found, err := st.ActiveSLO(ctx)
	if err != nil || !found {
		return
	}
	s.slo.mu.Lock()
	if s.slo.cur == nil || s.slo.cur.Version != cur.Version {
		c := cur
		s.slo.cur = &c
	}
	s.slo.mu.Unlock()
}

// ActiveSLO returns the effective SLO settings (version 0 = config file baseline).
func (s *Service) ActiveSLO(ctx context.Context) domain.SLOSettings {
	s.refreshSLO(ctx)
	return s.activeSLO()
}

func (w evStore) ActiveSLO(ctx context.Context) (domain.SLOSettings, bool, error) {
	if st, ok := w.Store.(ports.SLOStore); ok {
		return st.ActiveSLO(ctx)
	}
	return domain.SLOSettings{}, false, nil
}

func (t *evTx) ActiveSLO() (domain.SLOSettings, bool, error) {
	if x, ok := t.Tx.(ports.SLOTx); ok {
		return x.ActiveSLO()
	}
	return domain.SLOSettings{}, false, nil
}

func (t *evTx) SetSLO(s domain.SLOSettings) (int, error) {
	if x, ok := t.Tx.(ports.SLOTx); ok {
		return x.SetSLO(s)
	}
	return 0, fmt.Errorf("store does not persist SLO settings")
}

// SLOReq changes the live SLO; omitted fields keep their current value.
type SLOReq struct {
	Objective      *float64          `json:"objective,omitempty"`
	WindowDays     *int              `json:"window_days,omitempty"`
	Ladder         []domain.TierSpec `json:"ladder,omitempty"`
	IdempotencyKey string            `json:"idempotency_key,omitempty"`
}

type recomputed struct {
	id  string
	ind domain.Indicator
	slo *domain.SLOEval
}

// SetSLO validates and persists a new SLO version and recomputes every open incident's indicator,
// budget and ladder from stored scenario data (no re-ingest). The id argument is unused (PUT /slo).
func (s *Service) SetSLO(ctx context.Context, a Actor, key, _ string, req SLOReq) (Result, error) {
	f := map[string]string{}
	if key == "" {
		key = req.IdempotencyKey
	}
	req.IdempotencyKey = ""
	validKey(key, f)
	domain.ValidateSLOScalars(req.Objective, req.WindowDays, f)
	var ladder []domain.LadderTier
	if req.Ladder != nil {
		ladder = domain.BuildLadder(req.Ladder, f)
	}
	if req.Objective == nil && req.WindowDays == nil && req.Ladder == nil && len(f) == 0 {
		f["body"] = "provide at least one of objective, window_days, ladder"
	}
	if len(f) > 0 {
		return Result{}, &domain.ValidationError{Fields: f}
	}
	if err := need(a, "approver"); err != nil {
		return Result{}, err
	}
	s.refreshSLO(ctx)
	next := s.activeSLO()
	if req.Objective != nil {
		next.Objective = *req.Objective
	}
	if req.WindowDays != nil {
		next.WindowDays = *req.WindowDays
	}
	if ladder != nil {
		next.Ladder = ladder
	}
	next.UpdatedBy = a.Name
	changes, err := s.recomputeOpen(ctx, next)
	if err != nil {
		return Result{}, err
	}
	res, err := s.mutate(ctx, mutation{scope: "slo", key: key, hash: hashOf("slo.set", req), actor: a, op: "slo.set"}, func(tx ports.Tx) (int, any, error) {
		if err := tx.LockGlobal("slo"); err != nil {
			return 0, nil, err
		}
		old, found, err := activeIn(tx)
		if err != nil {
			return 0, nil, err
		}
		if !found {
			old = s.baseline()
		}
		if domain.SameSLO(old, next) {
			return 200, sloView(old, false), nil
		}
		ver, err := tx.(interface {
			SetSLO(domain.SLOSettings) (int, error)
		}).SetSLO(next)
		if err != nil {
			return 0, nil, err
		}
		next.Version = ver
		if err := s.hist(tx, "slo", domain.EvSLOChanged, a.Name, map[string]any{"old": sloPayload(old), "new": sloPayload(next), "actor": a.Name, "version": ver, "source": "api"}); err != nil {
			return 0, nil, err
		}
		for _, c := range changes {
			inc, err := tx.Incident(c.id)
			if err != nil {
				continue
			}
			prevBurn, prevObj := inc.Indicator.BurnRate, inc.Indicator.Objective
			inc.Indicator, inc.SLOEval, inc.BudgetConsumed = c.ind, c.slo, c.ind.BudgetConsumed
			if inc.Summary != "" {
				inc.Summary = fmt.Sprintf("%s: %.2f%% user-visible errors (raw %.2f%%), burn %.1fx, scenario %s", inc.Service, c.ind.UserVisible.ErrorRate*100, c.ind.RawErrorRate*100, c.ind.BurnRate, inc.Scenario)
			}
			if err := tx.SaveIncident(normalize(inc)); err != nil {
				return 0, nil, err
			}
			if err := s.hist(tx, c.id, domain.EvIndicatorComputed, a.Name, map[string]any{"reason": "slo_changed", "slo_version": ver, "objective": c.ind.Objective, "previous_objective": prevObj,
				"burn_rate": c.ind.BurnRate, "previous_burn_rate": prevBurn, "budget_consumed_fraction": c.ind.BudgetConsumed, "budget_remaining_fraction": c.ind.BudgetRemainingFraction}); err != nil {
				return 0, nil, err
			}
		}
		out := sloView(next, true)
		out["recomputed_incidents"] = len(changes)
		return 200, out, nil
	})
	s.refreshSLO(ctx)
	return res, err
}

func activeIn(tx ports.Tx) (domain.SLOSettings, bool, error) {
	if x, ok := tx.(ports.SLOTx); ok {
		return x.ActiveSLO()
	}
	return domain.SLOSettings{}, false, nil
}

func sloPayload(v domain.SLOSettings) map[string]any {
	return map[string]any{"objective": v.Objective, "window_days": v.WindowDays, "ladder": domain.LadderView(v.Ladder), "version": v.Version}
}

func sloView(v domain.SLOSettings, changed bool) map[string]any {
	m := sloPayload(v)
	m["changed"] = changed
	m["updated_by"] = v.UpdatedBy
	if !v.UpdatedAt.IsZero() {
		m["updated_at"] = v.UpdatedAt
	}
	return m
}

// recomputeOpen re-measures every unresolved incident under the candidate settings, from stored scenario data.
func (s *Service) recomputeOpen(ctx context.Context, next domain.SLOSettings) ([]recomputed, error) {
	list, err := s.d.Store.ListIncidents(ctx, "", "", "")
	if err != nil {
		return nil, err
	}
	tmp := &Service{d: s.d, edge: s.edge, slo: &sloState{cur: &next, pinned: true}}
	var out []recomputed
	for _, inc := range list {
		if inc.Status == domain.StatusResolved {
			continue
		}
		sc, err := s.d.Scenarios.Scenario(ctx, inc.Scenario)
		if err != nil {
			continue // scenario no longer available: keep the stored indicator
		}
		var r recomputed
		r.id = inc.ID
		if len(sc.Counters) > 0 {
			r.ind, r.slo, _, err = tmp.observeCounters(sc)
			domain.ApplyBudget(&r.ind, time.Duration(next.WindowDays)*24*time.Hour)
		} else {
			var res domain.SLIResult
			res, err = tmp.observe(ctx, sc)
			r.ind = res.Indicator
		}
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}
