package domain

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPipeRunsStagesInOrderAndTypesFlow(t *testing.T) {
	var order []string
	a := StageFunc[string, int]{N: "a", F: func(_ context.Context, s string) (int, *Stop, error) {
		order = append(order, "a")
		return len(s), nil, nil
	}}
	b := StageFunc[int, string]{N: "b", F: func(_ context.Context, n int) (string, *Stop, error) {
		order = append(order, "b")
		return strings.Repeat("x", n), nil, nil
	}}
	out, stop, err := Pipe[string, int, string](a, b).Run(context.Background(), "abc")
	if err != nil || stop != nil || out != "xxx" || strings.Join(order, "") != "ab" {
		t.Fatalf("out=%q stop=%v err=%v order=%v", out, stop, err, order)
	}
}

func TestPipeStopHaltsChainWithReason(t *testing.T) {
	ran := false
	a := StageFunc[int, int]{N: "measure", F: func(context.Context, int) (int, *Stop, error) {
		return 0, &Stop{Stage: "measure", Reason: "no traffic"}, nil
	}}
	b := StageFunc[int, int]{N: "later", F: func(_ context.Context, n int) (int, *Stop, error) { ran = true; return n, nil, nil }}
	_, stop, err := Pipe[int, int, int](a, b).Run(context.Background(), 1)
	if err != nil || stop == nil || stop.Stage != "measure" || stop.Reason != "no traffic" || ran {
		t.Fatalf("stop=%v err=%v ran=%v", stop, err, ran)
	}
	boom := errors.New("boom")
	e := StageFunc[int, int]{N: "e", F: func(context.Context, int) (int, *Stop, error) { return 0, nil, boom }}
	if _, _, err := Pipe[int, int, int](e, b).Run(context.Background(), 1); !errors.Is(err, boom) || ran {
		t.Fatal("error must halt the chain")
	}
}

func TestStageNamesAreTheEightStageChain(t *testing.T) {
	if len(StageNames) != 8 || StageNames[0] != "detect" || StageNames[7] != "act_verify" {
		t.Fatalf("%v", StageNames)
	}
}

func TestEventBusFanOutAndPanicContainment(t *testing.T) {
	var b EventBus
	got := 0
	b.Subscribe(func(context.Context, Event) { panic("bad subscriber") })
	b.Subscribe(func(_ context.Context, e Event) {
		if e.EventName() == "state_changed" && e.EntityID() == "INC-1" {
			got++
		}
	})
	b.Publish(context.Background(), StateChanged{Entity: "INC-1", Field: "status", From: "A", To: "B"})
	if got != 1 {
		t.Fatal("subscriber after a panicking one must still run")
	}
	for _, e := range []Event{StageCompleted{}, StageStopped{}, HumanDecision{}, ActionExecutedEvent{}} {
		if e.EventName() == "" {
			t.Fatal("event name")
		}
	}
}

func tp(b bool) *bool   { return &b }
func ip(n int32) *int32 { return &n }

func TestSpecificationMatchesAndExplains(t *testing.T) {
	canary := RuleSpec{Rule: ExclusionRule{ID: "canary", Enabled: true, Match: ExclusionMatch{IsCanary: tp(true)}}}
	retry := RuleSpec{Rule: ExclusionRule{ID: "retry", Enabled: true, Match: ExclusionMatch{AttemptNumberGT: ip(1)}}}
	if got := canary.Explain(4242); got != "removed 4,242 requests: rollout = canary" {
		t.Fatalf("explain %q", got)
	}
	if !canary.Matches(&Observation{Canary: true}) || canary.Matches(&Observation{}) {
		t.Fatal("canary match")
	}
	both := And(canary, retry)
	if both.Matches(&Observation{Canary: true, Attempt: 1}) || !both.Matches(&Observation{Canary: true, Attempt: 2}) {
		t.Fatal("and")
	}
	if !Or(canary, retry).Matches(&Observation{Attempt: 2}) || Not(canary).Matches(&Observation{Canary: true}) {
		t.Fatal("or/not")
	}
	off := RuleSpec{Rule: ExclusionRule{ID: "mesh", Enabled: false, Match: ExclusionMatch{MeshRejected: tp(true)}}}
	if off.Matches(&Observation{MeshRejected: true}) || !strings.Contains(off.Explain(0), "disabled") {
		t.Fatal("disabled rule")
	}
}

func TestSLIExclusionsCarryExplanations(t *testing.T) {
	r := ExclusionRule{ID: "canary", Enabled: true, Match: ExclusionMatch{IsCanary: tp(true)}}
	res, err := ComputeSLI(SLIInput{Service: "s", Objective: 0.999, BudgetWindow: 720 * time.Hour, WindowEnd: time.Unix(1700000000, 0), WindowStart: time.Unix(1700000000, 0).Add(-time.Hour),
		Rules: []ExclusionRule{r}, Observations: []Observation{{Service: "s", Canary: true}, {Service: "s"}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Indicator.Exclusions[0].Explanation; got != "removed 1 requests: rollout = canary" {
		t.Fatalf("explanation %q", got)
	}
}

func TestFormatCount(t *testing.T) {
	for in, want := range map[int64]string{0: "0", 999: "999", 1000: "1,000", 1234567: "1,234,567", -4242: "-4,242"} {
		if got := FormatCount(in); got != want {
			t.Fatalf("%d -> %s", in, got)
		}
	}
}

func TestStrategiesResolveByConfigName(t *testing.T) {
	if b, err := NewBudgetStrategy(""); err != nil || b.Consumed(0.5, 2) != 1 || b.Explain() == "" {
		t.Fatal("budget")
	}
	if _, err := NewBudgetStrategy("nope"); err == nil {
		t.Fatal("unknown budgeting must error")
	}
	for _, n := range []string{AssumeStrict, AssumeSustained, AssumeCleanPrior} {
		if s, err := NewLadderStrategy(n); err != nil || s.Kind() != "ladder" || s.Explain() == "" {
			t.Fatal("ladder", n)
		}
	}
	for _, a := range []Autonomy{L0, L1, L2, L3} {
		if s, err := NewAutonomyStrategy(a); err != nil || s.Name() != string(a) {
			t.Fatal("autonomy", a)
		}
	}
	if _, err := NewAutonomyStrategy("L9"); err == nil {
		t.Fatal("unknown autonomy must error")
	}
}

func TestRebuildFoldsEventsAndDiffFindsDrift(t *testing.T) {
	ev := []HistoryEvent{
		{Type: EvStateChanged, Payload: map[string]any{"field": "status", "to": "DETECTED"}},
		{Type: EvStateChanged, Payload: map[string]any{"field": "severity", "to": "SEV-1"}},
		{Type: EvCauseAttributed, Payload: map[string]any{"confidence": "high", "object": "DestinationRule/x", "field": "f"}},
		{Type: EvActionExecuted, Payload: map[string]any{"action_id": "P-A1"}},
		{Type: EvRecoveryVerified, Payload: map[string]any{"cause_removed": true, "symptom_resolved": false}},
	}
	v := Rebuild(ev)
	if v.Status != "DETECTED" || v.Severity != "SEV-1" || v.Actions["P-A1"] != "executed" || v.Verification == nil || !v.Verification.CauseRemoved || v.Attribution.Object != "DestinationRule/x" {
		t.Fatalf("%+v", v)
	}
	if d := Diff(v, v); len(d) != 0 {
		t.Fatal(d)
	}
	w := Rebuild(append(ev, HistoryEvent{Type: EvIncidentReopened}))
	if d := Diff(v, w); len(d) != 1 || d[0] != "verification" {
		t.Fatalf("diff %v", d)
	}
}
