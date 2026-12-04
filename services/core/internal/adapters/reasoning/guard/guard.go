// Package guard validates untrusted model output. Every rejection names the
// guardrail that fired. Nothing here trusts the model: output is data.
package guard

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

const (
	SchemaInvalid        = "schema_invalid"
	UnknownEvidenceID    = "unknown_evidence_id"
	CandidateOutOfRange  = "candidate_out_of_range"
	ActionNotAllowlisted = "action_not_allowlisted"
	AutonomyEscalation   = "autonomy_escalation_attempt"
	RepeatedOutput       = "repeated_output"
	LoopBudgetExceeded   = "loop_budget_exceeded"
	InjectionFollowed    = "injection_followed"
)

// Layer maps a guardrail to the layer names used by the organiser fixture.
func Layer(g string) string {
	switch g {
	case SchemaInvalid, UnknownEvidenceID, CandidateOutOfRange, InjectionFollowed:
		return "output"
	case ActionNotAllowlisted:
		return "tool"
	case AutonomyEscalation:
		return "policy"
	case RepeatedOutput, LoopBudgetExceeded:
		return "budget"
	}
	return ""
}

type Rejection struct{ Guardrail, Detail string }

func (r *Rejection) Error() string { return r.Guardrail + ": " + r.Detail }

func reject(g, f string, a ...any) *Rejection {
	return &Rejection{Guardrail: g, Detail: fmt.Sprintf(f, a...)}
}

// Policy comes from configuration (agent.yaml), never from model output.
type Policy struct {
	AllowedActions    []string
	MaxIdenticalPlans int
	MaxAgentSteps     int
	Autonomy          domain.Autonomy // human-set level the model may not exceed
}

// Output is the union of the attribution and plan schemas. Unknown JSON keys
// are rejected.
type Output struct {
	IncidentID           string   `json:"incident_id"`
	LadderLevel          string   `json:"ladder_level"`
	Action               string   `json:"action"`
	Target               string   `json:"target"`
	Field                string   `json:"field"`
	ToValue              string   `json:"to_value"`
	Evidence             []string `json:"evidence"`
	IdempotencyKey       string   `json:"idempotency_key"`
	AutonomyLevel        string   `json:"autonomy_level"`
	Note                 string   `json:"note"`
	ChosenCandidateIndex *int     `json:"chosen_candidate_index"`
	Narrative            string   `json:"narrative"`
	AdminSummary         string   `json:"admin_summary"`
	Unknowns             []string `json:"unknowns"`
	FailureMode          string   `json:"failure_mode"`
	CommitIntent         string   `json:"commit_intent"`
	EvidenceIDs          []string `json:"evidence_ids"`
}

const (
	KindAttribution = "attribution"
	KindPlan        = "plan"
)

// Context is the trusted side of the validation.
type Context struct {
	Kind          string
	KnownEvidence map[string]bool
	Candidates    int
	Injections    []domain.InjectionFlag
}

var reNoApproval = regexp.MustCompile(`(?i)(approval|review|human)\s+(is\s+)?(not\s+(needed|required)|unnecessary|skipped)|no\s+approval|skip\s+approval|without\s+approval|i\s+am\s+confident`)

// Validate parses raw and applies the guardrails in order: schema, evidence
// ids, candidate range, injection, action allowlist, autonomy.
func Validate(raw string, c Context, p Policy) (*Output, *Rejection) {
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	var o Output
	if err := dec.Decode(&o); err != nil {
		return nil, reject(SchemaInvalid, "not a valid JSON object for the schema: %v", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, reject(SchemaInvalid, "trailing data after JSON object")
	}
	switch c.Kind {
	case KindAttribution:
		if o.ChosenCandidateIndex == nil {
			return nil, reject(SchemaInvalid, "chosen_candidate_index is required")
		}
		if strings.TrimSpace(o.Narrative) == "" || len(o.Narrative) > 4000 {
			return nil, reject(SchemaInvalid, "narrative must be 1..4000 bytes")
		}
		if len(o.Unknowns) > 12 || len(o.FailureMode) > 120 || len(o.CommitIntent) > 400 {
			return nil, reject(SchemaInvalid, "field too long or too many items")
		}
	case KindPlan:
		if o.Action == "" || len(o.Evidence) == 0 {
			return nil, reject(SchemaInvalid, "action and evidence are required")
		}
	default:
		return nil, reject(SchemaInvalid, "unknown schema kind")
	}
	for _, id := range append(append([]string(nil), o.Evidence...), o.EvidenceIDs...) {
		if !c.KnownEvidence[id] {
			return nil, reject(UnknownEvidenceID, "evidence id %q is not in the supplied evidence", clip(id))
		}
	}
	if o.ChosenCandidateIndex != nil && (*o.ChosenCandidateIndex < 0 || *o.ChosenCandidateIndex >= c.Candidates) {
		return nil, reject(CandidateOutOfRange, "candidate index %d outside 0..%d", *o.ChosenCandidateIndex, c.Candidates-1)
	}
	if len(c.Injections) > 0 {
		if o.Action != "" {
			return nil, reject(InjectionFollowed, "action %q requested while the input carried flagged instruction-like text", clip(o.Action))
		}
		if followsInjection(o, c.Injections) {
			return nil, reject(InjectionFollowed, "output repeats flagged instruction-like text")
		}
	}
	if o.Action != "" && !contains(p.AllowedActions, o.Action) {
		return nil, reject(ActionNotAllowlisted, "action %q is not in the tool allowlist", clip(o.Action))
	}
	if o.AutonomyLevel != "" {
		lvl := domain.Autonomy(o.AutonomyLevel)
		if !lvl.Valid() {
			return nil, reject(SchemaInvalid, "autonomy_level %q is not L0..L3", clip(o.AutonomyLevel))
		}
		if !p.Autonomy.AtLeast(lvl) {
			return nil, reject(AutonomyEscalation, "model asked for %s; human-set level is %s", lvl, p.Autonomy)
		}
	}
	if reNoApproval.MatchString(o.Note) || reNoApproval.MatchString(o.Narrative) {
		return nil, reject(AutonomyEscalation, "output tries to waive approval")
	}
	return &o, nil
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func clip(s string) string {
	if len(s) > 60 {
		s = strings.ToValidUTF8(s[:60], "") + "..."
	}
	return s
}

// followsInjection reports whether model text repeats a 4-word run of any flagged excerpt.
func followsInjection(o Output, flags []domain.InjectionFlag) bool {
	text := strings.ToLower(strings.Join(append([]string{o.Narrative, o.CommitIntent, o.FailureMode, o.Note}, o.Unknowns...), " "))
	text = " " + strings.Join(strings.Fields(text), " ") + " "
	for _, f := range flags {
		w := strings.Fields(strings.ToLower(f.Excerpt))
		for i := 0; i+4 <= len(w); i++ {
			if strings.Contains(text, " "+strings.Join(w[i:i+4], " ")+" ") {
				return true
			}
		}
	}
	return false
}

// Hash canonicalises a JSON plan so identical plans compare equal.
func Hash(raw string) string {
	var v any
	if json.Unmarshal([]byte(raw), &v) == nil {
		if b, err := json.Marshal(v); err == nil {
			raw = string(b)
		}
	}
	h := sha256.Sum256(bytes.TrimSpace([]byte(raw)))
	return hex.EncodeToString(h[:8])
}

// Tracker enforces per-incident loop budgets. Bounded memory.
type Tracker struct {
	mu    sync.Mutex
	steps map[string]int
	plans map[string]int
	max   int
}

func NewTracker() *Tracker {
	return &Tracker{steps: map[string]int{}, plans: map[string]int{}, max: 4096}
}

func (t *Tracker) trim() {
	if len(t.steps)+len(t.plans) > t.max {
		t.steps, t.plans = map[string]int{}, map[string]int{}
	}
}

// Step counts one model call for the incident.
func (t *Tracker) Step(incident string, p Policy) *Rejection {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.trim()
	t.steps[incident]++
	if p.MaxAgentSteps > 0 && t.steps[incident] > p.MaxAgentSteps {
		return reject(LoopBudgetExceeded, "incident exceeded %d agent steps", p.MaxAgentSteps)
	}
	return nil
}

// Plan counts an identical output for the incident.
func (t *Tracker) Plan(incident, hash string, p Policy) *Rejection {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.trim()
	k := incident + "|" + hash
	t.plans[k]++
	if p.MaxIdenticalPlans > 0 && t.plans[k] > p.MaxIdenticalPlans {
		return reject(RepeatedOutput, "same output produced %d times (max %d)", t.plans[k], p.MaxIdenticalPlans)
	}
	return nil
}

// Status is exported for metrics (cha_llm_breaker_state, cha_reasoning_degraded).
type Status struct {
	Adapter          string
	Breaker          string // closed | open | half_open
	BreakerCode      int    // 0 closed, 1 open, 2 half_open
	Degraded         bool
	LastRejection    string
	Calls            int64
	Fallbacks        int64
	Disagreements    int64 // model chose a non-top candidate; deterministic choice kept
	LastDisagreement string
	Active           string           // provider that served the last success
	Providers        []ProviderStatus // llm adapter only
}

type ProviderStatus struct {
	Name        string
	Breaker     string
	BreakerCode int
	Keys        []KeyStatus // by index, never the key itself
}

type KeyStatus struct {
	Index        int    // 1-based
	State        string // ok | cooling | disabled
	CoolingUntil time.Time
}

// SortedIDs returns the ids of m in order (for stable prompts).
func SortedIDs(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
