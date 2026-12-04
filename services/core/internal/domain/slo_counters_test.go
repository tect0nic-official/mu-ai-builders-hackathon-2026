package domain

import (
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func vals(n int, f func(i int) *float64) []*float64 {
	out := make([]*float64, n)
	for i := range out {
		out[i] = f(i)
	}
	return out
}

func fp(v float64) *float64 { return &v }

func testCfg() CounterSLOConfig {
	return CounterSLOConfig{Service: "svc", Objective: 0.999, Start: t0, MinEvents: 10, MinCoverage: 0.95,
		Tiers: []LadderTier{
			{Tier: 1, Long: time.Hour, Short: 5 * time.Minute, Factor: 14.4, Action: "page"},
			{Tier: 2, Long: 6 * time.Hour, Short: 30 * time.Minute, Factor: 6, Action: "page"},
			{Tier: 3, Long: 24 * time.Hour, Short: 2 * time.Hour, Factor: 3, Action: "page"},
			{Tier: 4, Long: 72 * time.Hour, Short: 6 * time.Hour, Factor: 1, Action: "page"},
		}}
}

func reqSeries(code string, n int, f func(i int) *float64) CounterSeries {
	return CounterSeries{Name: "istio_requests_total", Labels: map[string]string{"reporter": "destination", "destination_service": "svc", "response_code": code}, Values: vals(n, f)}
}

// steady: 100 req/min, error rate errPct for points >= from.
func steady(n, from int, errPct float64) []CounterSeries {
	ok := reqSeries("200", n, func(i int) *float64 { return fp(float64(i) * 100 * (1 - 0)) })
	bad := reqSeries("500", n, func(i int) *float64 {
		if i < from {
			return fp(0)
		}
		return fp(float64(i-from) * 100 * errPct)
	})
	// success counter excludes the failing share
	ok.Values = vals(n, func(i int) *float64 {
		c := float64(i) * 100
		if i > from {
			c -= float64(i-from) * 100 * errPct
		}
		return fp(c)
	})
	return []CounterSeries{ok, bad}
}

func TestAllFourTiersFire(t *testing.T) {
	n := 4320
	ev, err := EvaluateCounters(testCfg(), steady(n, 0, 0.5)) // 50% errors the whole window
	if err != nil {
		t.Fatal(err)
	}
	for _, tr := range ev.SLIs[0].Tiers {
		if !tr.Firing {
			t.Errorf("tier %d not firing: %+v", tr.Tier, tr)
		}
	}
	if len(ev.Firing("burn")) != 4 {
		t.Fatalf("alerts %+v", ev.Alerts)
	}
}

func TestBothWindowsMustExceed(t *testing.T) {
	n := 4320
	// errors only in the last 3 minutes: short 5m burns, long 1h does not reach factor.
	ev, _ := EvaluateCounters(testCfg(), steady(n, n-4, 0.1))
	if ev.SLIs[0].Tiers[0].Firing {
		t.Fatalf("tier1 must not fire on short spike only: %+v", ev.SLIs[0].Tiers[0])
	}
	// old errors: long burns, short is clean.
	s := steady(n, 0, 1)
	s[0].Values = vals(n, func(i int) *float64 { return fp(float64(minInt(i, n-20)) * 100) })
	s[1].Values = vals(n, func(i int) *float64 { return fp(float64(minInt(i, n-20)) * 100) })
	ev, _ = EvaluateCounters(testCfg(), s)
	if ev.SLIs[0].Tiers[0].Firing {
		t.Fatalf("tier1 must not fire when short window is clean: %+v", ev.SLIs[0].Tiers[0])
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func TestCounterResetIsNotNegative(t *testing.T) {
	n := 200
	s := steady(n, 0, 0)
	s[0].Values = vals(n, func(i int) *float64 {
		if i >= 100 {
			return fp(float64(i-100) * 100) // restart at 100
		}
		return fp(float64(i) * 100)
	})
	ev, _ := EvaluateCounters(testCfg(), s)
	if len(ev.Resets) != 1 || !ev.Resets[0].At.Equal(t0.Add(100*time.Minute)) {
		t.Fatalf("resets %+v", ev.Resets)
	}
	// total = 99 pre-reset + 0 at reset(after=0) + 99 post
	if ev.SLIs[0].Events != 19800 {
		t.Fatalf("events %d", ev.SLIs[0].Events)
	}
}

func TestResetAtWindowBoundary(t *testing.T) {
	n := 120
	s := steady(n, 0, 0)
	// reset exactly at the first point of the 60-point 1h window
	s[0].Values = vals(n, func(i int) *float64 {
		if i >= n-60 {
			return fp(float64(i-(n-60)+5) * 100)
		}
		return fp(float64(i) * 100)
	})
	ev, _ := EvaluateCounters(testCfg(), s)
	if len(ev.Resets) != 1 {
		t.Fatalf("resets %+v", ev.Resets)
	}
	for _, tr := range ev.SLIs[0].Tiers {
		if tr.LongBurn != nil && *tr.LongBurn < 0 {
			t.Fatalf("negative burn %+v", tr)
		}
	}
}

func TestScrapeGapNoDataNoInterpolation(t *testing.T) {
	n := 4320
	s := steady(n, 0, 0)
	for k := range s {
		for i := n - 8; i < n-2; i++ { // gap covers most of the 5m short window
			s[k].Values[i] = nil
		}
	}
	ev, _ := EvaluateCounters(testCfg(), s)
	if len(ev.Gaps) != 1 || ev.Gaps[0].Points != 6 {
		t.Fatalf("gaps %+v", ev.Gaps)
	}
	if len(ev.Firing("no_data")) != 1 {
		t.Fatalf("want one no_data alert: %+v", ev.Alerts)
	}
	if st := ev.SLIs[0].Tiers[0].State; st != "no_data" || ev.SLIs[0].Tiers[0].Firing {
		t.Fatalf("tier1 state %s", st)
	}
}

func TestEmptyAndAllGapsAndSinglePoint(t *testing.T) {
	ev, err := EvaluateCounters(testCfg(), nil)
	if err != nil || len(ev.Firing("no_data")) != 1 || len(ev.SLIs) != 0 {
		t.Fatalf("empty: %v %+v", err, ev)
	}
	allGap := []CounterSeries{reqSeries("200", 100, func(int) *float64 { return nil })}
	ev, _ = EvaluateCounters(testCfg(), allGap)
	if len(ev.Gaps) != 1 || ev.Gaps[0].Points != 99 || ev.SLIs[0].Tiers[0].Firing {
		t.Fatalf("all gaps: %+v", ev)
	}
	one := []CounterSeries{reqSeries("500", 1, func(int) *float64 { return fp(5) })}
	ev, _ = EvaluateCounters(testCfg(), one)
	for _, tr := range ev.SLIs[0].Tiers {
		if tr.Firing || tr.State != "insufficient_data" {
			t.Fatalf("single point: %+v", tr)
		}
	}
	if _, err := EvaluateCounters(CounterSLOConfig{Objective: 1}, nil); err == nil {
		t.Fatal("objective 1 must be rejected")
	}
	c := testCfg()
	c.Method = "weekly"
	if _, err := EvaluateCounters(c, nil); err == nil {
		t.Fatal("bad method must be rejected")
	}
}

func TestObjectiveChangeRecomputes(t *testing.T) {
	n := 4320
	s := steady(n, n-200, 0.02) // 2% errors in the last 200 minutes
	lo := testCfg()
	lo.Objective = 0.999
	hi := testCfg()
	hi.Objective = 0.5
	a, _ := EvaluateCounters(lo, s)
	b, _ := EvaluateCounters(hi, s)
	if !a.SLIs[0].Tiers[0].Firing || b.SLIs[0].Tiers[0].Firing {
		t.Fatalf("objective change must flip tier 1: %+v vs %+v", a.SLIs[0].Tiers[0], b.SLIs[0].Tiers[0])
	}
}

func merchantSeries(n int, okF, errF func(i int) *float64) []CounterSeries {
	return []CounterSeries{
		{Name: "payments_requests_total", Labels: map[string]string{"merchant": "M-1", "outcome": "success"}, Values: vals(n, okF)},
		{Name: "payments_requests_total", Labels: map[string]string{"merchant": "M-1", "outcome": "error"}, Values: vals(n, errF)},
	}
}

func TestMerchantFiresWhileAggregateHealthy(t *testing.T) {
	n := 4320
	s := steady(n, 0, 0)
	s = append(s, merchantSeries(n,
		func(i int) *float64 { return fp(float64(minInt(i, n-120)) * 60) },
		func(i int) *float64 { return fp(float64(maxInt(0, i-(n-120))) * 60) })...)
	c := testCfg()
	c.MerchantEnabled = true
	ev, _ := EvaluateCounters(c, s)
	if len(ev.Firing("burn")) != 0 {
		t.Fatalf("aggregate must be healthy: %+v", ev.Alerts)
	}
	m := ev.Firing("merchant")
	if len(m) == 0 || m[0].Key != "M-1" {
		t.Fatalf("merchant alert missing: %+v", ev.Alerts)
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func TestLowTrafficGuardNoPage(t *testing.T) {
	n := 4320
	s := steady(n, 0, 0)
	s = append(s, merchantSeries(n, // 100% errors but 1 event/min
		func(int) *float64 { return fp(0) }, func(i int) *float64 { return fp(float64(i)) })...)
	c := testCfg()
	c.MerchantEnabled, c.MinEvents = true, 1000
	ev, _ := EvaluateCounters(c, s)
	if len(ev.Firing("merchant")) != 0 {
		t.Fatalf("low traffic must not page: %+v", ev.Alerts)
	}
	if len(ev.Firing("insufficient_traffic")) == 0 {
		t.Fatalf("want insufficient_traffic: %+v", ev.Alerts)
	}
	c.MinEvents = 0 // guard off -> now it pages
	ev, _ = EvaluateCounters(c, s)
	if len(ev.Firing("merchant")) == 0 {
		t.Fatalf("guard off must fire: %+v", ev.Alerts)
	}
}

func latSeries(n int, slowFrom int) []CounterSeries {
	mk := func(le string, f func(i int) float64) CounterSeries {
		return CounterSeries{Name: "istio_request_duration_milliseconds_bucket", Labels: map[string]string{"route": "/r", "le": le}, Values: vals(n, func(i int) *float64 { return fp(f(i)) })}
	}
	return []CounterSeries{
		mk("300", func(i int) float64 {
			if i > slowFrom {
				return float64(slowFrom)*100 + float64(i-slowFrom)*50
			}
			return float64(i) * 100
		}),
		mk("+Inf", func(i int) float64 { return float64(i) * 100 }),
	}
}

func TestLatencyFiresAvailabilityDoesNot(t *testing.T) {
	n := 4320
	s := append(steady(n, 0, 0), latSeries(n, n-120)...)
	c := testCfg()
	c.LatencyEnabled, c.LatencyThresholdMs, c.LatencyObjective = true, 300, 0.98
	c.LatencyTiers = []LadderTier{{Tier: 1, Long: time.Hour, Short: 5 * time.Minute, Factor: 4, Action: "page"}}
	ev, _ := EvaluateCounters(c, s)
	if len(ev.Firing("latency")) != 1 || len(ev.Firing("burn")) != 0 {
		t.Fatalf("alerts %+v", ev.Alerts)
	}
}

func TestTimeslicesMethod(t *testing.T) {
	n := 4320
	// 0.05% errors every minute: occurrences burn 0.5 (ok); every slice ratio < budget.
	s := steady(n, 0, 0.0005)
	c := testCfg()
	c.Method = "timeslices"
	ev, _ := EvaluateCounters(c, s)
	if ev.Method != "timeslices" || ev.SLIs[0].Tiers[0].Firing {
		t.Fatalf("%+v", ev.SLIs[0].Tiers[0])
	}
	// bursty: 2% errors in half the minutes -> slices bad 50% vs occurrences 1% (burn 10)
	s = steady(n, 0, 0)
	s[1].Values = vals(n, func(i int) *float64 { return fp(float64(i/2) * 2) })
	s[0].Values = vals(n, func(i int) *float64 { return fp(float64(i)*100 - float64(i/2)*2) })
	c.Method = "occurrences"
	oc, _ := EvaluateCounters(c, s)
	c.Method = "timeslices"
	ts, _ := EvaluateCounters(c, s)
	if *oc.SLIs[0].Tiers[0].LongBurn == *ts.SLIs[0].Tiers[0].LongBurn {
		t.Fatalf("methods must differ: %v vs %v", *oc.SLIs[0].Tiers[0].LongBurn, *ts.SLIs[0].Tiers[0].LongBurn)
	}
}

func TestExports(t *testing.T) {
	c := testCfg()
	c.MerchantEnabled, c.LatencyEnabled, c.LatencyThresholdMs, c.LatencyObjective = true, true, 300, 0.98
	o := ExportOpenSLO(c)
	for _, w := range []string{"apiVersion: openslo/v1", "budgetingMethod: Occurrences", "target: 0.999", "svc-latency", "svc-merchant"} {
		if !strings.Contains(o, w) {
			t.Errorf("openslo missing %q", w)
		}
	}
	c.Method = "timeslices"
	if !strings.Contains(ExportOpenSLO(c), "timeSliceTarget") {
		t.Error("timeslices export")
	}
	p := ExportPrometheus(c)
	for _, w := range []string{"groups:", "record: slo_svc_availability:error_ratio:1h", "alert: SloSvcAvailabilityBurnTier4", "avg_over_time", "increase("} {
		if !strings.Contains(p, w) {
			t.Errorf("prometheus missing %q", w)
		}
	}
}
