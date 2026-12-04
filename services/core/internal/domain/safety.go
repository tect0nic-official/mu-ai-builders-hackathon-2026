package domain

import (
	"regexp"
	"strings"
	"time"
)

// Guard names (appear in refusals and history).
const (
	GuardHumanRecency = "human_recency"
	GuardEmergency    = "emergency_pattern"
	GuardSelfHeal     = "self_heal_ownership"
	GuardSyncWindow   = "sync_window"
	GuardIdempotency  = "idempotency"
	GuardKillSwitch   = "kill_switch"
	GuardBlastRadius  = "blast_radius"
	GuardAutonomy     = "autonomy_level"
	GuardApproval     = "approval"
)

// ChangeInfo describes the most recent change on the action's target object.
type ChangeInfo struct {
	Author    string
	IsHuman   bool
	ChangedAt time.Time
	Message   string
}

// ApprovalInfo records a human decision on the exact action.
type ApprovalInfo struct {
	ActionID    string
	Approver    string
	Approved    bool
	RequestedAt time.Time
	DecidedAt   time.Time
}

// SafetyContext is everything a guard may inspect. Guards are pure.
type SafetyContext struct {
	Now              time.Time
	Action           Action
	TargetPath       string // repo-relative path the action touches, e.g. infra/mesh/destinationrules/x.yaml
	Change           *ChangeInfo
	SyncWindowDenied bool
	SyncWindowName   string
	DuplicateKey     bool // idempotency key already applied
	KillSwitch       bool
	Autonomy         Autonomy // incident autonomy as configured by humans
	RequiredAutonomy Autonomy // level the action needs to run unattended
	MaxBlast         BlastLevel
	Approval         *ApprovalInfo
	ApprovalTimeout  time.Duration
}

// Guard is one link in the Chain of Responsibility.
type Guard interface {
	Name() string
	// Check returns nil to pass, or a refusal.
	Check(c *SafetyContext) *Refusal
}

// Chain evaluates guards in order and returns the first refusal.
type Chain []Guard

func (ch Chain) Evaluate(c *SafetyContext) *Refusal {
	for _, g := range ch {
		if r := g.Check(c); r != nil {
			if r.Guard == "" {
				r.Guard = g.Name()
			}
			return r
		}
	}
	return nil
}

// EffectiveAutonomy applies the kill switch. Model output never raises autonomy:
// a proposal is honoured only if it does not exceed the human-set level.
func EffectiveAutonomy(configured Autonomy, kill bool) Autonomy {
	if kill || !configured.Valid() {
		return L0
	}
	return configured
}

// ClampAutonomy returns the lower of current and proposed; proposals can only lower.
func ClampAutonomy(current, proposed Autonomy) Autonomy {
	if !proposed.Valid() || !current.AtLeast(proposed) {
		return current
	}
	return proposed
}

type humanRecency struct{ hold time.Duration }

func (humanRecency) Name() string { return GuardHumanRecency }
func (g humanRecency) Check(c *SafetyContext) *Refusal {
	ch := c.Change
	if ch == nil || !ch.IsHuman {
		return nil
	}
	age := c.Now.Sub(ch.ChangedAt)
	if age < g.hold { // exactly hold minutes old is no longer recent
		return &Refusal{Guard: GuardHumanRecency, Reason: "target changed by human " + ch.Author + " " + FormatDuration(age.Truncate(time.Second)) + " ago (hold " + FormatDuration(g.hold) + "); will not act automatically"}
	}
	return nil
}

type emergency struct{ re *regexp.Regexp }

func (emergency) Name() string { return GuardEmergency }
func (g emergency) Check(c *SafetyContext) *Refusal {
	if g.re == nil || c.Change == nil {
		return nil
	}
	if g.re.MatchString(c.Change.Message) {
		return &Refusal{Guard: GuardEmergency, Reason: "target change is an emergency change (" + g.re.String() + "); human decision required"}
	}
	return nil
}

type selfHeal struct{ ctrls []Controller }

func (selfHeal) Name() string { return GuardSelfHeal }
func (g selfHeal) Check(c *SafetyContext) *Refusal {
	for _, k := range g.ctrls {
		if k.SelfHeal && pathUnder(c.TargetPath, k.Path) {
			return &Refusal{Guard: GuardSelfHeal, Reason: "GitOps controller " + k.Name + " self-heals " + k.Path + "; acting would fight it", Escalate: true}
		}
	}
	return nil
}

func pathUnder(p, root string) bool {
	p, root = strings.Trim(p, "/"), strings.Trim(root, "/")
	if root == "" || p == "" {
		return false
	}
	return p == root || strings.HasPrefix(p, root+"/")
}

type syncWindow struct{}

func (syncWindow) Name() string { return GuardSyncWindow }
func (syncWindow) Check(c *SafetyContext) *Refusal {
	if c.SyncWindowDenied {
		return &Refusal{Guard: GuardSyncWindow, Reason: "sync window " + c.SyncWindowName + " denies sync"}
	}
	return nil
}

type idempotency struct{}

func (idempotency) Name() string { return GuardIdempotency }
func (idempotency) Check(c *SafetyContext) *Refusal {
	if c.DuplicateKey {
		return &Refusal{Guard: GuardIdempotency, Reason: "idempotency key already applied"}
	}
	return nil
}

type killSwitch struct{}

func (killSwitch) Name() string { return GuardKillSwitch }
func (killSwitch) Check(c *SafetyContext) *Refusal {
	if c.KillSwitch {
		return &Refusal{Guard: GuardKillSwitch, Reason: "kill switch engaged: all incidents at L0"}
	}
	return nil
}

type blastRadius struct{}

func (blastRadius) Name() string { return GuardBlastRadius }
func (blastRadius) Check(c *SafetyContext) *Refusal {
	if c.MaxBlast != "" && c.Action.BlastRadius.rank() > c.MaxBlast.rank() {
		return &Refusal{Guard: GuardBlastRadius, Reason: "action blast radius " + string(c.Action.BlastRadius) + " exceeds allowed " + string(c.MaxBlast)}
	}
	return nil
}

type autonomy struct{}

func (autonomy) Name() string { return GuardAutonomy }
func (autonomy) Check(c *SafetyContext) *Refusal {
	eff := EffectiveAutonomy(c.Autonomy, c.KillSwitch)
	req := c.RequiredAutonomy
	if !req.Valid() {
		req = L2
	}
	if c.Action.Kind == ActEscalate {
		return nil
	}
	if eff == L0 || eff == L1 || !eff.AtLeast(req) {
		// L1 may only suggest; below the action's level a human must run it.
		if eff == L0 || eff == L1 {
			return &Refusal{Guard: GuardAutonomy, Reason: "autonomy " + string(eff) + " may not execute; action needs " + string(req)}
		}
		return &Refusal{Guard: GuardAutonomy, Reason: "autonomy " + string(eff) + " below required " + string(req)}
	}
	return nil
}

type approval struct{}

func (approval) Name() string { return GuardApproval }
func (approval) Check(c *SafetyContext) *Refusal {
	needs := c.Action.RequiresApproval
	if !needs {
		return nil
	}
	a := c.Approval
	if a == nil || a.ActionID != c.Action.ID {
		if a != nil && c.ApprovalTimeout > 0 && c.Now.Sub(a.RequestedAt) >= c.ApprovalTimeout {
			return approvalTimeout()
		}
		return &Refusal{Guard: GuardApproval, Reason: "named human approval of this exact action required"}
	}
	if !a.Approved {
		if c.ApprovalTimeout > 0 && a.DecidedAt.IsZero() && c.Now.Sub(a.RequestedAt) >= c.ApprovalTimeout {
			return approvalTimeout()
		}
		return &Refusal{Guard: GuardApproval, Reason: "approval not granted"}
	}
	if a.Approver == "" {
		return &Refusal{Guard: GuardApproval, Reason: "approval has no named approver"}
	}
	return nil
}

func approvalTimeout() *Refusal {
	return &Refusal{Guard: GuardApproval, Reason: "approval timed out; escalating, never auto-approved", Escalate: true}
}

// NewSafetyChain builds the statement's chain: human-recency, emergency,
// self-heal ownership, sync window, idempotency, kill switch, blast radius,
// autonomy level, approval. emergencyPattern may be empty to disable that guard.
func NewSafetyChain(p SafetyPolicy) (Chain, error) {
	var re *regexp.Regexp
	if p.EmergencyPattern != "" {
		var err error
		re, err = regexp.Compile(p.EmergencyPattern)
		if err != nil {
			return nil, &ValidationError{Fields: map[string]string{"emergency_pattern": err.Error()}}
		}
	}
	return Chain{
		humanRecency{p.HumanChangeHold}, emergency{re}, selfHeal{p.Controllers}, syncWindow{},
		idempotency{}, killSwitch{}, blastRadius{}, autonomy{}, approval{},
	}, nil
}
