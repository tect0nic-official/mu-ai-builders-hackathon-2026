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
			got := domain.EvaluateLadder(tr, 0.999, tc.wins)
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
