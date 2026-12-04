package domain

import (
	"fmt"
	"math"
	"strings"
)

// Flap describes an error rate that alternates between a low and a high level because two
// writers contend for one object: a self-healing GitOps controller reverts an out-of-band fix
// and the operator re-applies it. It is derived from data, never from a scenario id.
type Flap struct {
	Low             float64   `json:"low"`  // error rate while the out-of-band fix is live
	High            float64   `json:"high"` // error rate while Git's value is live
	LowSource       string    `json:"low_source"`
	Cycles          int       `json:"cycles"`
	RevertIntervals []float64 `json:"revert_intervals_s"`
	IntervalSource  string    `json:"interval_source"`
	BackoffGrowing  bool      `json:"backoff_growing"`
	Controller      string    `json:"controller,omitempty"`
	Contenders      []string  `json:"contenders,omitempty"`
	Note            string    `json:"note"`
}

// Flap level and interval sources.
const (
	FlapFromSeries     = "series"
	FlapFromController = "controller_declared"
	FlapFromFixture    = "fixture_declared"
	FlapLowUnknown     = "unknown"
)

// RatePoint is one time bucket of the user-visible error series.
type RatePoint struct {
	StartSec int
	Requests int
	Errors   int
}

// FlapInput is everything flap detection may use.
type FlapInput struct {
	Series      []RatePoint // fixed-width buckets; Requests == 0 marks a scrape gap or no traffic
	BucketSec   int
	SelfHeal    bool // a self-healing controller owns the changed object
	Controller  string
	BackoffSec  []float64 // controller's declared self-heal backoff schedule
	DeclaredLow *float64  // low level stated by the evidence when the series is flat
	Contenders  []string  // actors writing the same object (controller and out-of-band)
}

// BucketSeries groups observations into fixed-width buckets covering [0, windowSec).
func BucketSeries(obs []Observation, bucketSec, windowSec int) []RatePoint {
	if bucketSec <= 0 || windowSec <= 0 {
		return nil
	}
	n := (windowSec + bucketSec - 1) / bucketSec
	pts := make([]RatePoint, n)
	for i := range pts {
		pts[i].StartSec = i * bucketSec
	}
	for _, o := range obs {
		i := int(o.OffsetSec) / bucketSec
		if o.OffsetSec < 0 || i >= n {
			continue
		}
		pts[i].Requests++
		if o.Error {
			pts[i].Errors++
		}
	}
	return pts
}

const (
	flapMinSpread = 0.02 // phases closer than 2 percentage points are noise
	flapMinRatio  = 3.0  // and the high phase must be well above the low one
)

// seriesPhases classifies buckets with traffic into low/high phases around the midpoint of the
// observed extremes. It returns the high-phase start offsets, the phase transition count and
// the mean low and high levels, or ok=false when the series is not bimodal.
func seriesPhases(pts []RatePoint) (starts []int, transitions int, low, high float64, ok bool) {
	var rates []float64
	var idx []int
	for i, p := range pts {
		if p.Requests > 0 { // gaps and zero traffic carry no rate
			rates = append(rates, float64(p.Errors)/float64(p.Requests))
			idx = append(idx, i)
		}
	}
	if len(rates) < 3 {
		return nil, 0, 0, 0, false
	}
	lo, hi := rates[0], rates[0]
	for _, r := range rates {
		lo, hi = math.Min(lo, r), math.Max(hi, r)
	}
	if hi-lo < flapMinSpread || hi < flapMinRatio*lo {
		return nil, 0, 0, 0, false
	}
	mid := (lo + hi) / 2
	var ls, hs float64
	var ln, hn int
	prev := -1
	for k, r := range rates {
		isHigh := 0
		if r > mid {
			isHigh = 1
			hs += r
			hn++
		} else {
			ls += r
			ln++
		}
		if isHigh == 1 && prev != 1 {
			starts = append(starts, pts[idx[k]].StartSec)
		}
		if prev != -1 && prev != isHigh {
			transitions++
		}
		prev = isHigh
	}
	return starts, transitions, ls / float64(ln), hs / float64(hn), transitions >= 2
}

// StrictlyIncreasing reports whether v has at least two values and each exceeds the previous.
func StrictlyIncreasing(v []float64) bool {
	if len(v) < 2 {
		return false
	}
	for i := 1; i < len(v); i++ {
		if v[i] <= v[i-1] {
			return false
		}
	}
	return true
}

// DetectFlap returns nil when the evidence shows no flap: a single step change, a flat series,
// no traffic, or too little data. A flap needs either alternating phases in the series, or a
// self-healing controller with a backoff schedule over a series that stays elevated.
func DetectFlap(in FlapInput) *Flap {
	var reqs, errs int
	for _, p := range in.Series {
		reqs += p.Requests
		errs += p.Errors
	}
	if reqs == 0 {
		return nil
	}
	starts, _, low, high, bimodal := seriesPhases(in.Series)
	f := &Flap{Controller: in.Controller, Contenders: in.Contenders}
	switch {
	case bimodal && in.SelfHeal:
		f.Low, f.High, f.LowSource, f.IntervalSource = low, high, FlapFromSeries, FlapFromSeries
		f.Cycles = len(starts)
		for i := 1; i < len(starts); i++ {
			f.RevertIntervals = append(f.RevertIntervals, float64(starts[i]-starts[i-1]))
		}
		if len(f.RevertIntervals) == 0 && len(in.BackoffSec) > 0 { // one cycle visible: use the schedule
			f.RevertIntervals, f.IntervalSource = append([]float64(nil), in.BackoffSec...), FlapFromController
		}
	case in.SelfHeal && len(in.BackoffSec) >= 2 && errs > 0:
		f.High, f.LowSource, f.IntervalSource = float64(errs)/float64(reqs), FlapLowUnknown, FlapFromController
		if in.DeclaredLow != nil && *in.DeclaredLow < f.High {
			f.Low, f.LowSource = *in.DeclaredLow, FlapFromFixture
		}
		f.RevertIntervals = append([]float64(nil), in.BackoffSec...)
		f.Cycles = len(f.RevertIntervals)
	default:
		return nil
	}
	if f.RevertIntervals == nil {
		f.RevertIntervals = []float64{}
	}
	f.BackoffGrowing = StrictlyIncreasing(f.RevertIntervals)
	f.Note = f.describe()
	return f
}

func (f *Flap) describe() string {
	who := "the self-healing controller"
	if f.Controller != "" {
		who = "GitOps controller " + f.Controller
	}
	s := fmt.Sprintf("Error rate flaps between %.1f%% and %.1f%% over %d cycles: %s reverts the out-of-band fix to the value Git holds.", f.Low*100, f.High*100, f.Cycles, who)
	if f.LowSource == FlapLowUnknown {
		s = fmt.Sprintf("Error rate is held near %.1f%% by %s reverting the out-of-band fix over %d cycles; the low level is not measured.", f.High*100, who, f.Cycles)
	}
	if len(f.RevertIntervals) > 0 {
		if f.BackoffGrowing {
			s += fmt.Sprintf(" Revert intervals %v s grow (self-heal backoff).", f.RevertIntervals)
		} else {
			s += fmt.Sprintf(" Revert intervals %v s do not grow monotonically.", f.RevertIntervals)
		}
	}
	return s
}

// ContentionEvidence cites both writers of the contended object.
func ContentionEvidence(id string, f *Flap, object string) Evidence {
	return Evidence{ID: id, Kind: "analysis", Ref: object, Label: LabelMeasured,
		Summary: fmt.Sprintf("two controllers contend for %s: %s. %s", object, strings.Join(f.Contenders, " vs "), f.Note)}
}
