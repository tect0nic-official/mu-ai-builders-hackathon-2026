// Package sim is a simulated cluster: it applies actions to a config state derived
// from scenario fixtures. Actions are reversible (Compensate) and idempotent per key.
package sim

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// ErrFailed means the applied change did not heal the system (e.g. prior revision also broken).
var ErrFailed = errors.New("remediation failed health check")

type result struct {
	before, after string
	err           error
	snapshot      map[string]string // field -> prior value ("" key absent => delete)
	obj           string
	mitigation    domain.ActionKind
	compensated   bool
}

type cluster struct {
	base        map[string]map[string]string // state the fixture ended in, before any platform action
	cfg         map[string]map[string]string
	mitigations map[string]map[domain.ActionKind]bool
}

type Sim struct {
	src      ports.ScenarioSource
	mu       sync.Mutex
	clusters map[string]*cluster
	results  map[string]*result
	applied  int
}

func New(src ports.ScenarioSource) *Sim {
	return &Sim{src: src, clusters: map[string]*cluster{}, results: map[string]*result{}}
}

// Applied counts distinct non-dry-run applications (test observability).
func (s *Sim) Applied() int { s.mu.Lock(); defer s.mu.Unlock(); return s.applied }

func (s *Sim) cluster(ctx context.Context, sc *ports.Scenario) *cluster {
	if c, ok := s.clusters[sc.ID]; ok {
		return c
	}
	c := &cluster{cfg: map[string]map[string]string{}, mitigations: map[string]map[domain.ActionKind]bool{}}
	ch := append([]ports.Change(nil), sc.Changes...)
	sort.SliceStable(ch, func(i, j int) bool { return ch[i].At.Before(ch[j].At) })
	for _, x := range ch {
		o := x.ObjectKind + "/" + x.ObjectName
		if c.cfg[o] == nil {
			c.cfg[o] = map[string]string{}
		}
		c.cfg[o][x.Field] = x.CurrentValue
	}
	c.base = map[string]map[string]string{}
	for o, m := range c.cfg {
		c.base[o] = map[string]string{}
		for k, v := range m {
			c.base[o][k] = v
		}
	}
	s.clusters[sc.ID] = c
	return c
}

func render(m map[string]string) string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	parts := make([]string, len(ks))
	for i, k := range ks {
		parts[i] = k + "=" + m[k]
	}
	return strings.Join(parts, ";")
}

func (s *Sim) Apply(ctx context.Context, a domain.Action, key string, dryRun bool) (string, string, error) {
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	scID := ports.ScenarioFrom(ctx)
	rk := scID + "\x00" + key
	if r, ok := s.results[rk]; ok && !dryRun {
		return r.before, r.after, r.err
	}
	sc, err := s.src.Scenario(ctx, scID)
	if err != nil {
		return "", "", err
	}
	c := s.cluster(ctx, sc)
	r := &result{}
	obj := a.Target
	switch a.Kind {
	case domain.ActEscalate:
		r.before, r.after = "n/a", "escalated to human"
	case domain.ActRollBack:
		kind, name, _ := strings.Cut(obj, "/")
		var latest []ports.Change
		for _, ch := range sc.Changes {
			if ch.ObjectKind != kind || ch.ObjectName != name || isRevert(ch, sc.Changes) {
				continue
			}
			if len(latest) > 0 && ch.At.After(latest[0].At) {
				latest = nil
			}
			if len(latest) == 0 || ch.At.Equal(latest[0].At) {
				latest = append(latest, ch)
			}
		}
		if len(latest) == 0 {
			return "", "", &domain.NotFoundError{Kind: "revision for target", ID: obj}
		}
		cur, prior := c.cfg[obj], map[string]string{}
		r.snapshot, r.obj = map[string]string{}, obj
		for _, ch := range latest {
			prior[ch.Field] = ch.PreviousValue
			r.snapshot[ch.Field] = cur[ch.Field]
		}
		before := map[string]string{}
		for f := range prior {
			before[f] = cur[f]
		}
		r.before, r.after = render(before), render(prior)
		if sc.RemediationFails != "" {
			r.err = fmt.Errorf("%w: %s", ErrFailed, sc.RemediationFails)
		}
		if !dryRun {
			for f, v := range prior {
				cur[f] = v
			}
		}
	default:
		if c.mitigations[obj] == nil {
			c.mitigations[obj] = map[domain.ActionKind]bool{}
		}
		r.obj, r.mitigation = obj, a.Kind
		r.before, r.after = string(a.Kind)+"=off", string(a.Kind)+"=on"
		if !dryRun {
			c.mitigations[obj][a.Kind] = true
		}
	}
	if !dryRun {
		s.results[rk] = r
		s.applied++
	}
	return r.before, r.after, r.err
}

// Compensate restores the pre-Apply state for key; calling it twice is a no-op.
func (s *Sim) Compensate(ctx context.Context, a domain.Action, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	scID := ports.ScenarioFrom(ctx)
	r, ok := s.results[scID+"\x00"+key]
	if !ok || r.compensated {
		return nil
	}
	c := s.clusters[scID]
	if c == nil {
		return nil
	}
	for f, v := range r.snapshot {
		c.cfg[r.obj][f] = v
	}
	if r.mitigation != "" {
		delete(c.mitigations[r.obj], r.mitigation)
	}
	r.compensated = true
	return nil
}

var _ ports.Remediation = (*Sim)(nil)

// isRevert reports whether ch undoes an earlier change to the same field (its previous and
// current values swap the earlier change's). A revert is never itself the change to roll back.
func isRevert(ch ports.Change, all []ports.Change) bool {
	for _, o := range all {
		if o.ObjectKind == ch.ObjectKind && o.ObjectName == ch.ObjectName && o.Field == ch.Field && o.At.Before(ch.At) &&
			o.PreviousValue == ch.CurrentValue && o.CurrentValue == ch.PreviousValue {
			return true
		}
	}
	return false
}
