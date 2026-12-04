package postgres_test

import (
	"context"
	"fmt"
	neturl "net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/fixture"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/postgres"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/remediation/sim"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/app"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/config"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

type wall struct{}

func (wall) Now() time.Time { return time.Now().UTC() }

type goodReasoning struct{}

func (goodReasoning) Attribute(_ context.Context, in ports.AttributionRequest) (domain.Attribution, error) {
	c := in.Changes[0]
	for _, x := range in.Changes {
		if x.At.After(c.At) {
			c = x
		}
	}
	return domain.Attribution{ObjectKind: c.ObjectKind, ObjectName: c.ObjectName, Field: c.Field, Confidence: "high", ReasoningAdapter: "rules",
		Evidence: []domain.Evidence{{ID: c.ID, Kind: "change", Ref: c.ID, Label: domain.LabelMeasured}}}, nil
}

func open(t *testing.T) (*postgres.Store, string) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	st, err := postgres.Open(context.Background(), url, wall{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	return st, url
}

func newSvc(t *testing.T, st ports.Store) (*app.Service, *sim.Sim) {
	slo, err := config.LoadSLO("../../../config/slo.yaml")
	if err != nil {
		t.Fatal(err)
	}
	agent, _ := config.LoadAgent("../../../config/agent.yaml")
	rules, _ := slo.ExclusionRules()
	pol := app.Policy{Services: map[string]domain.ServiceSLO{}, Rules: rules, Tiers: slo.Tiers(), Safety: slo.SafetyPolicy(), Recovery: agent.RecoveryPolicy(), MaxAutonomy: agent.MaxAutonomy(), Budgets: agent.AgentBudgets(),
		ApprovalTimeout: agent.ApprovalTimeout(), DefaultAutonomy: domain.L1}
	for n := range slo.Services {
		pol.Services[n], _ = slo.Service(n)
	}
	pol.Verification = slo.VerificationPolicy()
	src := fixture.NewSource("../../../../../fixtures/corrected")
	sm := sim.New(src)
	svc, err := app.New(app.Deps{Store: st, Scenarios: src, Reasoning: goodReasoning{}, Remediation: sm, Clock: wall{}, Policy: pol, InstanceID: "pg-test"})
	if err != nil {
		t.Fatal(err)
	}
	return svc, sm
}

func field(t *testing.T, r app.Result, k string) string {
	t.Helper()
	var m map[string]any
	if err := jsonUnmarshal(r.Body, &m); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprint(m[k])
}

func TestLifecycleAndConcurrentIdempotencyOnPostgres(t *testing.T) {
	st, _ := open(t)
	svc, sm := newSvc(t, st)
	ctx := context.Background()
	op, ap := app.Actor{Name: "op", Role: "operator"}, app.Actor{Name: "boss", Role: "approver"}
	run, err := svc.RunScenario(ctx, op, fmt.Sprintf("run-%d", time.Now().UnixNano()), "A")
	if err != nil {
		t.Fatal(err)
	}
	id := field(t, run, "id")
	for i := 0; i < 5; i++ { // other tests may leave jobs; drain until ours is attributed
		if _, err := svc.ProcessOutbox(ctx, 50); err != nil {
			t.Fatal(err)
		}
	}
	inc, err := svc.Incident(ctx, id)
	if err != nil || inc.Status != domain.StatusAttributed {
		t.Fatalf("status %v err %v", inc.Status, err)
	}
	pl, err := svc.CreatePlan(ctx, op, "plan-"+id, id, app.PlanReq{})
	if err != nil {
		t.Fatal(err)
	}
	inc, _ = svc.Incident(ctx, id)
	_ = pl
	planID := inc.Plans[0].ID
	var actID string
	for _, a := range inc.Plans[0].Actions {
		if a.Kind == domain.ActRollBack {
			actID = a.ID
		}
	}
	if _, err := svc.Approvals(ctx, ap, "appr-"+id, id, app.ApprovalReq{PlanID: planID, ActionID: actID, Decision: "approve", Reason: "ok"}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	fresh, replays := 0, 0
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := svc.Execute(ctx, op, "same-"+id, id, app.ActionReq{PlanID: planID, ActionID: actID})
			if err != nil {
				t.Error(err)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			if r.Replayed {
				replays++
			} else {
				fresh++
			}
		}()
	}
	wg.Wait()
	if fresh != 1 || replays != 19 || sm.Applied() != 1 {
		t.Fatalf("fresh=%d replays=%d applied=%d", fresh, replays, sm.Applied())
	}
	inc, _ = svc.Incident(ctx, id)
	if inc.Status != domain.StatusVerifying || inc.Plans[0].Status != domain.PlanExecuted {
		t.Fatalf("status %v plan %v", inc.Status, inc.Plans[0].Status)
	}
	h, err := svc.History(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	var executed, replayed int
	for _, e := range h {
		switch e.Type {
		case domain.EvActionExecuted:
			executed++
		case domain.EvActionReplayed:
			replayed++
		}
	}
	if executed != 1 || replayed != 19 {
		t.Fatalf("history executed=%d replayed=%d", executed, replayed)
	}
	// different body, same key -> mismatch
	if _, err := svc.Execute(ctx, op, "same-"+id, id, app.ActionReq{PlanID: planID, ActionID: planID + "-A1"}); domain.CodeOf(err) != domain.CodeIdempotencyMismatch {
		t.Fatalf("want mismatch, got %v", err)
	}
	// close without verification -> refusal recorded
	if _, err := svc.Close(ctx, op, "close-"+id, id, app.ClosureReq{Summary: "x"}); domain.CodeOf(err) != domain.CodeVerificationMissing {
		t.Fatalf("want VERIFICATION_MISSING, got %v", err)
	}
	// kill switch -> all L0 in one tx
	if _, err := svc.KillSwitch(ctx, app.Actor{Name: "root", Role: "admin"}, fmt.Sprintf("ks-%d", time.Now().UnixNano()), app.KillSwitchReq{Engaged: ptr(true), Reason: "drill"}); err != nil {
		t.Fatal(err)
	}
	all, _ := svc.ListIncidents(ctx, "", "", "")
	for _, i := range all {
		if i.Autonomy != domain.L0 {
			t.Fatalf("%s autonomy %s", i.ID, i.Autonomy)
		}
	}
	if _, err := svc.KillSwitch(ctx, app.Actor{Name: "root", Role: "admin"}, fmt.Sprintf("ks2-%d", time.Now().UnixNano()), app.KillSwitchReq{Engaged: ptr(false), Reason: "done"}); err != nil {
		t.Fatal(err)
	}
}

func ptr[T any](v T) *T { return &v }

func TestOptimisticLockConflict(t *testing.T) {
	st, _ := open(t)
	svc, _ := newSvc(t, st)
	ctx := context.Background()
	run, err := svc.RunScenario(ctx, app.Actor{Name: "op", Role: "operator"}, fmt.Sprintf("ol-%d", time.Now().UnixNano()), "B")
	if err != nil {
		t.Fatal(err)
	}
	id := field(t, run, "id")
	err = st.InTx(ctx, func(a ports.Tx) error {
		ia, err := a.Incident(id)
		if err != nil {
			return err
		}
		// a concurrent writer commits between our read and write
		if err := st.InTx(ctx, func(b ports.Tx) error {
			ib, _ := b.Incident(id)
			ib.Summary = "b wins"
			return b.SaveIncident(ib)
		}); err != nil {
			return err
		}
		ia.Summary = "a loses"
		return a.SaveIncident(ia)
	})
	if err != ports.ErrConflict {
		t.Fatalf("want ErrConflict, got %v", err)
	}
	got, _ := st.Incident(ctx, id)
	if got.Summary != "b wins" {
		t.Fatalf("summary %q", got.Summary)
	}
}

func TestHistoryIsAppendOnlyForAppRole(t *testing.T) {
	_, url := open(t)
	// always connect as the non-owner app role (migration 0001), whichever role TEST_DATABASE_URL uses
	u, err := neturl.Parse(url)
	if err != nil {
		t.Fatal(err)
	}
	u.User = neturl.UserPassword("app_user", "change_me")
	c, err := pgx.Connect(context.Background(), u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := c.Close(context.Background()); err != nil {
			t.Errorf("close: %v", err)
		}
	})
	if _, err := c.Exec(context.Background(), `UPDATE history_events SET actor='x'`); err == nil {
		t.Fatal("app role could UPDATE history_events")
	}
	if _, err := c.Exec(context.Background(), `DELETE FROM history_events`); err == nil {
		t.Fatal("app role could DELETE history_events")
	}
}

func TestLeaseLeaderElection(t *testing.T) {
	st, _ := open(t)
	ctx := context.Background()
	name := fmt.Sprintf("lease-%d", time.Now().UnixNano())
	if ok, err := st.AcquireLease(ctx, name, "w1", 500*time.Millisecond); !ok || err != nil {
		t.Fatalf("w1 %v %v", ok, err)
	}
	if ok, _ := st.AcquireLease(ctx, name, "w2", 500*time.Millisecond); ok {
		t.Fatal("w2 stole a live lease")
	}
	if ok, _ := st.AcquireLease(ctx, name, "w1", 500*time.Millisecond); !ok {
		t.Fatal("w1 could not renew")
	}
	time.Sleep(700 * time.Millisecond)
	if ok, _ := st.AcquireLease(ctx, name, "w2", time.Second); !ok {
		t.Fatal("w2 could not take expired lease")
	}
}

func TestOutboxSkipLockedAndBackoff(t *testing.T) {
	st, _ := open(t)
	ctx := context.Background()
	agg := fmt.Sprintf("obx-%d", time.Now().UnixNano())
	if err := st.InTx(ctx, func(tx ports.Tx) error {
		for i := 0; i < 10; i++ {
			if err := tx.Enqueue(ports.OutboxMessage{Aggregate: agg, Topic: "noop", Payload: []byte(`{}`)}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	seen := map[string]int{}
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 5; i++ {
				ms, err := st.ClaimOutbox(ctx, 3, time.Minute, 5)
				if err != nil {
					t.Error(err)
					return
				}
				mu.Lock()
				for _, m := range ms {
					if m.Aggregate == agg {
						seen[m.ID]++
					}
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	for id, n := range seen {
		if n != 1 {
			t.Fatalf("message %s claimed %d times", id, n)
		}
	}
	if len(seen) != 10 {
		t.Fatalf("claimed %d of 10", len(seen))
	}
	for id := range seen {
		if err := st.FailOutbox(ctx, id, "boom", time.Hour); err != nil {
			t.Fatal(err)
		}
		if err := st.CompleteOutbox(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
}

func TestNextIDNoTruncateAfter999(t *testing.T) {
	_, url := open(t)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	prefix := fmt.Sprintf("T%d", time.Now().UnixNano())
	seen := map[string]bool{}
	for i := 1; i <= 1005; i++ {
		var id string
		if err := conn.QueryRow(ctx, `SELECT next_id($1)`, prefix).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if seen[id] {
			t.Fatalf("duplicate id %s at %d", id, i)
		}
		seen[id] = true
		if i == 1000 && id != prefix+"-1000" {
			t.Fatalf("got %s", id)
		}
		if i == 7 && id != prefix+"-007" {
			t.Fatalf("got %s", id)
		}
	}
	_, _ = conn.Exec(ctx, `DELETE FROM id_counters WHERE prefix=$1`, prefix)
}

// slo_eval (Part II counter evaluation) must survive a save/load round trip and a later re-save.
func TestSLOEvalRoundTrips(t *testing.T) {
	st, _ := open(t)
	svc, _ := newSvc(t, st)
	ctx := context.Background()
	run, err := svc.RunScenario(ctx, app.Actor{Name: "op", Role: "operator"}, fmt.Sprintf("se-%d", time.Now().UnixNano()), "B")
	if err != nil {
		t.Fatal(err)
	}
	id := field(t, run, "id")
	ev := &domain.SLOEval{Method: "occurrences", Objective: 0.999, Points: 4320, Alerts: []domain.SLOAlert{{Kind: "latency", Key: "/v1/x"}}, EvidenceGaps: []string{"traces: none"}}
	if err := st.InTx(ctx, func(tx ports.Tx) error {
		i, err := tx.Incident(id)
		if err != nil {
			return err
		}
		i.SLOEval = ev
		return tx.SaveIncident(i)
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.InTx(ctx, func(tx ports.Tx) error { // a later writer that does not touch SLOEval keeps it
		i, _ := tx.Incident(id)
		i.Summary = "later"
		return tx.SaveIncident(i)
	}); err != nil {
		t.Fatal(err)
	}
	got, err := st.Incident(ctx, id)
	if err != nil || got.SLOEval == nil || got.SLOEval.Points != 4320 || len(got.SLOEval.Alerts) != 1 || got.SLOEval.Alerts[0].Key != "/v1/x" {
		t.Fatalf("slo_eval lost: %+v %v", got.SLOEval, err)
	}
}
