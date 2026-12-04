package domain

import (
	"reflect"
	"sort"
)

// EvStateChanged is appended in the same transaction as every status, severity or autonomy change,
// so the event stream alone determines incident state (Event Sourcing).
const EvStateChanged = "state_changed"

// IncidentView is the read model (CQRS query side) rebuilt from history or projected from stored state.
type IncidentView struct {
	Status       string            `json:"status"`
	Severity     string            `json:"severity"`
	Attribution  *AttributionView  `json:"attribution"`
	Actions      map[string]string `json:"actions"` // action id -> executed|failed|compensated
	Verification *VerificationView `json:"verification"`
}

type AttributionView struct {
	Confidence string `json:"confidence"`
	Object     string `json:"object"`
	Field      string `json:"field"`
}

type VerificationView struct {
	CauseRemoved    bool `json:"cause_removed"`
	SymptomResolved bool `json:"symptom_resolved"`
}

func evStr(p map[string]any, k string) string { s, _ := p[k].(string); return s }
func evFlag(p map[string]any, k string) bool  { b, _ := p[k].(bool); return b }

// Rebuild folds the history stream (oldest first) into an IncidentView. Pure and deterministic.
func Rebuild(events []HistoryEvent) IncidentView {
	v := IncidentView{Actions: map[string]string{}}
	for _, e := range events {
		p := e.Payload
		switch e.Type {
		case EvStateChanged:
			switch evStr(p, "field") {
			case "status":
				v.Status = evStr(p, "to")
			case "severity":
				v.Severity = evStr(p, "to")
			}
		case EvCauseAttributed, EvCauseDeclined:
			v.Attribution = &AttributionView{Confidence: evStr(p, "confidence"), Object: evStr(p, "object"), Field: evStr(p, "field")}
		case EvActionExecuted:
			v.Actions[evStr(p, "action_id")] = string(ActionExecuted)
		case "action_failed":
			v.Actions[evStr(p, "action_id")] = evStr(p, "state")
		case EvRecoveryVerified:
			v.Verification = &VerificationView{CauseRemoved: evFlag(p, "cause_removed"), SymptomResolved: evFlag(p, "symptom_resolved")}
		case EvIncidentReopened:
			v.Verification = nil
		}
	}
	return v
}

// Project derives the same view from stored incident state, for comparison.
func Project(i Incident) IncidentView {
	v := IncidentView{Status: string(i.Status), Severity: string(i.Severity), Actions: map[string]string{}}
	if a := i.Attribution; a != nil {
		v.Attribution = &AttributionView{Confidence: a.Confidence, Object: a.ObjectKind + "/" + a.ObjectName, Field: a.Field}
	}
	for _, pl := range i.Plans {
		for _, a := range pl.Actions {
			switch a.State {
			case ActionExecuted, ActionFailed, ActionCompensated:
				v.Actions[a.ID] = string(a.State)
			}
		}
	}
	if x := i.Verification; x != nil {
		v.Verification = &VerificationView{CauseRemoved: x.CauseRemoved, SymptomResolved: x.SymptomResolved}
	}
	return v
}

// Diff lists the fields where two views disagree (empty = consistent).
func Diff(a, b IncidentView) []string {
	var out []string
	add := func(name string, x, y any) {
		if !reflect.DeepEqual(x, y) {
			out = append(out, name)
		}
	}
	add("status", a.Status, b.Status)
	add("severity", a.Severity, b.Severity)
	add("attribution", a.Attribution, b.Attribution)
	add("actions", a.Actions, b.Actions)
	add("verification", a.Verification, b.Verification)
	sort.Strings(out)
	return out
}
