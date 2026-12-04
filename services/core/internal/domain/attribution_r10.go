package domain

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// R10: error classification (response_flags x reporter), actor roles, ranked
// candidates with a named discriminator, multi-source search and cause-outside-
// the-mesh detection.

type depSignal struct{ service, system, logID, msg string }

var reDBSat = regexp.MustCompile(`(?i)(db|database|connection)[ _-]?pool[ _]*(exhausted|saturat)|too many connections`)

func is5xxOr429(code string) bool {
	return code == "429" || (len(code) == 3 && code[0] == '5')
}

func flagClass(flags, reporter string) string {
	f := strings.TrimSpace(flags)
	switch {
	case f == "" || f == "-":
		return ""
	case hasFlag(f, "UO"):
		if reporter == "source" {
			return "mesh_pool_overflow"
		}
		return "mesh_overflow_destination"
	case hasFlag(f, "RL"):
		return "mesh_local_rate_limit"
	case hasFlag(f, "URX"):
		return "mesh_retry_exhausted"
	case hasFlag(f, "UH"):
		return "mesh_no_healthy_upstream"
	case hasFlag(f, "UC"):
		return "mesh_connection_termination"
	}
	return "mesh_other:" + f
}

// classify groups every 5xx/429 counter by response_flags x reporter.
func (s *symptoms) classify(in AttributionInput) {
	type key struct{ svc, rep, flags, code string }
	idx := map[key]int{}
	unflagged := map[string]map[string][]string{}
	for _, m := range in.Metrics {
		if m.Name != "istio_requests_total" || m.Value <= 0 || !is5xxOr429(m.Labels["response_code"]) {
			continue
		}
		flags := m.Labels["response_flags"]
		if flags == "" {
			flags = "-"
		}
		svc := hostOf(m.Labels["destination_service"])
		rep := m.Labels["reporter"]
		k := key{svc, rep, flags, m.Labels["response_code"]}
		i, ok := idx[k]
		if !ok {
			i = len(s.classes)
			idx[k] = i
			s.classes = append(s.classes, ErrorClass{Service: svc, Reporter: rep, Flags: flags, Code: k.code})
		}
		s.classes[i].Count += m.Value
		s.classes[i].EvidenceIDs = append(s.classes[i].EvidenceIDs, m.ID)
		if flagClass(flags, rep) == "" {
			if unflagged[svc] == nil {
				unflagged[svc] = map[string][]string{}
			}
			unflagged[svc][rep] = append(unflagged[svc][rep], m.ID)
		}
	}
	for svc, r := range unflagged {
		if len(r["source"]) > 0 && len(r["destination"]) > 0 {
			if s.appBoth == nil {
				s.appBoth = map[string][]string{}
			}
			s.appBoth[svc] = append(append([]string(nil), r["source"]...), r["destination"]...)
		}
	}
	for i := range s.classes {
		c := &s.classes[i]
		switch cl := flagClass(c.Flags, c.Reporter); {
		case cl != "":
			c.Class = cl
		case len(s.appBoth[c.Service]) > 0:
			c.Class = "application_error_both_reporters"
		case c.Reporter == "destination":
			c.Class = "application_error_destination_only"
		default:
			c.Class = "unflagged_source_only"
		}
	}
	sort.SliceStable(s.classes, func(a, b int) bool {
		if s.classes[a].Count != s.classes[b].Count {
			return s.classes[a].Count > s.classes[b].Count
		}
		return s.classes[a].Service+s.classes[a].Reporter < s.classes[b].Service+s.classes[b].Reporter
	})
}

func (s *symptoms) appIDs() []string {
	svcs := make([]string, 0, len(s.appBoth))
	for k := range s.appBoth {
		svcs = append(svcs, k)
	}
	sort.Strings(svcs)
	var out []string
	for _, k := range svcs {
		out = append(out, s.appBoth[k]...)
	}
	return out
}

func (s *symptoms) appCount() float64 {
	var n float64
	for _, c := range s.classes {
		if c.Class == "application_error_both_reporters" {
			n += c.Count
		}
	}
	return n
}

func (s *symptoms) findDependency(in AttributionInput) {
	for _, l := range in.Logs {
		if l.Service == "" || (l.Attrs["db.system"] == "" && !reDBSat.MatchString(l.Message)) {
			continue
		}
		sys := l.Attrs["db.system"]
		if sys == "" {
			sys = "database"
		}
		s.dep = &depSignal{service: l.Service, system: sys, logID: l.ID, msg: l.Message}
		return
	}
}

// ClassifyActor separates human, bot, service-account, team and unverified actors.
func ClassifyActor(who string, in AttributionInput) string {
	w := strings.TrimSpace(who)
	lw := strings.ToLower(w)
	switch {
	case w == "":
		return "unknown"
	case strings.HasPrefix(lw, "unknown") || strings.Contains(lw, "<"):
		return "unverified"
	case strings.HasPrefix(lw, "system:serviceaccount:") || strings.HasPrefix(lw, "system:"):
		return "service_account"
	case strings.Contains(lw, "[bot]") || reBot.MatchString(w):
		return "bot"
	}
	for _, p := range in.HumanPrincipals {
		if p == who {
			return "human"
		}
	}
	switch {
	case strings.HasPrefix(lw, "team-"):
		return "team"
	case strings.Contains(w, "@"):
		return "human"
	}
	return "service_account"
}

func mergerKind(c AttrChange, in AttributionInput) string {
	if c.MergedBy == "" {
		return ""
	}
	return ClassifyActor(c.MergedBy, in)
}

func chLabel(c AttrChange) string {
	return c.ID + " " + c.ObjectKind + "/" + c.ObjectName + " " + c.Field
}

func refTime(in AttributionInput) time.Time {
	if !in.OnsetAt.IsZero() {
		return in.OnsetAt
	}
	return in.DecisionTime
}

func absDur(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

// nearer reports whether a sits closer to (and not after) the reference point than b.
func nearer(in AttributionInput, a, b AttrChange) bool {
	ref := refTime(in)
	if ref.IsZero() {
		return false
	}
	da, db := ref.Sub(a.At), ref.Sub(b.At)
	if (da >= 0) != (db >= 0) {
		return da >= 0
	}
	return absDur(da) < absDur(db)
}

func recencyNote(in AttributionInput, c AttrChange) string {
	ref := refTime(in)
	if len(in.Sources) == 0 || in.ContenderWindow <= 0 || ref.IsZero() {
		return ""
	}
	if d := ref.Sub(c.At); d >= 0 && d <= in.ContenderWindow {
		return fmt.Sprintf("landed %s before the reference point (recent, but recency is not causation): ", d.Round(time.Second))
	}
	return ""
}

func calledUpstream(in AttributionInput, name string) bool {
	for _, sp := range in.Spans {
		if sp.Attrs["server.address"] == name {
			return true
		}
	}
	for _, m := range in.Metrics {
		if hostOf(m.Labels["destination_service"]) == name {
			return true
		}
	}
	return false
}

// latentPool: a lowered limit on a called upstream when nothing has failed yet.
func latentPool(c AttrChange, s *symptoms, in AttributionInput, d int) bool {
	return len(in.Sources) > 0 && d < 0 && len(s.names) == 0 && len(s.appBoth) == 0 && calledUpstream(in, c.ObjectName)
}

// judgeApp scores non-mesh changes (deploys, flags, configmaps) by mechanism.
func judgeApp(c AttrChange, s *symptoms, in AttributionInput) (judged, bool) {
	if len(in.Sources) == 0 {
		return judged{}, false
	}
	if c.Previous != "" && c.Previous == c.Current {
		return judged{reason: fmt.Sprintf("no-op change (value unchanged: %s)", c.Current)}, true
	}
	if len(s.appBoth) == 0 {
		return judged{reason: fmt.Sprintf("%s change has no application-level failure to explain: no unflagged 5xx at both reporters (observed: %s)", srcName(c), symptomList(s))}, true
	}
	score := 6
	if c.Current != "" {
		score++
	}
	if w := in.ContenderWindow; w > 0 && !in.OnsetAt.IsZero() {
		d := in.OnsetAt.Sub(c.At)
		if absDur(d) > w {
			return judged{reason: fmt.Sprintf("%s change landed %s from the first failing sample, outside the %s contender window; no mechanism shows a delayed effect", srcName(c), absDur(d).Round(time.Second), w)}, true
		}
		score++
	}
	return judged{mech: mechApp, score: score}, true
}

func srcName(c AttrChange) string {
	if c.Source == "" {
		return "git"
	}
	return c.Source
}

type rankedIn struct {
	c AttrChange
	j judged
}

func orderRej(in AttributionInput, rej map[int]string) []int {
	idx := make([]int, 0, len(rej))
	for i := range rej {
		idx = append(idx, i)
	}
	sort.Ints(idx)
	return idx
}

func rankEntry(in AttributionInput, c AttrChange, verdict, mech, reason string, score int) RankedCandidate {
	return RankedCandidate{Candidate: chLabel(c), ChangeEvent: firstNonEmpty(c.Commit, c.ID), ChangeSource: srcName(c), Mechanism: mech,
		Score: score, Verdict: verdict, Reason: reason, Author: c.Author, AuthorKind: ClassifyActor(c.Author, in),
		MergedBy: c.MergedBy, MergerKind: mergerKind(c, in), ChangedAt: c.At}
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// rankAll lists scored candidates first, then the rejected changes that fall
// inside the contender window (so a recent innocent change is named and ruled out).
func rankAll(in AttributionInput, cands []rankedIn, rej map[int]string) []RankedCandidate {
	var out []RankedCandidate
	for _, x := range cands {
		out = append(out, rankEntry(in, x.c, "candidate", x.j.mech, "mechanism "+x.j.mech+" matches the observed signals", x.j.score))
	}
	ref, w := refTime(in), in.ContenderWindow
	var contenders []RankedCandidate
	for _, i := range orderRej(in, rej) {
		c := in.Changes[i]
		if c.ReadOnly {
			continue
		}
		if w > 0 && !ref.IsZero() && absDur(ref.Sub(c.At)) > w {
			continue
		}
		contenders = append(contenders, rankEntry(in, c, "ruled_out", "", rej[i], 0))
	}
	sort.SliceStable(contenders, func(a, b int) bool {
		return absDur(ref.Sub(contenders[a].ChangedAt)) < absDur(ref.Sub(contenders[b].ChangedAt))
	})
	if len(contenders) > maxRuledOut {
		contenders = contenders[:maxRuledOut]
	}
	out = append(out, contenders...)
	for i := range out {
		out[i].Rank = i + 1
	}
	return out
}

func discriminator(in AttributionInput, sym *symptoms, mech string, ranked []RankedCandidate) string {
	var b strings.Builder
	switch mech {
	case mechApp:
		fmt.Fprintf(&b, "unflagged 5xx at both reporters (%.0f requests, no proxy response flag) means the service itself produced the error, not the mesh", sym.appCount())
	case mechLatent:
		b.WriteString("no failure is visible yet; the discriminator is mechanism: a lowered connection-pool limit on a called upstream binds at peak concurrency, unlike changes with no link to any limit")
	default:
		var top *ErrorClass
		for i := range sym.classes {
			if strings.HasPrefix(sym.classes[i].Class, "mesh_") {
				top = &sym.classes[i]
				break
			}
		}
		if top != nil {
			fmt.Fprintf(&b, "response_flags=%s at reporter=%s (%.0f requests)", top.Flags, top.Reporter, top.Count)
		} else {
			b.WriteString("mesh overflow/limit counters")
		}
		if len(sym.appBoth) == 0 {
			b.WriteString(" with no unflagged application 5xx at both reporters: the failure is generated by the proxy, not the application")
		}
	}
	for _, r := range ranked {
		if r.Rank != 2 {
			continue
		}
		if r.Verdict == "candidate" {
			fmt.Fprintf(&b, "; runner-up %s (%s, score %d) is separated only by lower mechanism fit", r.Candidate, r.ChangeSource, r.Score)
		} else {
			fmt.Fprintf(&b, "; %s (%s) is ruled out: %s", r.Candidate, r.ChangeSource, strings.TrimSpace(r.Reason))
		}
		break
	}
	return b.String()
}

func sourcesSearched(in AttributionInput, ranked []RankedCandidate) []SourceSearched {
	names := append([]string(nil), in.Sources...)
	seen := map[string]bool{}
	for _, n := range names {
		seen[n] = true
	}
	if len(names) == 0 {
		names = []string{"git"}
		seen["git"] = true
	}
	for _, c := range in.Changes {
		if n := srcName(c); !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	cand := map[string]int{}
	for _, r := range ranked {
		if r.Verdict == "candidate" {
			cand[r.ChangeSource]++
		}
	}
	out := make([]SourceSearched, 0, len(names))
	for _, n := range names {
		var total, mut int
		for _, c := range in.Changes {
			if srcName(c) == n {
				total++
				if !c.ReadOnly {
					mut++
				}
			}
		}
		out = append(out, SourceSearched{Source: n, Searched: true, Found: mut,
			Summary: fmt.Sprintf("%d event(s) in window, %d mutating, %d ranked as candidate(s)", total, mut, cand[n])})
	}
	return out
}

func decorate(a *Attribution, in AttributionInput, sym *symptoms, c AttrChange, ranked []RankedCandidate) {
	a.RankedCandidates = ranked
	a.Discriminator = discriminator(in, sym, mechOfRanked(ranked, c), ranked)
	a.SourcesSearched = sourcesSearched(in, ranked)
	a.ErrorClasses = sym.classes
}

func mechOfRanked(ranked []RankedCandidate, c AttrChange) string {
	for _, r := range ranked {
		if r.Verdict == "candidate" && r.Candidate == chLabel(c) {
			return r.Mechanism
		}
	}
	return ""
}

// dependencyAttribution names an upstream dependency when genuine 5xx occur at
// both reporters, no mesh signal exists and a dependency-saturation log does.
func dependencyAttribution(in AttributionInput, sym *symptoms, rej map[int]string, flags []InjectionFlag) *Attribution {
	if sym.dep == nil || len(sym.pool) > 0 || len(sym.appBoth) == 0 || len(sym.names) > 0 {
		return nil
	}
	d := sym.dep
	a := &Attribution{
		ObjectKind: "Dependency", ObjectName: d.system, Field: "connection_pool", CurrentValue: clip(d.msg, 120),
		ChangeSource: "none", Confidence: ConfMedium, ReasoningAdapter: "rules", Status: "proposed",
		InjectionFlags: emptyFlags(flags), MeshExonerated: true, UpstreamDependency: d.system + " (used by " + d.service + ")",
		SourcesSearched: sourcesSearched(in, nil), ErrorClasses: sym.classes,
	}
	a.Discriminator = fmt.Sprintf("genuine 5xx at both reporters with no proxy response flag (%.0f requests) plus a %s saturation log on %s: the failure is produced behind the mesh", sym.appCount(), d.system, d.service)
	n := 0
	for _, m := range in.Metrics {
		if n < 2 && containsID(sym.appIDs(), m.ID) {
			n++
			a.Evidence = append(a.Evidence, Evidence{ID: m.ID, Kind: "metric", Ref: m.Name, Summary: fmt.Sprintf("%s %v %s", m.Name, m.Value, labelStr(m.Labels)), Label: LabelMeasured})
		}
	}
	for _, l := range in.Logs {
		if l.ID == d.logID {
			a.Evidence = append(a.Evidence, Evidence{ID: l.ID, Kind: "log", Ref: l.ID, Summary: logSummary(l, false), Label: LabelMeasured})
		}
	}
	for _, sp := range in.Spans {
		if sp.Status == "ERROR" && sp.Attrs["server.address"] == d.service {
			a.Evidence = append(a.Evidence, Evidence{ID: sp.ID, Kind: "trace", Ref: sp.TraceID + "/" + sp.ID, Summary: fmt.Sprintf("span %s status=%s flags=%s server.address=%s", sp.Service, sp.Status, sp.Attrs["response_flags"], sp.Attrs["server.address"]), Label: LabelMeasured})
			break
		}
	}
	for _, i := range orderRej(in, rej) {
		if len(a.Exonerated) >= maxRuledOut {
			break
		}
		a.Exonerated = append(a.Exonerated, RuledOut{Candidate: chLabel(in.Changes[i]), Reason: rej[i]})
	}
	a.Exonerated = append(a.Exonerated, RuledOut{Candidate: "service-mesh configuration", Reason: "503s appear at both reporters without a proxy response flag, and no overflow, rate-limit, retry or ejection signal exists; the mesh relayed the upstream error"})
	a.RuledOut = a.Exonerated
	a.Narrative = fmt.Sprintf("Cause is outside the mesh: %s reports %s saturation and its 503s are genuine at both reporters. Mesh configuration is exonerated; the upstream dependency %s is named. No mesh rollback is indicated. Confidence %s.", d.service, d.system, d.system, a.Confidence)
	return a
}

func containsID(ids []string, id string) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}
