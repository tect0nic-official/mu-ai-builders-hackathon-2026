package domain

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// ---- R14 correction reuse ----

// CorrectionRecord is a stored operator correction of an attribution (decoded by the app layer).
type CorrectionRecord struct {
	IncidentID string
	Actor      string
	Reason     string
	At         time.Time
	From       Attribution  // what the platform proposed
	To         *Attribution // nil when the operator declined
}

// AppliedCorrection records a prior correction applied to a later proposal.
type AppliedCorrection struct {
	SourceIncident string    `json:"source_incident"`
	Link           string    `json:"link"`
	Signature      string    `json:"signature"`
	Decision       string    `json:"decision"` // declined | corrected
	Effect         string    `json:"effect"`   // lowered | raised
	FromConfidence string    `json:"from_confidence"`
	ToConfidence   string    `json:"to_confidence"`
	CorrectedTo    string    `json:"corrected_to,omitempty"`
	Actor          string    `json:"actor"`
	Reason         string    `json:"reason,omitempty"`
	At             time.Time `json:"at"`
}

// FailureMode is the mechanism of the winning candidate (id-free).
func FailureMode(a Attribution) string {
	for _, c := range a.RankedCandidates {
		if c.Verdict == "candidate" && c.Mechanism != "" {
			return c.Mechanism
		}
	}
	return a.Discriminator
}

// MechanismSignature identifies an attribution by object_kind + field + failure_mode, never by ids or names.
func MechanismSignature(a Attribution) string {
	return strings.ToLower(a.ObjectKind) + "|" + strings.ToLower(a.Field) + "|" + strings.ToLower(FailureMode(a))
}

var confOrder = []string{"low", "medium", "high"}

func shift(conf string, d int) string {
	for i, c := range confOrder {
		if c == conf {
			j := i + d
			if j < 0 {
				j = 0
			}
			if j >= len(confOrder) {
				j = len(confOrder) - 1
			}
			return confOrder[j]
		}
	}
	return conf
}

// ApplyCorrection adjusts att.Confidence by one step using the latest matching prior correction.
// It never changes evidence, the proposed cause, plans or safety; raising needs evidence and no
// injection flags. Returns nil when nothing applies.
func ApplyCorrection(att *Attribution, corrs []CorrectionRecord, selfID string) *AppliedCorrection {
	if att == nil || att.Confidence == "insufficient_evidence" || att.ObjectKind == "" {
		return nil
	}
	sig := MechanismSignature(*att)
	var hit *CorrectionRecord
	for i := range corrs {
		c := &corrs[i]
		if c.IncidentID != selfID && MechanismSignature(c.From) == sig && (hit == nil || !c.At.Before(hit.At)) {
			hit = c
		}
	}
	if hit == nil {
		return nil
	}
	dir, decision, to := -1, "declined", ""
	if hit.To != nil {
		decision = "corrected"
		to = hit.To.ObjectKind + "/" + hit.To.ObjectName + "." + hit.To.Field
		// same mechanism kept but operator raised confidence -> raise; any other correction -> lower
		if MechanismSignature(*hit.To) == sig && confRank(hit.To.Confidence) > confRank(hit.From.Confidence) {
			dir = 1
		}
	}
	if dir > 0 && (len(att.Evidence) == 0 || len(att.InjectionFlags) > 0) {
		return nil
	}
	next := shift(att.Confidence, dir)
	if next == att.Confidence {
		return nil
	}
	ac := &AppliedCorrection{SourceIncident: hit.IncidentID, Link: "/incidents/" + hit.IncidentID, Signature: sig, Decision: decision,
		Effect: map[int]string{-1: "lowered", 1: "raised"}[dir], FromConfidence: att.Confidence, ToConfidence: next, CorrectedTo: to,
		Actor: hit.Actor, Reason: hit.Reason, At: hit.At}
	att.Confidence = next
	att.AppliedCorrection = ac
	return ac
}

func confRank(c string) int {
	for i, x := range confOrder {
		if x == c {
			return i
		}
	}
	return -1
}

// ---- R14 calibration ----

// CalibrationBucket is accuracy for one confidence label.
type CalibrationBucket struct {
	Confidence  string  `json:"confidence"`
	Count       int     `json:"count"`
	Confirmed   int     `json:"confirmed"`
	Declined    int     `json:"declined"`
	Corrected   int     `json:"corrected"`
	Accuracy    float64 `json:"accuracy"` // confirmed / count
	Probability float64 `json:"stated_probability"`
}

type Calibration struct {
	Count   int                 `json:"count"`
	Brier   *float64            `json:"brier_score"` // null when there is no reviewed attribution
	Buckets []CalibrationBucket `json:"buckets"`
	Note    string              `json:"note"`
}

// ComputeCalibration scores operator-reviewed attributions. Confirmed = outcome 1; declined or corrected = 0.
// prob maps a confidence label to its nominal probability (config); labels without one are counted but not Brier-scored.
func ComputeCalibration(incs []Incident, corrs []CorrectionRecord, prob map[string]float64) Calibration {
	latest := map[string]CorrectionRecord{}
	for _, c := range corrs {
		if p, ok := latest[c.IncidentID]; !ok || !c.At.Before(p.At) {
			latest[c.IncidentID] = c
		}
	}
	bs := map[string]*CalibrationBucket{}
	get := func(conf string) *CalibrationBucket {
		if bs[conf] == nil {
			bs[conf] = &CalibrationBucket{Confidence: conf, Probability: prob[conf]}
		}
		return bs[conf]
	}
	var sum float64
	var scored, total int
	add := func(conf, outcome string) {
		b := get(conf)
		b.Count++
		total++
		o := 0.0
		switch outcome {
		case "confirmed":
			b.Confirmed++
			o = 1
		case "declined":
			b.Declined++
		default:
			b.Corrected++
		}
		if p, ok := prob[conf]; ok {
			sum += (p - o) * (p - o)
			scored++
		}
	}
	for _, in := range incs {
		if in.Attribution == nil {
			continue
		}
		if c, ok := latest[in.ID]; ok {
			if c.To == nil {
				add(c.From.Confidence, "declined")
			} else {
				add(c.From.Confidence, "corrected")
			}
		} else if in.Attribution.Status == "confirmed" {
			add(in.Attribution.Confidence, "confirmed")
		}
	}
	out := Calibration{Count: total, Buckets: []CalibrationBucket{}, Note: "reviewed attributions only; confirmed=1, declined/corrected=0; stated_probability is a configured nominal value, not a calibrated probability"}
	for _, b := range bs {
		b.Accuracy = float64(b.Confirmed) / float64(b.Count)
		out.Buckets = append(out.Buckets, *b)
	}
	sort.Slice(out.Buckets, func(i, j int) bool { return confRank(out.Buckets[i].Confidence) > confRank(out.Buckets[j].Confidence) })
	if scored > 0 {
		v := math.Round(sum/float64(scored)*1e6) / 1e6
		out.Brier = &v
	}
	return out
}

// ---- R14 post-incident review ----

type PIRTimelineEntry struct {
	At      string `json:"at"` // +06:00
	Type    string `json:"type"`
	Actor   string `json:"actor"`
	Summary string `json:"summary"`
}

type PIRAction struct {
	At         string `json:"at"`
	Kind       string `json:"kind"`
	Target     string `json:"target"`
	Outcome    string `json:"outcome"`
	ApprovedBy string `json:"approved_by,omitempty"`
	Actor      string `json:"executed_by"`
}

type PIR struct {
	IncidentID   string             `json:"incident_id"`
	Complete     bool               `json:"complete"`
	Status       string             `json:"status"`
	Label        string             `json:"label"`
	Timezone     string             `json:"timezone"`
	Timeline     []PIRTimelineEntry `json:"timeline"`
	Detection    map[string]any     `json:"detection"`
	Attribution  map[string]any     `json:"attribution"`
	RuledOut     []RuledOut         `json:"ruled_out"`
	Actions      []PIRAction        `json:"actions"`
	Verification []map[string]any   `json:"verification"`
	Budget       map[string]any     `json:"budget"`
	AgentErrors  []string           `json:"agent_errors"`
	FollowUps    []string           `json:"follow_ups"`
	Markdown     string             `json:"markdown"`
	Narrative    string             `json:"narrative,omitempty"` // optional LLM polish; never replaces the deterministic sections
}

var bst = time.FixedZone("+06:00", 6*3600)

func pstr(p map[string]any, k string) string {
	if v, ok := p[k]; ok && v != nil {
		return fmt.Sprint(v)
	}
	return ""
}

// BuildPIR assembles a deterministic review from the incident row and its history.
func BuildPIR(inc Incident, hist []HistoryEvent, corrs []CorrectionRecord) PIR {
	r := PIR{IncidentID: inc.ID, Status: string(inc.Status), Timezone: "+06:00", Timeline: []PIRTimelineEntry{}, RuledOut: []RuledOut{},
		Actions: []PIRAction{}, Verification: []map[string]any{}, AgentErrors: []string{}, FollowUps: []string{}}
	r.Complete = inc.Status == StatusResolved || inc.Status == StatusEscalated
	r.Label = "complete"
	if !r.Complete {
		r.Label = "PARTIAL: incident is " + string(inc.Status) + " and not yet resolved or escalated; sections reflect history so far"
	}
	approvers := map[string]string{}
	for _, e := range hist {
		sum := pstr(e.Payload, "summary")
		switch e.Type {
		case EvCauseAttributed, EvCauseDeclined:
			sum = fmt.Sprintf("%s confidence=%s %s decision=%s", pstr(e.Payload, "object"), pstr(e.Payload, "confidence"), pstr(e.Payload, "field"), pstr(e.Payload, "decision"))
		case EvActionExecuted, EvActionRefused, EvActionReplayed:
			sum = fmt.Sprintf("%s on %s %s", pstr(e.Payload, "kind"), pstr(e.Payload, "target"), pstr(e.Payload, "error"))
		case EvSeverityChanged:
			sum = pstr(e.Payload, "from") + " -> " + pstr(e.Payload, "to") + " " + pstr(e.Payload, "reason")
		case "approval_granted":
			approvers[pstr(e.Payload, "action_id")] = e.Actor
			sum = "approved action " + pstr(e.Payload, "action_id")
		}
		r.Timeline = append(r.Timeline, PIRTimelineEntry{At: e.At.In(bst).Format("2006-01-02T15:04:05-07:00"), Type: e.Type, Actor: e.Actor, Summary: strings.TrimSpace(sum)})
		switch e.Type {
		case EvActionExecuted, EvActionRefused:
			r.Actions = append(r.Actions, PIRAction{At: e.At.In(bst).Format("15:04:05"), Kind: pstr(e.Payload, "kind"), Target: pstr(e.Payload, "target"),
				Outcome: map[bool]string{true: "refused", false: "executed"}[e.Type == EvActionRefused], ApprovedBy: approvers[pstr(e.Payload, "action_id")], Actor: e.Actor})
		case EvRecoveryVerified:
			r.Verification = append(r.Verification, map[string]any{"at": e.At.In(bst).Format("15:04:05"), "by": e.Actor, "detail": e.Payload})
		case "model_disagreement":
			r.AgentErrors = append(r.AgentErrors, "model disagreement: "+pstr(e.Payload, "detail"))
		case "reasoning_guardrail_rejected":
			r.AgentErrors = append(r.AgentErrors, "reasoning output rejected: "+pstr(e.Payload, "rejection"))
		case "reasoning_fallback":
			r.AgentErrors = append(r.AgentErrors, "reasoning fell back to "+pstr(e.Payload, "to"))
		}
	}
	ind := inc.Indicator
	r.Detection = map[string]any{"service": inc.Service, "severity": string(inc.Severity), "burn_rate": ind.BurnRate, "raw_error_rate": ind.RawErrorRate,
		"user_visible_error_rate": ind.UserVisible.ErrorRate, "window_start": ind.WindowStart.In(bst).Format(time.RFC3339), "window_end": ind.WindowEnd.In(bst).Format(time.RFC3339)}
	r.Attribution = map[string]any{"status": "none"}
	if a := inc.Attribution; a != nil {
		ev := []map[string]string{}
		for _, e := range a.Evidence {
			ev = append(ev, map[string]string{"id": e.ID, "kind": e.Kind, "summary": e.Summary})
		}
		r.Attribution = map[string]any{"status": a.Status, "object": a.ObjectKind + "/" + a.ObjectName, "field": a.Field, "previous_value": a.PreviousValue,
			"current_value": a.CurrentValue, "change_event": a.ChangeEvent, "author": a.Author, "confidence": a.Confidence, "adapter": a.ReasoningAdapter,
			"narrative": a.Narrative, "evidence": ev}
		if a.AppliedCorrection != nil {
			r.Attribution["applied_correction"] = a.AppliedCorrection
		}
		r.RuledOut = append(r.RuledOut, a.RuledOut...)
		if a.Confidence == "insufficient_evidence" {
			r.FollowUps = append(r.FollowUps, "Attribution had insufficient evidence: identify missing telemetry (see sources_searched) and close the gap.")
		}
	} else {
		r.FollowUps = append(r.FollowUps, "No attribution was produced for this incident.")
	}
	for _, c := range corrs {
		if c.IncidentID != inc.ID {
			continue
		}
		if c.To == nil {
			r.AgentErrors = append(r.AgentErrors, fmt.Sprintf("operator %s declined the proposed cause %s/%s (%s)", c.Actor, c.From.ObjectKind, c.From.ObjectName, c.Reason))
		} else {
			r.AgentErrors = append(r.AgentErrors, fmt.Sprintf("operator %s corrected %s/%s.%s -> %s/%s.%s (%s)", c.Actor, c.From.ObjectKind, c.From.ObjectName, c.From.Field, c.To.ObjectKind, c.To.ObjectName, c.To.Field, c.Reason))
		}
		r.FollowUps = append(r.FollowUps, "Review the operator correction; it will be reused as a prior for matching mechanisms (object_kind+field+failure_mode).")
	}
	remaining := math.Max(0, 1-inc.BudgetConsumed)
	r.Budget = map[string]any{"consumed_fraction": inc.BudgetConsumed, "remaining_fraction": remaining, "basis": "fraction of the SLO window error budget consumed by this incident's measured window"}
	if inc.Verification == nil {
		r.FollowUps = append(r.FollowUps, "Recovery is not yet verified (cause removed and symptom resolved).")
	}
	if len(r.Actions) == 0 {
		r.FollowUps = append(r.FollowUps, "No recovery action was executed.")
	}
	r.Markdown = r.markdown()
	return r
}

func (r PIR) markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Post-incident review: %s\n\n**Status:** %s (%s). Times are %s.\n\n", r.IncidentID, r.Status, r.Label, r.Timezone)
	b.WriteString("## Timeline\n")
	if len(r.Timeline) == 0 {
		b.WriteString("- no history recorded\n")
	}
	for _, t := range r.Timeline {
		fmt.Fprintf(&b, "- %s %s (%s) %s\n", t.At, t.Type, t.Actor, t.Summary)
	}
	fmt.Fprintf(&b, "\n## Detection\nservice %v, severity %v, burn rate %v, raw error rate %v, user-visible error rate %v\n", r.Detection["service"], r.Detection["severity"], r.Detection["burn_rate"], r.Detection["raw_error_rate"], r.Detection["user_visible_error_rate"])
	b.WriteString("\n## Attribution\n")
	if r.Attribution["status"] == "none" {
		b.WriteString("none\n")
	} else {
		fmt.Fprintf(&b, "%v (%v) field %v: %v -> %v, confidence %v, status %v\n", r.Attribution["object"], r.Attribution["change_event"], r.Attribution["field"], r.Attribution["previous_value"], r.Attribution["current_value"], r.Attribution["confidence"], r.Attribution["status"])
		if ev, ok := r.Attribution["evidence"].([]map[string]string); ok {
			for _, e := range ev {
				fmt.Fprintf(&b, "- evidence %s [%s] %s\n", e["id"], e["kind"], e["summary"])
			}
		}
		if ac, ok := r.Attribution["applied_correction"].(*AppliedCorrection); ok {
			fmt.Fprintf(&b, "- prior correction from %s %s confidence %s -> %s\n", ac.SourceIncident, ac.Effect, ac.FromConfidence, ac.ToConfidence)
		}
	}
	b.WriteString("\n## Ruled out\n")
	for _, x := range r.RuledOut {
		fmt.Fprintf(&b, "- %v\n", x)
	}
	if len(r.RuledOut) == 0 {
		b.WriteString("- none recorded\n")
	}
	b.WriteString("\n## Actions\n")
	for _, a := range r.Actions {
		fmt.Fprintf(&b, "- %s %s on %s, %s, approved by %s, run by %s\n", a.At, a.Kind, a.Target, a.Outcome, orDash(a.ApprovedBy), a.Actor)
	}
	if len(r.Actions) == 0 {
		b.WriteString("- none\n")
	}
	b.WriteString("\n## Verification\n")
	for _, v := range r.Verification {
		fmt.Fprintf(&b, "- %v by %v: %v\n", v["at"], v["by"], v["detail"])
	}
	if len(r.Verification) == 0 {
		b.WriteString("- no verification measurement recorded\n")
	}
	fmt.Fprintf(&b, "\n## Error budget\nconsumed %v, remaining %v (%v)\n", r.Budget["consumed_fraction"], r.Budget["remaining_fraction"], r.Budget["basis"])
	b.WriteString("\n## What the agent got wrong\n")
	for _, x := range r.AgentErrors {
		fmt.Fprintf(&b, "- %s\n", x)
	}
	if len(r.AgentErrors) == 0 {
		b.WriteString("- nothing recorded (no corrections or model disagreement)\n")
	}
	b.WriteString("\n## Follow-ups\n")
	for _, x := range r.FollowUps {
		fmt.Fprintf(&b, "- %s\n", x)
	}
	if len(r.FollowUps) == 0 {
		b.WriteString("- none\n")
	}
	return b.String()
}

func orDash(s string) string {
	if s == "" {
		return "n/a"
	}
	return s
}
