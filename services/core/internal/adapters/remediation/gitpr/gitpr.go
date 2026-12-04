// Package gitpr is the second Remediation adapter: it applies a roll back as a field-level revert
// pull request against a LOCAL bare git repository (no network), and runs a simulated GitOps
// controller that reconciles the repository into cluster state. It wraps the simulator, so
// telemetry after the action (PostAction) behaves identically for both adapters.
package gitpr

import (
	"bytes"
	"context"
	"crypto/sha1" //nolint:gosec // identifier derivation, not security
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/remediation/sim"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/resilience"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

const gitTimeout = 20 * time.Second

// Adapter implements ports.Remediation (via the embedded simulator) and ports.GitOps.
type Adapter struct {
	*sim.Sim
	src    ports.ScenarioSource
	dir    string
	mu     sync.Mutex
	faults map[string]error
	bh     *resilience.Bulkhead
}

var (
	_ ports.Remediation = (*Adapter)(nil)
	_ ports.GitOps      = (*Adapter)(nil)
)

// New opens (creating when absent) the bare repository at dir.
func New(src ports.ScenarioSource, dir string, s *sim.Sim) (*Adapter, error) {
	if dir == "" {
		return nil, errors.New("gitpr: GITOPS_REPO_DIR is required")
	}
	a := &Adapter{Sim: s, src: src, dir: dir, faults: map[string]error{}}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	if _, err := os.Stat(filepath.Join(dir, "HEAD")); err != nil {
		if _, err := a.git(ctx, dir, "init", "-q", "--bare", "--template=", "-b", "main"); err != nil {
			return nil, err
		}
	}
	for _, d := range []string{"prs", "cluster"} {
		if err := os.MkdirAll(filepath.Join(dir, "cha-bagan", d), 0o700); err != nil {
			return nil, err
		}
	}
	return a, nil
}

// FailNext makes the next call of op (open_pr|merge_pr|close_pr|unmerge|sync|unsync|observe) return err.
func (a *Adapter) FailNext(op string, err error) { a.mu.Lock(); a.faults[op] = err; a.mu.Unlock() }

func (a *Adapter) fault(op string) error {
	err := a.faults[op]
	delete(a.faults, op)
	return err
}

// WithBulkhead bounds concurrent git subprocesses (fails fast with resilience.ErrBulkheadFull).
func (a *Adapter) WithBulkhead(max int) *Adapter {
	a.bh = resilience.NewBulkhead("gitpr", max)
	return a
}

func (a *Adapter) git(ctx context.Context, wd string, args ...string) (string, error) {
	if a.bh != nil {
		rel, err := a.bh.Acquire()
		if err != nil {
			return "", err
		}
		defer rel()
	}
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null"}, args...)...) //nolint:gosec // fixed binary, args built by this package
	cmd.Dir = wd
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_AUTHOR_NAME=cha-bagan-ops", "GIT_AUTHOR_EMAIL=ops@cha-bagan.invalid", "GIT_COMMITTER_NAME=cha-bagan-ops", "GIT_COMMITTER_EMAIL=ops@cha-bagan.invalid")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(errb.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

// clone runs fn in a throwaway clone positioned on main.
func (a *Adapter) clone(ctx context.Context, fn func(wd string) error) error {
	tmp, err := os.MkdirTemp("", "gitpr-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	if _, err := a.git(ctx, tmp, "clone", "-q", "--template=", a.dir, "."); err != nil {
		return err
	}
	if _, err := a.git(ctx, tmp, "checkout", "-q", "-B", "main"); err != nil {
		return err
	}
	return fn(tmp)
}

var unsafe = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func slug(s string) string { return strings.Trim(unsafe.ReplaceAllString(s, "_"), "_") }

func objPath(scenario, kind, name string) string {
	return filepath.ToSlash(filepath.Join("mesh", slug(scenario), slug(kind), slug(name)+".yaml"))
}

func (a *Adapter) commitAll(ctx context.Context, wd, msg string) (string, error) {
	if _, err := a.git(ctx, wd, "add", "-A"); err != nil {
		return "", err
	}
	if _, err := a.git(ctx, wd, "commit", "-q", "-m", msg); err != nil {
		return "", err
	}
	return a.git(ctx, wd, "rev-parse", "HEAD")
}

// ensureSeed writes the scenario's mesh objects (end state of its change events) when absent.
func (a *Adapter) ensureSeed(ctx context.Context, scenario string) error {
	if scenario == "" {
		return &domain.NotFoundError{Kind: "scenario", ID: ""}
	}
	return a.clone(ctx, func(wd string) error {
		root := filepath.Join(wd, "mesh", slug(scenario))
		if _, err := os.Stat(root); err == nil {
			return nil
		}
		sc, err := a.src.Scenario(ctx, scenario)
		if err != nil {
			return err
		}
		ch := append([]ports.Change(nil), sc.Changes...)
		sort.SliceStable(ch, func(i, j int) bool { return ch[i].At.Before(ch[j].At) })
		if err := os.MkdirAll(root, 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(root, ".keep"), nil, 0o600); err != nil {
			return err
		}
		for _, c := range ch {
			if c.ObjectKind == "" || c.ObjectName == "" || c.Field == "" {
				continue
			}
			p := filepath.Join(wd, filepath.FromSlash(objPath(scenario, c.ObjectKind, c.ObjectName)))
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				return err
			}
			doc, _ := os.ReadFile(p) //nolint:gosec // path under a private temp clone
			if doc, err = setField(doc, c.Field, c.CurrentValue); err != nil {
				return err
			}
			if err := os.WriteFile(p, doc, 0o600); err != nil {
				return err
			}
		}
		if _, err := a.commitAll(ctx, wd, "seed: mesh objects of "+scenario); err != nil {
			return err
		}
		_, err = a.git(ctx, wd, "push", "-q", "origin", "main")
		return err
	})
}

// ---- PR metadata ----

type prMeta struct {
	domain.PullRequest
	Scenario, Kind, Name string
	AttributedValue      string
	PreMergeValue        string
	Reverted             bool
}

func (a *Adapter) metaPath(id string) string {
	return filepath.Join(a.dir, "cha-bagan", "prs", id+".json")
}

func (a *Adapter) loadMeta(id string) (*prMeta, error) {
	b, err := os.ReadFile(a.metaPath(slug(id)))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, &domain.NotFoundError{Kind: "pull request", ID: id}
		}
		return nil, err
	}
	var m prMeta
	return &m, json.Unmarshal(b, &m)
}

func (a *Adapter) saveMeta(m *prMeta) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(a.metaPath(m.ID), b, 0o600)
}

func prID(key string) string {
	h := sha1.Sum([]byte(key)) //nolint:gosec // identifier derivation
	return "PR-" + hex.EncodeToString(h[:])[:8]
}

// PR returns the local record of a pull request.
func (a *Adapter) PR(id string) (domain.PullRequest, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	m, err := a.loadMeta(id)
	if err != nil {
		return domain.PullRequest{}, err
	}
	return m.PullRequest, nil
}

// PRsWithKeyPrefix lists PR records whose idempotency key starts with prefix.
func (a *Adapter) PRsWithKeyPrefix(prefix string) ([]domain.PullRequest, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.prsByPrefix(prefix)
}

func (a *Adapter) prsByPrefix(prefix string) ([]domain.PullRequest, error) {
	ents, err := os.ReadDir(filepath.Join(a.dir, "cha-bagan", "prs"))
	if err != nil {
		return nil, err
	}
	var out []domain.PullRequest
	for _, e := range ents {
		m, err := a.loadMeta(strings.TrimSuffix(e.Name(), ".json"))
		if err == nil && strings.HasPrefix(m.Key, prefix) {
			out = append(out, m.PullRequest)
		}
	}
	return out, nil
}

// ---- ports.GitOps ----

func (a *Adapter) OpenRevertPR(ctx context.Context, r ports.RevertRequest) (domain.PullRequest, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.fault("open_pr"); err != nil {
		return domain.PullRequest{}, err
	}
	id := prID(r.Key)
	if m, err := a.loadMeta(id); err == nil {
		return m.PullRequest, nil
	}
	if err := a.ensureSeed(ctx, r.Scenario); err != nil {
		return domain.PullRequest{}, err
	}
	path := objPath(r.Scenario, r.ObjectKind, r.ObjectName)
	var pr domain.PullRequest
	err := a.clone(ctx, func(wd string) error {
		doc, err := os.ReadFile(filepath.Join(wd, filepath.FromSlash(path))) //nolint:gosec // private temp clone
		if err != nil {
			return &domain.NotFoundError{Kind: "mesh object", ID: r.ObjectKind + "/" + r.ObjectName}
		}
		ours, _ := getField(doc, r.Field)
		_, kind := domain.Merge3(r.AttributedValue, ours, r.RevertTo)
		if kind == domain.MergeConflict {
			return &domain.RevertConflict{Field: r.Field, Base: r.AttributedValue, Ours: ours, Theirs: r.RevertTo}
		}
		base, err := a.git(ctx, wd, "rev-parse", "HEAD")
		if err != nil {
			return err
		}
		pr = domain.PullRequest{ID: id, Key: r.Key, Path: path, Field: r.Field, From: ours, To: r.RevertTo, BaseSHA: base, Status: "open",
			Branch: "revert/" + slug(r.Field) + "-" + strings.ToLower(id)}
		meta := prMeta{Scenario: r.Scenario, Kind: r.ObjectKind, Name: r.ObjectName, AttributedValue: r.AttributedValue}
		if kind == domain.MergeNoop {
			pr.Status = "noop"
			meta.PullRequest = pr
			return a.saveMeta(&meta)
		}
		if _, err := a.git(ctx, wd, "checkout", "-q", "-b", pr.Branch); err != nil {
			return err
		}
		if doc, err = setField(doc, r.Field, r.RevertTo); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(wd, filepath.FromSlash(path)), doc, 0o600); err != nil {
			return err
		}
		title := r.Title
		if title == "" {
			title = "revert " + r.Field
		}
		if _, err := a.commitAll(ctx, wd, fmt.Sprintf("%s\n\nField-level revert of %s on %s/%s (%s -> %s).", title, r.Field, r.ObjectKind, r.ObjectName, ours, r.RevertTo)); err != nil {
			return err
		}
		if pr.Diff, err = a.git(ctx, wd, "diff", "main", pr.Branch); err != nil {
			return err
		}
		if _, err := a.git(ctx, wd, "push", "-q", "origin", pr.Branch); err != nil {
			return err
		}
		meta.PullRequest = pr
		return a.saveMeta(&meta)
	})
	return pr, err
}

func (a *Adapter) deleteBranch(ctx context.Context, branch string) {
	_, _ = a.git(ctx, a.dir, "branch", "-D", branch) // bare repo: the branch ref lives here
}

func (a *Adapter) MergePR(ctx context.Context, prID, _ string) (domain.PullRequest, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.fault("merge_pr"); err != nil {
		return domain.PullRequest{}, err
	}
	m, err := a.loadMeta(prID)
	if err != nil {
		return domain.PullRequest{}, err
	}
	switch m.Status {
	case "merged", "noop":
		return m.PullRequest, nil
	case "closed":
		return m.PullRequest, fmt.Errorf("gitpr: %s is closed", prID)
	}
	err = a.clone(ctx, func(wd string) error {
		p := filepath.Join(wd, filepath.FromSlash(m.Path))
		doc, err := os.ReadFile(p) //nolint:gosec // private temp clone
		if err != nil {
			return err
		}
		ours, _ := getField(doc, m.Field)
		_, kind := domain.Merge3(m.AttributedValue, ours, m.To) // main may have moved since the PR opened
		switch kind {
		case domain.MergeConflict:
			return &domain.RevertConflict{Field: m.Field, Base: m.AttributedValue, Ours: ours, Theirs: m.To}
		case domain.MergeNoop:
			m.Status, m.PreMergeValue = "merged", ours
			m.MergedSHA, err = a.git(ctx, wd, "rev-parse", "HEAD")
			return err
		}
		if doc, err = setField(doc, m.Field, m.To); err != nil {
			return err
		}
		if err := os.WriteFile(p, doc, 0o600); err != nil {
			return err
		}
		sha, err := a.commitAll(ctx, wd, fmt.Sprintf("Merge %s: revert %s (%s -> %s)", m.ID, m.Field, ours, m.To))
		if err != nil {
			return err
		}
		if _, err := a.git(ctx, wd, "push", "-q", "origin", "main"); err != nil {
			return err
		}
		m.Status, m.PreMergeValue, m.MergedSHA = "merged", ours, sha
		return nil
	})
	if err != nil {
		return m.PullRequest, err
	}
	a.deleteBranch(ctx, m.Branch)
	return m.PullRequest, a.saveMeta(m)
}

func (a *Adapter) ClosePR(ctx context.Context, id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.fault("close_pr"); err != nil {
		return err
	}
	m, err := a.loadMeta(id)
	if err != nil {
		return err
	}
	switch m.Status {
	case "closed":
		return nil
	case "merged":
		return fmt.Errorf("gitpr: %s is merged; unmerge it first", id)
	}
	a.deleteBranch(ctx, m.Branch)
	m.Status = "closed"
	return a.saveMeta(m)
}

// UnmergePR undoes a merge at field level (a new commit restoring only the attributed field), so
// edits made to other fields after the merge survive.
func (a *Adapter) UnmergePR(ctx context.Context, id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.fault("unmerge"); err != nil {
		return err
	}
	m, err := a.loadMeta(id)
	if err != nil {
		return err
	}
	switch m.Status {
	case "closed":
		return nil
	case "open", "noop":
		m.Status = "closed"
		a.deleteBranch(ctx, m.Branch)
		return a.saveMeta(m)
	}
	err = a.clone(ctx, func(wd string) error {
		p := filepath.Join(wd, filepath.FromSlash(m.Path))
		doc, err := os.ReadFile(p) //nolint:gosec // private temp clone
		if err != nil {
			return err
		}
		ours, _ := getField(doc, m.Field)
		if ours == m.PreMergeValue {
			return nil
		}
		if ours != m.To {
			return &domain.RevertConflict{Field: m.Field, Base: m.To, Ours: ours, Theirs: m.PreMergeValue}
		}
		if doc, err = setField(doc, m.Field, m.PreMergeValue); err != nil {
			return err
		}
		if err := os.WriteFile(p, doc, 0o600); err != nil {
			return err
		}
		if _, err := a.commitAll(ctx, wd, "Revert "+m.ID+": restore "+m.Field); err != nil {
			return err
		}
		_, err = a.git(ctx, wd, "push", "-q", "origin", "main")
		return err
	})
	if err != nil {
		return err
	}
	m.Status, m.Reverted = "closed", true
	return a.saveMeta(m)
}

// ---- simulated GitOps controller ----

type clusterState struct {
	Revision string                    `json:"revision"`
	Files    map[string]map[string]any `json:"files"`
}

type drift struct {
	Kind, Name, Field, Value string
	After                    time.Duration
}

func (a *Adapter) clusterPath(scenario string) string {
	return filepath.Join(a.dir, "cha-bagan", "cluster", slug(scenario)+".json")
}

func (a *Adapter) snapPath(scenario, key string) string {
	return filepath.Join(a.dir, "cha-bagan", "cluster", slug(scenario)+".snap-"+prID(key)+".json")
}

func (a *Adapter) driftPath(scenario string) string {
	return filepath.Join(a.dir, "cha-bagan", "cluster", slug(scenario)+".drift.json")
}

// Sync reconciles main into the cluster state (the simulated Flux/Argo controller).
func (a *Adapter) Sync(ctx context.Context, scenario, key string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.fault("sync"); err != nil {
		return "", err
	}
	if err := a.ensureSeed(ctx, scenario); err != nil {
		return "", err
	}
	var st clusterState
	err := a.clone(ctx, func(wd string) error {
		rev, err := a.git(ctx, wd, "rev-parse", "HEAD")
		if err != nil {
			return err
		}
		st = clusterState{Revision: rev, Files: map[string]map[string]any{}}
		root := filepath.Join(wd, "mesh", slug(scenario))
		return filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".yaml") {
				return err
			}
			doc, err := os.ReadFile(p) //nolint:gosec // private temp clone
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, p)
			var m map[string]any
			if err := yamlUnmarshal(doc, &m); err != nil {
				return err
			}
			st.Files[filepath.ToSlash(rel)] = m
			return nil
		})
	})
	if err != nil {
		return "", err
	}
	if _, statErr := os.Stat(a.snapPath(scenario, key)); statErr != nil { // first sync for this key: keep the prior state for Unsync
		prev, rerr := os.ReadFile(a.clusterPath(scenario)) //nolint:gosec // adapter-owned path
		if rerr != nil {
			prev = []byte("null")
		}
		if err := os.WriteFile(a.snapPath(scenario, key), prev, 0o600); err != nil {
			return "", err
		}
	}
	b, _ := json.Marshal(st)
	if err := os.WriteFile(a.clusterPath(scenario), b, 0o600); err != nil {
		return "", err
	}
	return st.Revision, nil
}

// Unsync restores the cluster state captured before key's first Sync.
func (a *Adapter) Unsync(_ context.Context, scenario, key string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.fault("unsync"); err != nil {
		return err
	}
	prev, err := os.ReadFile(a.snapPath(scenario, key)) //nolint:gosec // adapter-owned path
	if err != nil {
		return nil // never synced, or already restored
	}
	if strings.TrimSpace(string(prev)) == "null" {
		_ = os.Remove(a.clusterPath(scenario))
	} else if err := os.WriteFile(a.clusterPath(scenario), prev, 0o600); err != nil {
		return err
	}
	_ = os.Remove(a.driftPath(scenario))
	return os.Remove(a.snapPath(scenario, key))
}

// InjectDrift schedules an out-of-band controller change of a cluster field `after` the last sync
// (the Flux-style slow regression). Test and drill hook.
func (a *Adapter) InjectDrift(scenario, kind, name, field, value string, after time.Duration) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	var ds []drift
	if b, err := os.ReadFile(a.driftPath(scenario)); err == nil { //nolint:gosec // adapter-owned path
		_ = json.Unmarshal(b, &ds)
	}
	ds = append(ds, drift{Kind: kind, Name: name, Field: field, Value: value, After: after})
	b, _ := json.Marshal(ds)
	return os.WriteFile(a.driftPath(scenario), b, 0o600)
}

// Observe reads the cluster field and replays scheduled drift that lands inside the window.
func (a *Adapter) Observe(_ context.Context, scenario, kind, name, field string, window time.Duration) (ports.ClusterObservation, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.fault("observe"); err != nil {
		return ports.ClusterObservation{}, err
	}
	b, err := os.ReadFile(a.clusterPath(scenario)) //nolint:gosec // adapter-owned path
	if err != nil {
		return ports.ClusterObservation{}, &domain.NotFoundError{Kind: "cluster state", ID: scenario}
	}
	var st clusterState
	if err := json.Unmarshal(b, &st); err != nil {
		return ports.ClusterObservation{}, err
	}
	rel, _ := filepath.Rel(filepath.Join("mesh", slug(scenario)), objPath(scenario, kind, name))
	doc, _ := yamlMarshal(st.Files[filepath.ToSlash(rel)])
	val, _ := getField(doc, field)
	obs := ports.ClusterObservation{Value: val}
	var ds []drift
	if db, err := os.ReadFile(a.driftPath(scenario)); err == nil { //nolint:gosec // adapter-owned path
		_ = json.Unmarshal(db, &ds)
	}
	sort.SliceStable(ds, func(i, j int) bool { return ds[i].After < ds[j].After })
	for _, d := range ds {
		if d.Kind == kind && d.Name == name && d.Field == field && d.After <= window {
			obs.Value, obs.Regressed, obs.After = d.Value, true, d.After
			obs.Reason = fmt.Sprintf("controller reconciled %s to %q %s after sync", field, d.Value, d.After)
			break
		}
	}
	return obs, nil
}

// CommitField commits a direct edit of one field to main (a concurrent human change). Test hook.
func (a *Adapter) CommitField(ctx context.Context, scenario, kind, name, field, value, msg string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.ensureSeed(ctx, scenario); err != nil {
		return err
	}
	return a.clone(ctx, func(wd string) error {
		p := filepath.Join(wd, filepath.FromSlash(objPath(scenario, kind, name)))
		doc, _ := os.ReadFile(p) //nolint:gosec // private temp clone
		doc, err := setField(doc, field, value)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(p, doc, 0o600); err != nil {
			return err
		}
		if _, err := a.commitAll(ctx, wd, msg); err != nil {
			return err
		}
		_, err = a.git(ctx, wd, "push", "-q", "origin", "main")
		return err
	})
}

// HeadValue reads a field at the head of main.
func (a *Adapter) HeadValue(ctx context.Context, scenario, kind, name, field string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.ensureSeed(ctx, scenario); err != nil {
		return "", err
	}
	var v string
	err := a.clone(ctx, func(wd string) error {
		doc, err := os.ReadFile(filepath.Join(wd, filepath.FromSlash(objPath(scenario, kind, name)))) //nolint:gosec // private temp clone
		if err != nil {
			return &domain.NotFoundError{Kind: "mesh object", ID: kind + "/" + name}
		}
		v, _ = getField(doc, field)
		return nil
	})
	return v, err
}

// ---- ports.Remediation ----

func parseRender(s string) map[string]string {
	m := map[string]string{}
	for _, p := range strings.Split(s, ";") {
		if k, v, ok := strings.Cut(p, "="); ok {
			m[k] = v
		}
	}
	return m
}

// Apply runs the simulated action and, for roll_back, lands it as one merged field-level revert PR
// per reverted field. The caller (safety chain + approval) has already authorised it.
func (a *Adapter) Apply(ctx context.Context, act domain.Action, key string, dryRun bool) (string, string, error) {
	before, after, err := a.Sim.Apply(ctx, act, key, dryRun)
	if err != nil || dryRun || act.Kind != domain.ActRollBack {
		return before, after, err
	}
	kind, name, _ := strings.Cut(act.Target, "/")
	was, now := parseRender(before), parseRender(after)
	fields := make([]string, 0, len(now))
	for f := range now {
		fields = append(fields, f)
	}
	sort.Strings(fields)
	scenario := ports.ScenarioFrom(ctx)
	for _, f := range fields {
		pr, err := a.OpenRevertPR(ctx, ports.RevertRequest{Scenario: scenario, Key: key + "/" + f, ObjectKind: kind, ObjectName: name, Field: f,
			AttributedValue: was[f], RevertTo: now[f], Title: "revert " + act.Target + " " + f})
		if err != nil {
			return before, after, fmt.Errorf("gitpr: %w", err)
		}
		if _, err := a.MergePR(ctx, pr.ID, key); err != nil {
			return before, after, fmt.Errorf("gitpr: %w", err)
		}
	}
	return before, after, nil
}

// Compensate restores simulated state and unmerges / closes every PR opened under key.
func (a *Adapter) Compensate(ctx context.Context, act domain.Action, key string) error {
	if err := a.Sim.Compensate(ctx, act, key); err != nil {
		return err
	}
	a.mu.Lock()
	prs, err := a.prsByPrefix(key + "/")
	a.mu.Unlock()
	if err != nil {
		return err
	}
	var errs []error
	for i := len(prs) - 1; i >= 0; i-- {
		errs = append(errs, a.UnmergePR(ctx, prs[i].ID))
	}
	return errors.Join(errs...)
}
