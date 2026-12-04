package domain

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// ObsEvent is one raw observation (alert, error span, error log) before dedup.
type ObsEvent struct {
	ID      string    `json:"id"`
	Source  string    `json:"source"`  // trace | log | metric | alert
	Service string    `json:"service"` // raw label; normalised for the key
	Kind    string    `json:"kind"`    // event kind, e.g. UO, 5xx, pool_overflow
	At      time.Time `json:"at"`
}

// Symptom is a deduplicated observation group linked to the incident.
type Symptom struct {
	Service string   `json:"service"`
	Kind    string   `json:"kind"`
	Count   int      `json:"count"`
	IDs     []string `json:"ids"`
	Primary bool     `json:"primary"`
}

// NormalizeService canonicalises a service label: case, whitespace, Envoy
// cluster names, in-cluster FQDNs and ports. Distinct names stay distinct.
func NormalizeService(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if i := strings.LastIndex(s, "||"); i >= 0 { // outbound|8080||host
		s = s[i+2:]
	}
	if i := strings.Index(s, ":"); i >= 0 {
		s = s[:i]
	}
	if i := strings.Index(s, "."); i >= 0 { // svc.namespace.svc.cluster.local
		s = s[:i]
	}
	return s
}

// ObsKey is (source, normalised service, time bucket, kind).
func ObsKey(e ObsEvent, bucket time.Duration) string {
	b := int64(0)
	if bucket > 0 && !e.At.IsZero() {
		b = e.At.Unix() / int64(bucket/time.Second)
	}
	return fmt.Sprintf("%s|%s|%d|%s", strings.ToLower(e.Source), NormalizeService(e.Service), b, strings.ToLower(strings.TrimSpace(e.Kind)))
}

// DedupObservations collapses events with the same key; first-seen order kept.
func DedupObservations(evs []ObsEvent, bucket time.Duration) []Symptom {
	idx := map[string]int{}
	var out []Symptom
	for _, e := range evs {
		k := ObsKey(e, bucket)
		i, ok := idx[k]
		if !ok {
			i = len(out)
			idx[k] = i
			out = append(out, Symptom{Service: NormalizeService(e.Service), Kind: strings.ToLower(strings.TrimSpace(e.Kind))})
		}
		out[i].Count++
		out[i].IDs = append(out[i].IDs, e.ID)
	}
	return out
}

// DedupSummary is what an incident exposes: raw total, how many were merged
// away, and the remaining symptom groups with the primary (cause) one first.
type DedupSummary struct {
	Total        int // raw observations
	Deduplicated int
	Symptoms     []Symptom
}

// CollapseStorm groups events into one incident: the group on causeService (or,
// if none, the earliest) is the primary; every other service is a linked symptom.
func CollapseStorm(evs []ObsEvent, bucket time.Duration, causeService string) DedupSummary {
	var groups []Symptom
	byS := map[string]int{}
	for _, g := range DedupObservations(evs, bucket) {
		i, ok := byS[g.Service]
		if !ok {
			i = len(groups)
			byS[g.Service] = i
			groups = append(groups, Symptom{Service: g.Service, Kind: g.Kind})
		}
		groups[i].Count += g.Count
		groups[i].IDs = append(groups[i].IDs, g.IDs...)
	}
	cause := NormalizeService(causeService)
	pi := -1
	for i, g := range groups {
		if cause != "" && g.Service == cause && (pi < 0 || g.Count > groups[pi].Count) {
			pi = i
		}
	}
	if pi < 0 && len(groups) > 0 {
		pi = 0
	}
	if pi >= 0 {
		groups[pi].Primary = true
		sort.SliceStable(groups, func(a, b int) bool { return groups[a].Primary && !groups[b].Primary })
	}
	if groups == nil {
		groups = []Symptom{}
	}
	return DedupSummary{Total: len(evs), Deduplicated: len(evs) - len(groups), Symptoms: groups}
}
