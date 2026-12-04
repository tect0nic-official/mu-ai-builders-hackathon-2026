package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

var idRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

// Source implements ports.ScenarioSource over a fixtures directory, caching parsed scenarios.
type Source struct {
	dir   string
	mu    sync.Mutex
	cache map[string]*ports.Scenario
	raw   map[string]*Scenario
}

func NewSource(dir string) *Source {
	return &Source{dir: dir, cache: map[string]*ports.Scenario{}, raw: map[string]*Scenario{}}
}

func (s *Source) Scenario(ctx context.Context, id string) (*ports.Scenario, error) {
	if !idRe.MatchString(id) {
		return nil, &domain.NotFoundError{Kind: "scenario", ID: id}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if sc, ok := s.cache[id]; ok {
		return sc, nil
	}
	if base, variant, ok := splitVariant(id); ok {
		sc, err := s.variantLocked(ctx, id, base, variant)
		if err != nil {
			return nil, err
		}
		return sc, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, err := LoadFile(filepath.Join(s.dir, "scenario-"+id+".compact.json"))
	if err != nil && isNotExist(err) {
		f, err = LoadAdvancedFile(filepath.Join(s.dir, "..", "advanced", "scenario-"+id+".json"), 60)
	}
	if err != nil {
		if isNotExist(err) {
			return nil, &domain.NotFoundError{Kind: "scenario", ID: id}
		}
		return nil, err
	}
	sc := convert(f)
	s.cache[id] = sc
	s.raw[id] = f
	return sc, nil
}

func (s *Source) Services(ctx context.Context) ([]ports.ServiceInfo, error) {
	ids, err := s.ids()
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	sc, err := s.Scenario(ctx, ids[0])
	if err != nil {
		return nil, err
	}
	return sc.Services, nil
}

func (s *Source) ids() ([]string, error) {
	m, err := filepath.Glob(filepath.Join(s.dir, "scenario-*.compact.json"))
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, p := range m {
		b := filepath.Base(p)
		ids = append(ids, strings.TrimSuffix(strings.TrimPrefix(b, "scenario-"), ".compact.json"))
	}
	sort.Strings(ids)
	return ids, nil
}

// Revisions returns the de-duplicated config revisions whose repo/path contains pathContains.
func (s *Source) Revisions(ctx context.Context, pathContains string) ([]ports.Change, error) {
	ids, err := s.ids()
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := []ports.Change{}
	for _, id := range ids {
		sc, err := s.Scenario(ctx, id)
		if err != nil {
			return nil, err
		}
		for _, c := range sc.Changes {
			if seen[c.ID] || !strings.Contains(c.Repository+"/"+c.Path, pathContains) {
				continue
			}
			seen[c.ID] = true
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out, nil
}

func isHuman(author string) bool {
	a := strings.ToLower(author)
	for _, bot := range []string{"bot", "argocd", "system", "automation"} {
		if strings.Contains(a, bot) {
			return false
		}
	}
	return true
}

func convert(f *Scenario) *ports.Scenario {
	sc := &ports.Scenario{ID: f.ID, Title: f.Title, WindowStart: f.Window.Start.UTC(), WindowEnd: f.Window.End.UTC(), Observations: f.Observations}
	sc.DecisionTime = sc.WindowEnd
	sc.Counters = f.Counters
	sc.ReasoningAdapter = f.ReasoningAdapter
	sc.Flap = detectFlap(f)
	sc.TraceSpans = len(f.Spans)
	for _, sp := range f.Spans {
		if sp.Status != "ERROR" {
			continue
		}
		svc, _ := sp.Attributes["server.address"].(string)
		if svc == "" {
			svc = sp.Service
		}
		kind, _ := sp.Attributes["response_flags"].(string)
		if kind == "" {
			kind = "error_span"
		}
		sc.Alerts = append(sc.Alerts, domain.ObsEvent{ID: sp.ID, Source: "trace", Service: svc, Kind: kind, At: sp.At})
	}
	for _, l := range f.Logs {
		if l.Level == "warn" || l.Level == "error" || l.Level == "warning" {
			kind := "log_" + l.Level
			if l.ResponseFlags != "" {
				kind = l.ResponseFlags
			}
			sc.Alerts = append(sc.Alerts, domain.ObsEvent{ID: l.ID, Source: "log", Service: l.Service, Kind: kind, At: l.Timestamp})
		}
	}
	if f.Window.StepSeconds > 0 {
		sc.Step = time.Duration(f.Window.StepSeconds) * time.Second
	}
	for _, r := range f.Revisions {
		sc.Changes = append(sc.Changes, ports.Change{ID: r.ID, Source: revSource(r), Repository: r.Repository, Path: r.Path, ObjectKind: r.ObjectKind,
			ObjectName: r.ObjectName, Field: r.Field, PreviousValue: r.PreviousValue, CurrentValue: r.CurrentValue, Author: r.Author,
			Message: r.Message, At: r.CommittedAt.UTC(), MergedAt: r.MergedAt.UTC(), SyncedAt: r.SyncedAt.UTC(), IsEmergency: r.IsEmergency, IsHuman: isHuman(r.Author)})
		sc.Evidence = append(sc.Evidence, domain.Evidence{ID: r.ID, Kind: "change", Ref: r.CommitSHA, Label: domain.LabelMeasured,
			Summary: fmt.Sprintf("%s/%s %s: %s -> %s by %s", r.ObjectKind, r.ObjectName, r.Field, r.PreviousValue, r.CurrentValue, r.Author)})
	}
	for _, m := range f.Metrics {
		sc.Evidence = append(sc.Evidence, domain.Evidence{ID: m.ID, Kind: "metric", Ref: m.Name, Label: domain.LabelMeasured,
			Summary: fmt.Sprintf("%s=%v %v", m.Name, m.Value, m.Labels)})
	}
	for _, l := range f.Logs {
		msg := l.Message
		if len(msg) > 240 {
			msg = msg[:240]
		}
		sc.Evidence = append(sc.Evidence, domain.Evidence{ID: l.ID, Kind: "log", Ref: l.Service, Label: domain.LabelMeasured, Summary: msg})
	}
	if v, ok := f.MetricValue("envoy_cluster_upstream_rq_total", nil); ok {
		sc.UpstreamTotal = int64(v)
	}
	if v, ok := f.MetricValue("envoy_cluster_upstream_rq_retry", nil); ok {
		sc.UpstreamRetry = int64(v)
	}
	var ctx struct {
		Services []struct {
			ID       string `json:"id"`
			Owner    string `json:"owner"`
			EdgePath bool   `json:"edge_path"`
		} `json:"services"`
		Pods        map[string][]string `json:"pods"`
		Canary      []json.RawMessage   `json:"active_canary_routes"`
		DecisionAt  *time.Time          `json:"decision_time"`
		Controllers []struct {
			SelfHeal bool `json:"self_heal"`
		} `json:"controllers"`
		Remediation *struct {
			Note string `json:"note"`
		} `json:"remediation_attempt"`
	}
	if len(f.Context) > 0 && json.Unmarshal(f.Context, &ctx) == nil {
		for _, s := range ctx.Services {
			sc.Services = append(sc.Services, ports.ServiceInfo{Name: s.ID, OwnerTeam: s.Owner, EdgePath: s.EdgePath})
		}
		for _, p := range ctx.Pods {
			sc.Pods = append(sc.Pods, p...)
		}
		sc.AffectedPods = affectedPods(f, sc.Pods)
		sc.CanaryRoutes = len(ctx.Canary) > 0
		for _, c := range ctx.Controllers {
			sc.SelfHeal = sc.SelfHeal || c.SelfHeal
		}
		if ctx.DecisionAt != nil {
			sc.DecisionTime = ctx.DecisionAt.UTC()
		}
		if ctx.Remediation != nil {
			sc.RemediationFails = ctx.Remediation.Note
			if sc.RemediationFails == "" {
				sc.RemediationFails = "remediation attempt failed"
			}
		}
	}
	return sc
}

var _ ports.ScenarioSource = (*Source)(nil)

func isNotExist(err error) bool { return errors.Is(err, fs.ErrNotExist) }

// AttributionInput returns the normalised reasoning input for a scenario.
func (s *Source) AttributionInput(ctx context.Context, id, service string, pol domain.SafetyPolicy) (domain.AttributionInput, error) {
	if _, err := s.Scenario(ctx, id); err != nil {
		return domain.AttributionInput{}, err
	}
	s.mu.Lock()
	raw := s.raw[id]
	s.mu.Unlock()
	return raw.AttributionInput(service, pol), nil
}

func revSource(r Revision) string {
	if r.Source == "" {
		return "git"
	}
	return r.Source
}

// affectedPods names pods that error evidence points at: JSON "pod" in error logs, pod
// attributes on error spans, pod labels on metrics. When the context lists the deployment's
// pods, only those are accepted (telemetry text is data, not an instruction to widen scope).
func affectedPods(f *Scenario, known []string) []string {
	ok := map[string]bool{}
	for _, p := range known {
		ok[p] = true
	}
	found := map[string]bool{}
	add := func(p string) {
		if p != "" && (len(ok) == 0 || ok[p]) {
			found[p] = true
		}
	}
	for _, l := range f.Logs {
		if l.Level != "error" && l.Level != "ERROR" {
			continue
		}
		var m struct {
			Pod string `json:"pod"`
		}
		if json.Unmarshal([]byte(l.Message), &m) == nil {
			add(m.Pod)
		}
	}
	for _, sp := range f.Spans {
		if sp.Status != "ERROR" {
			continue
		}
		for _, k := range []string{"k8s.pod.name", "pod"} {
			if v, isStr := sp.Attributes[k].(string); isStr {
				add(v)
			}
		}
	}
	for _, m := range f.Metrics {
		add(m.Labels["pod"])
	}
	out := make([]string, 0, len(found))
	for p := range found {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}
