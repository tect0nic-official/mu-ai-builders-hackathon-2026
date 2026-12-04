package domain_test

import (
	"testing"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

func TestLadder(t *testing.T) {
	tr := tiers()
	w := func(d time.Duration, req, errs int64, cov time.Duration) domain.WindowCount {
		return domain.WindowCount{Window: d, Requests: req, Errors: errs, Covered: cov}
	}
	tests := []struct {
		name         string
		wins         []domain.WindowCount
		firing0      bool
		insufficient bool
		longNil      bool
	}{
		{"both exceed", []domain.WindowCount{w(time.Hour, 1000, 20, time.Hour), w(5*time.Minute, 100, 20, 5*time.Minute)}, true, false, false},
		{"long below", []domain.WindowCount{w(time.Hour, 1000, 5, time.Hour), w(5*time.Minute, 100, 20, 5*time.Minute)}, false, false, false},
		{"short below", []domain.WindowCount{w(time.Hour, 1000, 50, time.Hour), w(5*time.Minute, 100, 1, 5*time.Minute)}, false, false, false},
		{"long window not covered", []domain.WindowCount{w(time.Hour, 100, 20, 5*time.Minute), w(5*time.Minute, 100, 20, 5*time.Minute)}, false, true, true},
		{"missing windows", nil, false, true, true},
		{"zero requests", []domain.WindowCount{w(time.Hour, 0, 0, time.Hour), w(5*time.Minute, 0, 0, 5*time.Minute)}, false, true, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := domain.EvaluateLadder(tr, 0.999, tc.wins, "")
			if len(got) != 2 {
				t.Fatalf("len=%d", len(got))
			}
			g := got[0]
			if g.Firing != tc.firing0 || g.InsufficientData != tc.insufficient || (g.LongBurn == nil) != tc.longNil {
				t.Fatalf("%+v", g)
			}
			if g.Long != "1h" || g.Short != "5m" {
				t.Fatalf("labels %+v", g)
			}
		})
	}
}

func TestSLILadderInsufficientForFiveMinuteFixture(t *testing.T) {
	obs := make([]domain.Observation, 1000)
	for i := range obs {
		obs[i] = ob(i < 142)
		obs[i].OffsetSec = int32(i % 300)
	}
	res, _ := domain.ComputeSLI(in(obs))
	l := res.Indicator.Ladder[0]
	if !l.InsufficientData || l.Firing || l.LongBurn != nil || l.ShortBurn == nil || *l.ShortBurn < 100 {
		t.Fatalf("%+v", l)
	}
}

func TestFormatDuration(t *testing.T) {
	for d, want := range map[time.Duration]string{5 * time.Minute: "5m", time.Hour: "1h", 72 * time.Hour: "3d", 90 * time.Second: "1m30s", 0: "0s"} {
		if got := domain.FormatDuration(d); got != want {
			t.Errorf("%v -> %s want %s", d, got, want)
		}
	}
}

// Errata 5: a 5-minute fixture, 30000 requests, 4260 errors (A: 14.2%, burn 142).
func TestLadderAssumptions(t *testing.T) {
	tr := tiers()
	wins := []domain.WindowCount{
		{Window: time.Hour, Requests: 30000, Errors: 4260, Covered: 5 * time.Minute},
		{Window: 5 * time.Minute, Requests: 30000, Errors: 4260, Covered: 5 * time.Minute},
	}
	strict := domain.EvaluateLadder(tr, 0.999, wins, domain.AssumeStrict)
	if strict[0].Firing || !strict[0].InsufficientData || strict[0].LongBurn != nil {
		t.Fatalf("strict: %+v", strict[0])
	}
	sus := domain.EvaluateLadder(tr, 0.999, wins, domain.AssumeSustained)[0]
	if !sus.Firing || !sus.LongAssumed || sus.ShortAssumed || *sus.LongBurn < 141.9 || *sus.LongBurn > 142.1 {
		t.Fatalf("sustained: %+v", sus)
	}
	clean := domain.EvaluateLadder(tr, 0.999, wins, domain.AssumeCleanPrior)[0]
	if clean.Firing || clean.InsufficientData || *clean.LongBurn < 11.8 || *clean.LongBurn > 11.9 || *clean.ShortBurn < 141.9 {
		t.Fatalf("clean_prior (errata 5, 1h burn 11.8x): %+v %v", clean, *clean.LongBurn)
	}
	if _, ok := domain.PageFiring([]domain.LadderResult{clean}); ok {
		t.Fatal("clean_prior must not page")
	}
	if r, ok := domain.PageFiring([]domain.LadderResult{sus}); !ok || r.Tier != 1 {
		t.Fatal("sustained must page tier 1")
	}
	// Corrected B: edge burn 0.7x never fires under any assumption.
	b := []domain.WindowCount{{Window: time.Hour, Requests: 25758, Errors: 18, Covered: 5 * time.Minute}, {Window: 5 * time.Minute, Requests: 25758, Errors: 18, Covered: 5 * time.Minute}}
	for _, m := range []string{domain.AssumeStrict, domain.AssumeSustained, domain.AssumeCleanPrior} {
		if _, ok := domain.PageFiring(domain.EvaluateLadder(tr, 0.999, b, m)); ok {
			t.Fatalf("B must not page under %s", m)
		}
	}
}
