package sim

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// PostAction derives the telemetry the system shows after the actions applied so far.
//
//   - Cause present (attributed field not at its previous value): the symptom persists; the series
//     replays the fixture as observed.
//   - Cause removed by the platform: the pre-change error profile returns (counters: the fixture
//     segment before the change; observations: the fixture traffic with the fault errors replaced by
//     the configured baseline).
//   - Cause already removed in the fixture itself (the revert did not clear it, a metastable state):
//     the observed tail persists until a load-shedding mitigation is applied to the target.
//
// Nothing is keyed on scenario, object or record ids.
func (s *Sim) PostAction(ctx context.Context, q ports.PostActionQuery) (ports.PostAction, error) {
	if err := ctx.Err(); err != nil {
		return ports.PostAction{}, err
	}
	sc, err := s.src.Scenario(ctx, q.Scenario)
	if err != nil {
		return ports.PostAction{}, err
	}
	s.mu.Lock()
	c := s.cluster(ctx, sc)
	obj := q.ObjectKind + "/" + q.ObjectName
	cur, hasCur := c.cfg[obj][q.Field]
	base := c.base[obj][q.Field]
	shed := c.mitigations[obj][domain.ActShedLoad]
	s.mu.Unlock()

	removed := hasCur && q.PreviousValue != "" && cur == q.PreviousValue
	removedByFixture := removed && base == q.PreviousValue
	healthy := removed && (!removedByFixture || shed)
	pa := ports.PostAction{CauseRemoved: removed}
	switch {
	case !removed:
		pa.Evidence = fmt.Sprintf("%s %s is %q, not the prior value %q: the attributed change is still in effect", obj, q.Field, cur, q.PreviousValue)
	case removedByFixture && !shed:
		pa.Evidence = fmt.Sprintf("%s %s is back at %q (reverted before this window); no load-shedding applied", obj, q.Field, cur)
	case removedByFixture:
		pa.Evidence = fmt.Sprintf("%s %s is back at %q; load shedding applied to the target", obj, q.Field, cur)
	default:
		pa.Evidence = fmt.Sprintf("%s %s restored to prior value %q", obj, q.Field, cur)
	}
	win := q.Window
	if win <= 0 {
		return pa, fmt.Errorf("sim: verification window must be > 0")
	}
	if len(sc.Counters) > 0 {
		step := sc.Step
		if step <= 0 {
			step = time.Minute
		}
		pa.Step, pa.Start, pa.End = step, sc.WindowEnd, sc.WindowEnd.Add(win)
		pa.Counters = counterSegment(sc, step, win, q.ChangedAt, healthy)
		return pa, nil
	}
	pa.Start, pa.End = sc.WindowEnd, sc.WindowEnd.Add(win)
	pa.Observations = tileObservations(sc, win, healthy, q.BaselineErrorRate)
	return pa, nil
}

// counterSegment cuts a window-long segment out of the fixture's cumulative series and rebases
// it to start at zero: the tail as observed, or (healthy) the stretch just before the change.
func counterSegment(sc *ports.Scenario, step, win time.Duration, changedAt time.Time, healthy bool) []domain.CounterSeries {
	npts := int(math.Ceil(float64(win)/float64(step))) + 1
	n := 0
	for _, c := range sc.Counters {
		if !c.Gauge && len(c.Values) > n {
			n = len(c.Values)
		}
	}
	end := n
	if healthy {
		end = int(changedAt.Sub(sc.WindowStart) / step)
		if end > n || end <= 1 {
			end = n // no pre-change data: nothing better to replay
		}
	}
	start := end - npts
	if start < 0 {
		start = 0
	}
	out := make([]domain.CounterSeries, 0, len(sc.Counters))
	for _, c := range sc.Counters {
		if c.Gauge || start >= len(c.Values) {
			continue
		}
		hi := end
		if hi > len(c.Values) {
			hi = len(c.Values)
		}
		seg := make([]*float64, 0, hi-start)
		var base *float64
		for _, v := range c.Values[start:hi] {
			if v == nil {
				seg = append(seg, nil)
				continue
			}
			if base == nil {
				b := *v
				base = &b
			}
			r := *v - *base
			if r < 0 { // counter reset inside the segment
				r = *v
			}
			seg = append(seg, &r)
		}
		out = append(out, domain.CounterSeries{Name: c.Name, Labels: c.Labels, Values: seg})
	}
	return out
}

// tileObservations repeats the fixture's traffic until it covers win. Healthy: retried attempts
// disappear and errors fall to the baseline rate (deterministic low-discrepancy assignment).
func tileObservations(sc *ports.Scenario, win time.Duration, healthy bool, baseline float64) []domain.Observation {
	span := int32(sc.WindowEnd.Sub(sc.WindowStart) / time.Second)
	if span <= 0 || len(sc.Observations) == 0 {
		return nil
	}
	winSec := int32(win / time.Second)
	var out []domain.Observation
	i := 0
	for off := int32(0); off < winSec; off += span {
		for _, o := range sc.Observations {
			if o.OffsetSec < 0 || o.OffsetSec >= span || off+o.OffsetSec >= winSec {
				continue
			}
			if healthy {
				if o.Attempt > 1 {
					continue
				}
				i++
				o.Error = math.Mod(float64(i)*0.6180339887498949, 1) < baseline
			}
			o.OffsetSec += off
			out = append(out, o)
		}
	}
	return out
}
