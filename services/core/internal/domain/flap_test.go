package domain

import "testing"

func series(rates ...float64) []RatePoint {
	out := make([]RatePoint, len(rates))
	for i, r := range rates {
		if r < 0 { // scrape gap
			out[i] = RatePoint{StartSec: i * 10}
			continue
		}
		out[i] = RatePoint{StartSec: i * 10, Requests: 1000, Errors: int(r * 1000)}
	}
	return out
}

func TestDetectFlapFromSeries(t *testing.T) {
	f := DetectFlap(FlapInput{SelfHeal: true, Controller: "argocd", Series: series(.14, .14, .007, .007, .14, .007, .007, .007, .14, .14)})
	if f == nil || f.LowSource != FlapFromSeries || f.Cycles != 3 {
		t.Fatalf("%+v", f)
	}
	if f.Low > 0.01 || f.High < 0.13 || len(f.RevertIntervals) != 2 || f.RevertIntervals[0] != 40 || f.RevertIntervals[1] != 40 {
		t.Fatalf("%+v", f)
	}
	if f.BackoffGrowing {
		t.Fatal("equal intervals must not be growing")
	}
}

func TestDetectFlapGrowingBackoffFromSeries(t *testing.T) {
	// high phases start at 0, 20, 60: gaps 20 then 40
	f := DetectFlap(FlapInput{SelfHeal: true, Series: series(.14, .007, .14, .007, .007, .007, .14, .007)})
	if f == nil || !f.BackoffGrowing || len(f.RevertIntervals) != 2 {
		t.Fatalf("%+v", f)
	}
}

func TestDetectFlapControllerSchedule(t *testing.T) {
	low := 0.007
	flat := series(.14, .14, .14, .14)
	f := DetectFlap(FlapInput{SelfHeal: true, Series: flat, BackoffSec: []float64{2, 6, 18}, DeclaredLow: &low})
	if f == nil || !f.BackoffGrowing || f.Low != 0.007 || f.LowSource != FlapFromFixture || f.Cycles != 3 {
		t.Fatalf("%+v", f)
	}
	f = DetectFlap(FlapInput{SelfHeal: true, Series: flat, BackoffSec: []float64{5, 5, 5}})
	if f == nil || f.BackoffGrowing || f.LowSource != FlapLowUnknown {
		t.Fatalf("%+v", f)
	}
}

func TestDetectFlapNone(t *testing.T) {
	cases := map[string]FlapInput{
		"single step":        {SelfHeal: true, Series: series(.007, .007, .007, .14, .14, .14)},
		"flat":               {SelfHeal: true, Series: series(.05, .05, .05, .05)},
		"zero traffic":       {SelfHeal: true, Series: series(-1, -1, -1), BackoffSec: []float64{2, 6}},
		"no controller":      {Series: series(.14, .007, .14, .007, .14), BackoffSec: []float64{2, 6}},
		"single interval":    {SelfHeal: true, Series: series(.14, .14, .14), BackoffSec: []float64{2}},
		"noise below spread": {SelfHeal: true, Series: series(.010, .015, .010, .015, .010)},
		"empty":              {SelfHeal: true},
	}
	for n, in := range cases {
		if f := DetectFlap(in); f != nil {
			t.Errorf("%s: unexpected flap %+v", n, f)
		}
	}
}

func TestDetectFlapScrapeGaps(t *testing.T) {
	f := DetectFlap(FlapInput{SelfHeal: true, Series: series(.14, -1, .007, -1, .14, .007, -1, .14)})
	if f == nil || f.Cycles != 3 || f.Low > 0.01 {
		t.Fatalf("%+v", f)
	}
}

func TestStrictlyIncreasing(t *testing.T) {
	if StrictlyIncreasing(nil) || StrictlyIncreasing([]float64{1}) || StrictlyIncreasing([]float64{1, 1}) || StrictlyIncreasing([]float64{3, 2}) || !StrictlyIncreasing([]float64{1, 2, 9}) {
		t.Fatal("StrictlyIncreasing")
	}
}

func TestBucketSeries(t *testing.T) {
	obs := []Observation{{OffsetSec: 0, Error: true}, {OffsetSec: 9}, {OffsetSec: 25, Error: true}, {OffsetSec: 99}}
	p := BucketSeries(obs, 10, 30)
	if len(p) != 3 || p[0].Requests != 2 || p[0].Errors != 1 || p[1].Requests != 0 || p[2].Errors != 1 {
		t.Fatalf("%+v", p)
	}
	if BucketSeries(obs, 0, 30) != nil {
		t.Fatal("bad bucket")
	}
}
