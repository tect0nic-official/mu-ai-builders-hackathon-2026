package domain_test

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

var t0 = time.Date(2026, 12, 3, 2, 0, 0, 0, time.FixedZone("BST", 6*3600))

func bp(b bool) *bool   { return &b }
func ip(i int32) *int32 { return &i }

func rules() []domain.ExclusionRule {
	return []domain.ExclusionRule{
		{ID: "canary-route", Enabled: true, Match: domain.ExclusionMatch{IsCanary: bp(true)}},
		{ID: "mesh-local-rate-limit", Enabled: true, Match: domain.ExclusionMatch{MeshRejected: bp(true)}},
		{ID: "retried-attempt", Enabled: true, Match: domain.ExclusionMatch{AttemptNumberGT: ip(1)}},
	}
}

func tiers() []domain.LadderTier {
	return []domain.LadderTier{
		{Tier: 1, Long: time.Hour, Short: 5 * time.Minute, Factor: 14.4},
		{Tier: 2, Long: 6 * time.Hour, Short: 30 * time.Minute, Factor: 6},
	}
}

func in(obs []domain.Observation) domain.SLIInput {
	return domain.SLIInput{Service: "payments-api", Objective: 0.999, WindowStart: t0, WindowEnd: t0.Add(5 * time.Minute),
		BudgetWindow: 30 * 24 * time.Hour, Rules: rules(), Tiers: tiers(), Observations: obs}
}

func ob(err bool) domain.Observation {
	return domain.Observation{Service: "payments-api", Error: err, Attempt: 1, OffsetSec: 10}
}

func TestSLIEdgeCases(t *testing.T) {
	canaryErr := domain.Observation{Service: "payments-api", Error: true, Attempt: 1, Canary: true, OffsetSec: 5}
	retry := domain.Observation{Service: "payments-api", Error: true, Attempt: 2, OffsetSec: 5}
	tests := []struct {
		name              string
		obs               []domain.Observation
		mut               func(*domain.SLIInput)
		wantRaw           int64
		wantUV, wantUVErr int64
		wantBurn          float64
		wantErr           error
	}{
		{name: "empty", obs: nil, wantRaw: 0},
		{name: "nil-slice-and-rules", obs: []domain.Observation{}, mut: func(i *domain.SLIInput) { i.Rules = nil }},
		{name: "all errors", obs: []domain.Observation{ob(true), ob(true)}, wantRaw: 2, wantUV: 2, wantUVErr: 2, wantBurn: 1000},
		{name: "all excluded", obs: []domain.Observation{canaryErr, canaryErr}, wantRaw: 2, wantUV: 0, wantBurn: 0},
		{name: "excluded plus clean", obs: []domain.Observation{canaryErr, ob(false), ob(false), ob(false)}, wantRaw: 4, wantUV: 3},
		{name: "retry excluded", obs: []domain.Observation{retry, ob(true), ob(false)}, wantRaw: 3, wantUV: 2, wantUVErr: 1, wantBurn: 500},
		{name: "other service ignored", obs: []domain.Observation{{Service: "x", Error: true, Attempt: 1}, ob(false)}, wantRaw: 1, wantUV: 1},
		{name: "objective zero", obs: []domain.Observation{ob(false)}, mut: func(i *domain.SLIInput) { i.Objective = 0 }, wantErr: domain.ErrInvalidObjective},
		{name: "objective one", obs: []domain.Observation{ob(false)}, mut: func(i *domain.SLIInput) { i.Objective = 1 }, wantErr: domain.ErrInvalidObjective},
		{name: "objective NaN", obs: nil, mut: func(i *domain.SLIInput) { i.Objective = math.NaN() }, wantErr: domain.ErrInvalidObjective},
		{name: "objective Inf", obs: nil, mut: func(i *domain.SLIInput) { i.Objective = math.Inf(1) }, wantErr: domain.ErrInvalidObjective},
		{name: "rule without criteria", obs: nil, mut: func(i *domain.SLIInput) { i.Rules = []domain.ExclusionRule{{ID: "ghost", Enabled: true}} }, wantErr: domain.ErrUnknownExclusion},
		{name: "too many rules", obs: nil, mut: func(i *domain.SLIInput) {
			for len(i.Rules) < 12 {
				i.Rules = append(i.Rules, i.Rules[0])
			}
		}, wantErr: domain.ErrTooManyExclusions},
		{name: "disabled rule keeps rows", obs: []domain.Observation{canaryErr, ob(false)}, mut: func(i *domain.SLIInput) { i.Rules[0].Enabled = false }, wantRaw: 2, wantUV: 2, wantUVErr: 1, wantBurn: 500},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			si := in(tc.obs)
			si.Rules = rules()
			if tc.mut != nil {
				tc.mut(&si)
			}
			res, err := domain.ComputeSLI(si)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			ind := res.Indicator
			if ind.RawRequests != tc.wantRaw || ind.UserVisible.Requests != tc.wantUV || ind.UserVisible.Errors != tc.wantUVErr {
				t.Fatalf("raw=%d uv=%d uverr=%d", ind.RawRequests, ind.UserVisible.Requests, ind.UserVisible.Errors)
			}
			if math.Abs(ind.BurnRate-tc.wantBurn) > 1e-6 {
				t.Fatalf("burn=%v want %v", ind.BurnRate, tc.wantBurn)
			}
			for _, v := range []float64{ind.RawErrorRate, ind.UserVisible.ErrorRate, ind.BurnRate, ind.BudgetConsumed} {
				if math.IsNaN(v) || math.IsInf(v, 0) {
					t.Fatalf("non-finite value in %+v", ind)
				}
			}
			if ind.NoData != (tc.wantUV == 0) {
				t.Fatalf("NoData=%v", ind.NoData)
			}
		})
	}
}

func TestExclusionAccountingAndWithoutRule(t *testing.T) {
	obs := []domain.Observation{}
	for i := 0; i < 90; i++ {
		obs = append(obs, ob(false))
	}
	for i := 0; i < 10; i++ { // 10 canary rows, all errors
		o := ob(true)
		o.Canary = true
		obs = append(obs, o)
	}
	res, err := domain.ComputeSLI(in(obs))
	if err != nil {
		t.Fatal(err)
	}
	ex := res.Indicator.Exclusions
	if ex[0].ID != "canary-route" || ex[0].Removed != 10 || !ex[0].Enabled {
		t.Fatalf("%+v", ex[0])
	}
	if math.Abs(ex[0].ErrorRateWithoutRule-0.1) > 1e-12 {
		t.Fatalf("without=%v", ex[0].ErrorRateWithoutRule)
	}
	if ex[1].Removed != 0 || math.Abs(ex[1].ErrorRateWithoutRule-0) > 1e-12 { // uv rate with other rules applied
		t.Fatalf("%+v", ex[1])
	}
	if res.Indicator.UserVisible.ErrorRate != 0 || res.Indicator.RawErrorRate != 0.1 {
		t.Fatalf("%+v", res.Indicator)
	}
}

func TestOverlappingRulesAttributedToFirstMatch(t *testing.T) {
	o := ob(true)
	o.Canary, o.MeshRejected = true, true
	res, _ := domain.ComputeSLI(in([]domain.Observation{o, ob(false)}))
	ex := res.Indicator.Exclusions
	if ex[0].Removed != 1 || ex[1].Removed != 0 {
		t.Fatalf("%+v", ex)
	}
	// without canary rule the mesh rule still removes the row.
	if ex[0].ErrorRateWithoutRule != 0 {
		t.Fatalf("%+v", ex[0])
	}
}

func TestApplyExclusionOverrides(t *testing.T) {
	got, err := domain.ApplyExclusionOverrides(rules(), map[string]bool{"canary-route": false})
	if err != nil || got[0].Enabled || !rules()[0].Enabled {
		t.Fatalf("%v %+v", err, got)
	}
	if _, err := domain.ApplyExclusionOverrides(rules(), map[string]bool{"nope": true}); !errors.Is(err, domain.ErrUnknownExclusion) {
		t.Fatalf("err=%v", err)
	}
}

func TestBurnRateGuards(t *testing.T) {
	if b, err := domain.BurnRate(0.142, 0.999); err != nil || math.Abs(b-142) > 1e-9 {
		t.Fatalf("%v %v", b, err)
	}
	if b, _ := domain.BurnRate(math.NaN(), 0.999); b != 0 {
		t.Fatalf("NaN rate -> %v", b)
	}
	if _, err := domain.BurnRate(0.1, -1); err == nil {
		t.Fatal("want error")
	}
}

func TestBudgetConsumedAppendixC(t *testing.T) {
	obs := make([]domain.Observation, 30000)
	for i := range obs {
		obs[i] = ob(i < 4260)
	}
	res, err := domain.ComputeSLI(in(obs))
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Indicator.BudgetConsumed; math.Abs(got-0.0164) > 0.0001 {
		t.Fatalf("budget consumed %v, want ~1.64%%", got)
	}
}

func BenchmarkSLISynthetic(b *testing.B) {
	obs := make([]domain.Observation, 30000)
	for i := range obs {
		obs[i] = ob(i%7 == 0)
	}
	si := in(obs)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := domain.ComputeSLI(si); err != nil {
			b.Fatal(err)
		}
	}
}
