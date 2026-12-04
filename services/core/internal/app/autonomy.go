package app

import (
	"context"
	"fmt"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// AutonomyReq is the body of PATCH /incidents/{id}/autonomy.
type AutonomyReq struct {
	Keyed
	Autonomy domain.Autonomy `json:"autonomy"`
	Reason   string          `json:"reason"`
}

// SetAutonomy lets an approver set one incident's autonomy up to the configured maximum.
// The kill switch pins every incident at L0; the agent can never call this (approver role).
func (s *Service) SetAutonomy(ctx context.Context, a Actor, key, id string, req AutonomyReq) (Result, error) {
	f := map[string]string{}
	if key == "" {
		key = req.IdempotencyKey
	}
	req.IdempotencyKey = ""
	reasonField(f, req.Reason)
	switch {
	case !req.Autonomy.Valid():
		f["autonomy"] = "must be L0, L1, L2 or L3"
	case !s.d.Policy.MaxAutonomy.AtLeast(req.Autonomy):
		f["autonomy"] = fmt.Sprintf("exceeds configured maximum %s", s.d.Policy.MaxAutonomy)
	}
	m, err := s.begin(ctx, a, id, "autonomy", key, req, f)
	if err != nil {
		return Result{}, err
	}
	ctl, err := s.d.Store.Control(ctx)
	if err != nil {
		return Result{}, err
	}
	return s.mutate(ctx, m, func(tx ports.Tx) (int, any, error) {
		if isAgent(a.Name) {
			return 0, nil, &domain.ForbiddenError{RequiredRole: "approver", Reason: "an agent can never change autonomy"}
		}
		if err := need(a, "approver"); err != nil {
			return 0, nil, err
		}
		inc, err := tx.Incident(id)
		if err != nil {
			return 0, nil, err
		}
		if inc.Status == domain.StatusResolved {
			return 0, nil, wrap(inc, &domain.InvalidTransitionError{From: inc.Status, To: inc.Status})
		}
		if ctl.KillSwitch && req.Autonomy != domain.L0 {
			return 0, nil, &domain.ValidationError{Fields: map[string]string{"autonomy": "kill switch engaged: incidents are held at L0"}}
		}
		if inc.Autonomy != req.Autonomy {
			if err := s.hist(tx, id, domain.EvAutonomyChanged, a.Name, map[string]any{"from": string(inc.Autonomy), "to": string(req.Autonomy), "reason": req.Reason}); err != nil {
				return 0, nil, err
			}
			inc.Autonomy = req.Autonomy
		}
		if err := tx.SaveIncident(normalize(inc)); err != nil {
			return 0, nil, err
		}
		return 200, normalize(inc), nil
	})
}

// agentMayExecute is the agent-only gate in front of the safety chain: kill switch, takeover (L0/L1
// may not act), and the L3 scope rule. Only low-blast, reversible, idempotent actions run without a
// named human approval; everything else waits for one.
func (s *Service) agentMayExecute(inc domain.Incident, act domain.Action, kill bool, hist []domain.HistoryEvent) error {
	deny := func(guard, reason string) error {
		return &Detailed{Err: &domain.ApprovalMissingError{Status: inc.Status}, Status: inc.Status, Guard: guard, Detail: reason}
	}
	if kill {
		return deny(domain.GuardKillSwitch, "kill switch engaged: the agent may not execute")
	}
	eff := domain.EffectiveAutonomy(inc.Autonomy, kill)
	if eff == domain.L0 {
		return deny(domain.GuardTakeover, "incident is at L0 (human takeover): the agent may not execute")
	}
	if !eff.AtLeast(domain.L2) {
		return deny(domain.GuardAutonomy, "autonomy "+string(eff)+" may only suggest")
	}
	if s.humanApproved(inc, act, hist) {
		return nil // a named human decided on this exact action; autonomy >= L2 lets the agent carry it out
	}
	if req := s.d.Policy.Recovery.RequiredAutonomy(act.Kind); act.Kind != domain.ActEscalate && !eff.AtLeast(req) {
		return deny(domain.GuardAutonomy, "autonomy "+string(eff)+" is below the "+string(req)+" this action needs")
	}
	if !domain.L3Eligible(act) {
		return deny(domain.GuardAgentScope, "action is not low-blast, reversible and idempotent; it waits for a named human approval")
	}
	return nil
}

func (s *Service) humanApproved(inc domain.Incident, act domain.Action, hist []domain.HistoryEvent) bool {
	ap, _ := s.approvalFor(inc, act, hist)
	return ap != nil && ap.Approver != "" && !isAgent(ap.Approver)
}
