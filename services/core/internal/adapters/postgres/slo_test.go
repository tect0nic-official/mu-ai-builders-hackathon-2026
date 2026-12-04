package postgres_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/app"
)

// TestLiveSLOSharedAcrossReplicas: a PUT /slo handled by one replica is adopted by another
// (and by a restarted process) because the active objective lives in Postgres.
func TestLiveSLOSharedAcrossReplicas(t *testing.T) {
	st, _ := open(t)
	a, _ := newSvc(t, st)
	b, _ := newSvc(t, st) // second replica on the same database
	ctx := context.Background()
	boss := app.Actor{Name: "boss", Role: "approver"}
	base := a.ActiveSLO(ctx)
	obj := 0.99
	if base.Objective == obj {
		obj = 0.98
	}
	key := fmt.Sprintf("slo-%d", time.Now().UnixNano())
	if _, err := a.SetSLO(ctx, boss, key, "", app.SLOReq{Objective: &obj}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { // restore so later tests see the original objective
		o := base.Objective
		_, _ = a.SetSLO(ctx, boss, key+"-restore", "", app.SLOReq{Objective: &o})
	})
	got := b.ActiveSLO(ctx)
	if got.Objective != obj || got.Version <= base.Version || len(got.Ladder) != len(base.Ladder) {
		t.Fatalf("replica b sees %+v, want objective %v after version %d", got, obj, base.Version)
	}
	c, _ := newSvc(t, st) // restart
	if c.ActiveSLO(ctx).Objective != obj {
		t.Fatal("restart lost the objective")
	}
}
