package domain

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

// CounterSeries is one cumulative 1-minute series (gauges are skipped). A nil
// value is a scrape gap; values are never interpolated.
type CounterSeries struct {
	Name   string
	Labels map[string]string
	Values []*float64
	Gauge  bool
}

// CounterSLOConfig carries every tunable of the counter evaluator (from config).
type CounterSLOConfig struct {
	Service      string
	Objective    float64
	Step         time.Duration
	Start        time.Time
	Tiers        []LadderTier
	Method       string  // occurrences | timeslices
	MinCoverage  float64 // fraction of a window that must have data
	MinEvents    int64   // low-traffic guard, per window
	RequestsName string
	MerchantName string
	MerchantKey  string
	MerchantErr  string
	LatencyName  string
	// MerchantEnabled / LatencyEnabled switch the extra SLIs on.
	MerchantEnabled    bool
	LatencyEnabled     bool
	LatencyThresholdMs float64
	LatencyObjective   float64
	LatencyTiers       []LadderTier
}

type TierEval struct {
	Tier        int      `json:"tier"`
	Action      string   `json:"action"`
	Factor      float64  `json:"factor"`
	Long        string   `json:"long"`
	Short       string   `json:"short"`
	LongBurn    *float64 `json:"long_burn"`
	ShortBurn   *float64 `json:"short_burn"`
	LongEvents  int64    `json:"long_events"`
	ShortEvents int64    `json:"short_events"`
	// State: firing | ok | no_data | insufficient_data | insufficient_traffic
	State  string `json:"state"`
	Firing bool   `json:"firing"`
}

type SLIEval struct {
	Name      string     `json:"name"`
	Kind      string     `json:"kind"` // availability | latency | merchant | route
	Key       string     `json:"key,omitempty"`
	Objective float64    `json:"objective"`
	Events    int64      `json:"events"`
	Errors    int64      `json:"errors"`
	Tiers     []TierEval `json:"tiers"`
}

type SLOAlert struct {
	Kind    string `json:"kind"` // burn | latency | merchant | no_data | insufficient_traffic
	SLI     string `json:"sli"`
	Key     string `json:"key,omitempty"`
	Tier    int    `json:"tier,omitempty"`
	Action  string `json:"action"`
	Message string `json:"message"`
}

type SLOGap struct {
	SLI    string    `json:"sli"`
	Start  time.Time `json:"start"`
	End    time.Time `json:"end"`
	Points int       `json:"points"`
}

type CounterReset struct {
	Series string    `json:"series"`
	At     time.Time `json:"at"`
	Before float64   `json:"before"`
	After  float64   `json:"after"`
}

type SLOEval struct {
	Method    string         `json:"budgeting_method"`
	Objective float64        `json:"objective"`
	Points    int            `json:"points"`
	Start     time.Time      `json:"start"`
	End       time.Time      `json:"end"`
	SLIs      []SLIEval      `json:"slis"`
	Alerts    []SLOAlert     `json:"alerts"`
	Gaps      []SLOGap       `json:"gaps"`
	Resets    []CounterReset `json:"resets"`
	// EvidenceGaps lists signals that are missing for the window (traces, logs,
	// changes, scrape gaps), so an "insufficient evidence" answer can say why.
	EvidenceGaps []string `json:"evidence_gaps,omitempty"`
}

// Firing returns the alerts of the given kind.
func (e SLOEval) Firing(kind string) []SLOAlert {
	var out []SLOAlert
	for _, a := range e.Alerts {
		if a.Kind == kind {
			out = append(out, a)
		}
	}
	return out
}

type sliAcc struct {
	name, kind, key string
	obj             float64
	tiers           []LadderTier
	tot, bad        []float64
	seen            []int // series contributing a value at point i
	n               int
}

func newAcc(n int, name, kind, key string, obj float64, tiers []LadderTier) *sliAcc {
	return &sliAcc{name: name, kind: kind, key: key, obj: obj, tiers: tiers,
		tot: make([]float64, n), bad: make([]float64, n), seen: make([]int, n), n: n}
}

func seriesID(c CounterSeries) string {
	keys := make([]string, 0, len(c.Labels))
	for k := range c.Labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(c.Name)
	b.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(k + "=" + c.Labels[k])
	}
	b.WriteByte('}')
	return b.String()
}

// seriesDeltas turns a cumulative series into per-point increments. A drop is a
// counter reset: the new value is the increment since the restart. Points after
// a gap carry the whole delta; nothing is interpolated. seen[i] marks points
// with a delta.
func seriesDeltas(c CounterSeries, step time.Duration, start time.Time, resets *[]CounterReset) (d []float64, seen []bool) {
	d = make([]float64, len(c.Values))
	seen = make([]bool, len(c.Values))
	var prev *float64
	for i, v := range c.Values {
		if v == nil || math.IsNaN(*v) {
			continue
		}
		if prev != nil {
			if *v >= *prev {
				d[i] = *v - *prev
			} else {
				d[i] = *v
				*resets = append(*resets, CounterReset{Series: seriesID(c), At: start.Add(time.Duration(i) * step), Before: *prev, After: *v})
			}
			seen[i] = true
		}
		prev = v
	}
	return d, seen
}

func (a *sliAcc) add(d []float64, seen []bool, bad bool) {
	for i := 0; i < a.n && i < len(d); i++ {
		if !seen[i] {
			continue
		}
		a.seen[i]++
		if bad {
			a.bad[i] += d[i]
		}
	}
}

func parseLe(s string) (float64, bool) {
	if s == "+Inf" {
		return math.Inf(1), true
	}
	f, err := strconv.ParseFloat(s, 64)
	return f, err == nil
}

// WithDefaults returns the config with every unset field filled in.
func (c CounterSLOConfig) WithDefaults() CounterSLOConfig { c.defaults(); return c }

func (c *CounterSLOConfig) defaults() {
	if c.Step <= 0 {
		c.Step = time.Minute
	}
	if c.Method == "" {
		c.Method = "occurrences"
	}
	if c.RequestsName == "" {
		c.RequestsName = "istio_requests_total"
	}
	if c.MerchantName == "" {
		c.MerchantName = "payments_requests_total"
	}
	if c.MerchantKey == "" {
		c.MerchantKey = "merchant"
	}
	if c.MerchantErr == "" {
		c.MerchantErr = "error"
	}
	if c.LatencyName == "" {
		c.LatencyName = "istio_request_duration_milliseconds_bucket"
	}
	if len(c.LatencyTiers) == 0 {
		c.LatencyTiers = c.Tiers
	}
	if c.LatencyObjective <= 0 || c.LatencyObjective >= 1 {
		c.LatencyObjective = c.Objective
	}
}

// EvaluateCounters evaluates availability, per-route, per-merchant and latency
// SLIs over cumulative counters in one pass per series plus O(1) window sums.
// The evaluation instant is the last point.
func EvaluateCounters(cfg CounterSLOConfig, series []CounterSeries) (SLOEval, error) {
	cfg.defaults()
	if !(cfg.Objective > 0 && cfg.Objective < 1) {
		return SLOEval{}, ErrInvalidObjective
	}
	if cfg.Method != "occurrences" && cfg.Method != "timeslices" {
		return SLOEval{}, fmt.Errorf("budgeting_method %q: want occurrences or timeslices", cfg.Method)
	}
	n := 0
	for _, s := range series {
		if !s.Gauge && len(s.Values) > n {
			n = len(s.Values)
		}
	}
	ev := SLOEval{Method: cfg.Method, Objective: cfg.Objective, Points: n, Start: cfg.Start,
		SLIs: []SLIEval{}, Alerts: []SLOAlert{}, Gaps: []SLOGap{}, Resets: []CounterReset{}}
	if n > 0 {
		ev.End = cfg.Start.Add(time.Duration(n-1) * cfg.Step)
	}
	if n == 0 {
		ev.Alerts = append(ev.Alerts, SLOAlert{Kind: "no_data", SLI: cfg.Service + " availability", Action: "notify", Message: "no counter series supplied; nothing to evaluate"})
		return ev, nil
	}
	avail := newAcc(n, cfg.Service+" availability", "availability", "", cfg.Objective, cfg.Tiers)
	routes := map[string]*sliAcc{}
	merch := map[string]*sliAcc{}
	lat := map[string]*sliAcc{}
	// latency: choose the largest finite bucket <= threshold.
	bestLe := math.Inf(-1)
	if cfg.LatencyEnabled {
		for _, s := range series {
			if s.Name == cfg.LatencyName {
				if le, ok := parseLe(s.Labels["le"]); ok && !math.IsInf(le, 1) && le <= cfg.LatencyThresholdMs && le > bestLe {
					bestLe = le
				}
			}
		}
	}
	get := func(m map[string]*sliAcc, key, name, kind string, obj float64, tiers []LadderTier) *sliAcc {
		a, ok := m[key]
		if !ok {
			a = newAcc(n, name, kind, key, obj, tiers)
			m[key] = a
		}
		return a
	}
	for _, s := range series {
		if s.Gauge {
			continue
		}
		d, seen := seriesDeltas(s, cfg.Step, cfg.Start, &ev.Resets)
		addTot := func(a *sliAcc, bad bool) {
			a.add(d, seen, bad)
			for i := 0; i < n && i < len(d); i++ {
				if seen[i] {
					a.tot[i] += d[i]
				}
			}
		}
		switch {
		case s.Name == cfg.RequestsName && s.Labels["destination_service"] == cfg.Service && s.Labels["reporter"] == "destination":
			bad := strings.HasPrefix(s.Labels["response_code"], "5")
			if r := s.Labels["route"]; r != "" {
				addTot(get(routes, r, cfg.Service+" route "+r, "route", cfg.Objective, cfg.Tiers), bad)
			} else if s.Labels["pod"] == "" {
				addTot(avail, bad)
			}
		case cfg.MerchantEnabled && s.Name == cfg.MerchantName && s.Labels[cfg.MerchantKey] != "":
			m := s.Labels[cfg.MerchantKey]
			addTot(get(merch, m, cfg.Service+" merchant "+m, "merchant", cfg.Objective, cfg.Tiers), s.Labels["outcome"] == cfg.MerchantErr)
		case cfg.LatencyEnabled && s.Name == cfg.LatencyName:
			le, ok := parseLe(s.Labels["le"])
			if !ok {
				continue
			}
			r := s.Labels["route"]
			a := get(lat, r, cfg.Service+" latency "+r, "latency", cfg.LatencyObjective, cfg.LatencyTiers)
			switch {
			case math.IsInf(le, 1): // total; slow = total - good, resolved below
				for i := 0; i < n && i < len(d); i++ {
					if seen[i] {
						a.tot[i] += d[i]
						a.seen[i]++
					}
				}
			case le == bestLe: // good: stash in bad then invert
				for i := 0; i < n && i < len(d); i++ {
					if seen[i] {
						a.bad[i] += d[i]
					}
				}
			}
		}
	}
	for _, a := range lat { // bad = total - good
		for i := range a.bad {
			a.bad[i] = math.Max(a.tot[i]-a.bad[i], 0)
		}
	}
	all := []*sliAcc{avail}
	all = append(all, sorted(routes)...)
	all = append(all, sorted(merch)...)
	all = append(all, sorted(lat)...)
	for _, a := range all {
		ev.SLIs = append(ev.SLIs, evalAcc(a, cfg))
	}
	// gaps: only the edge availability SLI defines "no data" for the incident.
	ev.Gaps = gapRuns(avail, cfg)
	for _, g := range ev.Gaps {
		ev.Alerts = append(ev.Alerts, SLOAlert{Kind: "no_data", SLI: avail.name, Action: "notify",
			Message: fmt.Sprintf("no data for %d points from %s to %s; windows over the gap are marked and never interpolated", g.Points, g.Start.Format(time.RFC3339), g.End.Format(time.RFC3339))})
	}
	for _, se := range ev.SLIs {
		insuff := false
		for _, t := range se.Tiers {
			switch {
			case t.Firing:
				kind := "burn"
				if se.Kind == "latency" || se.Kind == "merchant" {
					kind = se.Kind
				}
				ev.Alerts = append(ev.Alerts, SLOAlert{Kind: kind, SLI: se.Name, Key: se.Key, Tier: t.Tier, Action: t.Action,
					Message: fmt.Sprintf("tier %d: burn %.1fx (long %s) and %.1fx (short %s) both >= %.1fx", t.Tier, deref(t.LongBurn), t.Long, deref(t.ShortBurn), t.Short, t.Factor)})
			case t.State == "insufficient_traffic":
				insuff = true
			}
		}
		if insuff {
			ev.Alerts = append(ev.Alerts, SLOAlert{Kind: "insufficient_traffic", SLI: se.Name, Key: se.Key, Action: "none",
				Message: fmt.Sprintf("fewer than %d events in at least one window; no page raised", cfg.MinEvents)})
		}
	}
	return ev, nil
}

func deref(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}

func sorted(m map[string]*sliAcc) []*sliAcc {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]*sliAcc, 0, len(keys))
	for _, k := range keys {
		out = append(out, m[k])
	}
	return out
}

func gapRuns(a *sliAcc, cfg CounterSLOConfig) []SLOGap {
	out := []SLOGap{}
	for i := 1; i < a.n; i++ {
		if a.seen[i] > 0 {
			continue
		}
		j := i
		for j+1 < a.n && a.seen[j+1] == 0 {
			j++
		}
		out = append(out, SLOGap{SLI: a.name, Start: cfg.Start.Add(time.Duration(i) * cfg.Step), End: cfg.Start.Add(time.Duration(j) * cfg.Step), Points: j - i + 1})
		i = j
	}
	return out
}

type winSum struct {
	events, bad     float64
	covered, slices int
	badSlices       int
	points          int
}

func evalAcc(a *sliAcc, cfg CounterSLOConfig) SLIEval {
	budget := 1 - a.obj
	n := a.n
	// prefix sums so each window is O(1).
	pt, pb, pc, pv, pbs := make([]float64, n+1), make([]float64, n+1), make([]int, n+1), make([]int, n+1), make([]int, n+1)
	for i := 0; i < n; i++ {
		pt[i+1], pb[i+1] = pt[i]+a.tot[i], pb[i]+a.bad[i]
		pc[i+1], pv[i+1], pbs[i+1] = pc[i], pv[i], pbs[i]
		if a.seen[i] > 0 {
			pc[i+1]++
			if a.tot[i] > 0 {
				pv[i+1]++
				if a.bad[i]/a.tot[i] > budget {
					pbs[i+1]++
				}
			}
		}
	}
	win := func(d time.Duration) (winSum, bool) {
		w := int(math.Ceil(float64(d) / float64(cfg.Step)))
		if w < 1 {
			w = 1
		}
		if w > n {
			return winSum{points: w}, false
		}
		return winSum{events: pt[n] - pt[n-w], bad: pb[n] - pb[n-w], covered: pc[n] - pc[n-w], slices: pv[n] - pv[n-w], badSlices: pbs[n] - pbs[n-w], points: w}, true
	}
	burn := func(w winSum) *float64 {
		var ratio float64
		if cfg.Method == "timeslices" {
			ratio = safeDiv(float64(w.badSlices), float64(w.slices))
		} else {
			ratio = safeDiv(w.bad, w.events)
		}
		b, err := BurnRate(ratio, a.obj)
		if err != nil {
			return nil
		}
		return &b
	}
	se := SLIEval{Name: a.name, Kind: a.kind, Key: a.key, Objective: a.obj, Events: int64(pt[n]), Errors: int64(pb[n]), Tiers: []TierEval{}}
	for _, t := range a.tiers {
		lw, lok := win(t.Long)
		sw, sok := win(t.Short)
		te := TierEval{Tier: t.Tier, Action: t.Action, Factor: t.Factor, Long: FormatDuration(t.Long), Short: FormatDuration(t.Short),
			LongEvents: int64(lw.events), ShortEvents: int64(sw.events)}
		cov := func(w winSum) bool { return float64(w.covered) >= cfg.MinCoverage*float64(w.points) }
		switch {
		case !lok || !sok:
			te.State = "insufficient_data"
		case !cov(lw) || !cov(sw):
			te.State = "no_data"
		case lw.events == 0 || sw.events == 0 || int64(lw.events) < cfg.MinEvents || int64(sw.events) < cfg.MinEvents:
			te.State = "insufficient_traffic"
		default:
			te.LongBurn, te.ShortBurn = burn(lw), burn(sw)
			te.Firing = te.LongBurn != nil && te.ShortBurn != nil && *te.LongBurn >= t.Factor && *te.ShortBurn >= t.Factor
			te.State = "ok"
			if te.Firing {
				te.State = "firing"
			}
		}
		se.Tiers = append(se.Tiers, te)
	}
	return se
}
