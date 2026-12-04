// Package replay is the offline Reasoning adapter: it returns previously recorded
// model outputs (fixtures/llm-recordings) through the SAME guard the live llm
// adapter uses. Recordings are keyed by a content hash of the deterministic
// attribution inputs, never by record ids, so they survive renamed ids. When no
// recording matches or the guard rejects one, the deterministic rules result is used.
package replay

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/guard"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/llm"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/rules"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

const (
	SourceRecorded    = "recorded"
	SourceHandwritten = "handwritten"
)

// Inputs are the deterministic attribution inputs the key is derived from.
type Inputs struct {
	Scenario   string `json:"scenario"`
	ObjectKind string `json:"object_kind"`
	ObjectName string `json:"object_name"`
	Field      string `json:"field"`
	Old        string `json:"old"`
	New        string `json:"new"`
}

// Output mirrors the fields the llm adapter asks the model for.
type Output struct {
	ChosenCandidateIndex int      `json:"chosen_candidate_index"`
	Narrative            string   `json:"narrative"`
	FailureMode          string   `json:"failure_mode"`
	CommitIntent         string   `json:"commit_intent"`
	Unknowns             []string `json:"unknowns"`
	EvidenceIDs          []string `json:"evidence_ids"`
}

type Recording struct {
	Source string `json:"source"` // recorded | handwritten
	Key    string `json:"key"`
	Inputs Inputs `json:"inputs"`
	Output Output `json:"output"`
}

// InputsOf extracts the key inputs from the deterministic attribution.
func InputsOf(scenario string, a domain.Attribution) Inputs {
	return Inputs{Scenario: scenario, ObjectKind: a.ObjectKind, ObjectName: a.ObjectName, Field: a.Field, Old: a.PreviousValue, New: a.CurrentValue}
}

// Key is a stable content hash of the inputs. Record ids are not part of it.
func (i Inputs) Key() string {
	h := sha256.Sum256([]byte(strings.Join([]string{i.Scenario, i.ObjectKind, i.ObjectName, i.Field, i.Old, i.New}, "\x1f")))
	return hex.EncodeToString(h[:8])
}

var safeName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

// FileName is <scenario>-<key>.json (or <key>.json when the scenario is unsafe/empty).
func FileName(scenario, key string) string {
	if safeName.MatchString(scenario) {
		return scenario + "-" + key + ".json"
	}
	return key + ".json"
}

// Save writes a recording into dir. It holds no secrets: only model output and inputs.
func Save(dir string, r Recording) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, FileName(r.Inputs.Scenario, r.Key)), append(b, '\n'), 0o644)
}

type Adapter struct {
	rules  *rules.Adapter
	dir    string
	policy guard.Policy
	track  *guard.Tracker

	mu       sync.Mutex
	degraded bool
	lastRej  string
	calls    int64
	fallback int64
}

func New(r *rules.Adapter, dir string, p guard.Policy) *Adapter {
	return &Adapter{rules: r, dir: dir, policy: p, track: guard.NewTracker()}
}

func (a *Adapter) load(in Inputs) (*Recording, error) {
	b, err := os.ReadFile(filepath.Join(a.dir, FileName(in.Scenario, in.Key())))
	if err != nil {
		return nil, fmt.Errorf("no recording for key %s", in.Key())
	}
	var r Recording
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("recording %s unreadable", in.Key())
	}
	return &r, nil
}

// Lookup tries to serve res from a recording. On failure it returns the reason.
func (a *Adapter) Lookup(incidentID string, res domain.AttributionResult, scenario string) (domain.Attribution, string, bool) {
	if len(res.Candidates) == 0 {
		return res.Attribution, "", true
	}
	if r := a.track.Step(incidentID, a.policy); r != nil {
		return domain.Attribution{}, "guardrail " + r.Guardrail, false
	}
	rec, err := a.load(InputsOf(scenario, res.Attribution))
	if err != nil {
		return domain.Attribution{}, err.Error(), false
	}
	raw, _ := json.Marshal(rec.Output)
	gctx := guard.Context{Kind: guard.KindAttribution, KnownEvidence: llm.KnownEvidence(res), Candidates: len(res.Candidates), Injections: res.Attribution.InjectionFlags}
	out, rej := guard.Validate(string(raw), gctx, a.policy)
	if rej == nil {
		rej = a.track.Plan(incidentID, guard.Hash(string(raw)), a.policy)
	}
	if rej != nil {
		return domain.Attribution{}, "guardrail " + rej.Guardrail + ": " + rej.Detail, false
	}
	at, _ := llm.Finish(res, out, "replay")
	return at, "", true
}

func (a *Adapter) Attribute(ctx context.Context, req ports.AttributionRequest) (domain.Attribution, error) {
	res, err := a.rules.Compute(ctx, req)
	if err != nil {
		return domain.Attribution{}, err
	}
	at, reason, ok := a.Lookup(req.Incident.ID, res, req.Incident.Scenario)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls++
	if ok {
		a.degraded = false
		return at, nil
	}
	a.degraded, a.lastRej = true, reason
	a.fallback++
	at = res.Attribution
	at.ReasoningAdapter = "rules"
	at.Narrative = "[degraded: replay " + reason + "; deterministic rules result used] " + at.Narrative
	return at, nil
}

func (a *Adapter) Status() guard.Status {
	a.mu.Lock()
	defer a.mu.Unlock()
	return guard.Status{Adapter: "replay", Breaker: "closed", Degraded: a.degraded, LastRejection: a.lastRej, Calls: a.calls, Fallbacks: a.fallback}
}
