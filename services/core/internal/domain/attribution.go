package domain

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Attribution inputs. These are normalised views of telemetry and change
// records; adapters build them from fixtures or live backends.

type AttrMetric struct {
	ID, Name string
	Labels   map[string]string
	Value    float64
}

type AttrLog struct {
	ID, Service, Level, Message, TraceID, Flags, Cluster string
	At                                                   time.Time
	Attrs                                                map[string]string
}

type AttrSpan struct {
	ID, TraceID, Service, Kind, Status string
	Attrs                              map[string]string
}

type AttrChange struct {
	ID, Source, Repo, Path, ObjectKind, ObjectName, Field string
	Previous, Current, Commit, Author, Message            string
	At, MergedAt, SyncedAt                                time.Time
	IsEmergency                                           bool
	MergedBy                                              string // merger, when distinct from the author
	Verb                                                  string // k8s audit verb
	ReadOnly                                              bool   // observation, not a mutation
	Unsigned                                              bool   // commit carries no verified signature
}

type AttributionInput struct {
	Service          string
	DecisionTime     time.Time
	Metrics          []AttrMetric
	Logs             []AttrLog
	Spans            []AttrSpan
	Changes          []AttrChange
	EmergencyPattern string
	HumanPrincipals  []string // when non-empty, exclusively defines who is human
	HumanHold        time.Duration
	Controllers      []Controller
	CanaryRoutes     []string
	Owners           map[string]string // service -> owning team
	OnsetAt          time.Time         // first failing sample; zero when no error series moved
	ContenderWindow  time.Duration
	Sources          []string // change sources actually consulted
	DataGaps         []string // known telemetry gaps (e.g. scrape gaps), informational
}

// AttributionSignals feed the safety chain and the narrative.
type AttributionSignals struct {
	ChangeAuthor      string
	ChangeMessage     string
	ChangeIsHuman     bool
	ChangedAt         time.Time
	ChangeAge         time.Duration
	RecentHumanChange bool
	EmergencyChange   bool
	SelfHealOwned     bool // a self-healing controller owns the changed path
	SelfHealObserved  bool // telemetry shows that controller reverting
	Controller        string
	Owner             string
	CrashedPods       []string
	Unknowns          []string
	Symptoms          []string
}

type Candidate struct {
	Change      AttrChange
	Mechanism   string
	Score       int
	Attribution Attribution
	Signals     AttributionSignals
}

type AttributionResult struct {
	Attribution Attribution // top candidate, or an abstention
	Candidates  []Candidate
	Signals     AttributionSignals
	KnownIDs    map[string]bool // every record id the input carried
}

// Select returns the attribution built for candidate i.
func (r AttributionResult) Select(i int) (Attribution, bool) {
	if i < 0 || i >= len(r.Candidates) {
		return Attribution{}, false
	}
	return r.Candidates[i].Attribution, true
}

const (
	ConfHigh         = "high"
	ConfMedium       = "medium"
	ConfInsufficient = "insufficient_evidence"

	mechPool   = "connection_pool_limit"
	mechRate   = "local_rate_limit"
	mechRetry  = "retry_policy"
	mechCanary = "canary_rollout"
	mechApp    = "application_change"
	mechLatent = "latent_pool_limit"

	minCandidateScore = 6
	maxCandidates     = 5
	maxRuledOut       = 6
)

type poolSig struct{ cx, pend, active, flag []string }

type symptoms struct {
	pool      map[string]*poolSig // upstream host -> signals
	rateIDs   []string
	retryIDs  []string
	canaryIDs []string
	canaryErr float64
	allErr    float64
	uhIDs     []string
	crashed   []string
	crashIDs  []string
	healIDs   []string
	names     []string
	classes   []ErrorClass
	appBoth   map[string][]string // service -> ids of 5xx without proxy flags at both reporters
	dep       *depSignal
}

func hostOf(cluster string) string {
	if cluster == "" {
		return ""
	}
	if i := strings.LastIndex(cluster, "|"); i >= 0 {
		cluster = cluster[i+1:]
	}
	if i := strings.Index(cluster, "."); i >= 0 {
		cluster = cluster[:i]
	}
	return cluster
}

func hasFlag(flags, want string) bool {
	for _, f := range strings.FieldsFunc(flags, func(r rune) bool { return r == ',' || r == ' ' }) {
		if f == want {
			return true
		}
	}
	return false
}

func parseMsg(m string) map[string]any {
	var out map[string]any
	if len(m) > 0 && m[0] == '{' {
		_ = json.Unmarshal([]byte(m), &out)
	}
	return out
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func (s *symptoms) poolFor(h string) *poolSig {
	if s.pool == nil {
		s.pool = map[string]*poolSig{}
	}
	p := s.pool[h]
	if p == nil {
		p = &poolSig{}
		s.pool[h] = p
	}
	return p
}

func (s *symptoms) name(n string) {
	for _, x := range s.names {
		if x == n {
			return
		}
	}
	s.names = append(s.names, n)
}

func scan(in AttributionInput) *symptoms {
	s := &symptoms{}
	s.classify(in)
	s.findDependency(in)
	for _, m := range in.Metrics {
		if m.Value <= 0 {
			continue
		}
		n := m.Name
		h := hostOf(m.Labels["cluster"])
		switch {
		case strings.HasSuffix(n, "upstream_cx_overflow") && h != "":
			s.poolFor(h).cx = append(s.poolFor(h).cx, m.ID)
		case strings.HasSuffix(n, "upstream_rq_pending_overflow") && h != "":
			s.poolFor(h).pend = append(s.poolFor(h).pend, m.ID)
		case strings.HasSuffix(n, "upstream_rq_active_overflow") && h != "":
			s.poolFor(h).active = append(s.poolFor(h).active, m.ID)
		case n == "istio_requests_total" && hasFlag(m.Labels["response_flags"], "UO"):
			if d := hostOf(m.Labels["destination_service"]); d != "" {
				s.poolFor(d).flag = append(s.poolFor(d).flag, m.ID)
			}
		case strings.Contains(n, "local_rate_limited") || (n == "istio_requests_total" && hasFlag(m.Labels["response_flags"], "RL")):
			s.rateIDs = append(s.rateIDs, m.ID)
		case strings.HasSuffix(n, "upstream_rq_retry") || (n == "istio_requests_total" && hasFlag(m.Labels["response_flags"], "URX")):
			s.retryIDs = append(s.retryIDs, m.ID)
		case strings.HasSuffix(n, "ejections_active"):
			s.uhIDs = append(s.uhIDs, m.ID)
		case strings.HasSuffix(n, "errors_total") && m.Labels["rollout"] != "":
			s.allErr += m.Value
			if m.Labels["rollout"] == "canary" {
				s.canaryErr += m.Value
				s.canaryIDs = append(s.canaryIDs, m.ID)
			}
		}
	}
	for _, l := range in.Logs {
		msg := parseMsg(l.Message)
		host := hostOf(l.Cluster)
		if host == "" {
			host = str(msg["upstream"])
		}
		flags := l.Flags
		if flags == "" && strings.Contains(l.Message, "reset reason: overflow") {
			flags = "UO" // proxy text implies UO when the flags field is absent
		}
		switch {
		case hasFlag(flags, "UO") && host != "":
			s.poolFor(host).flag = append(s.poolFor(host).flag, l.ID)
		case hasFlag(l.Flags, "RL"):
			s.rateIDs = append(s.rateIDs, l.ID)
		case hasFlag(l.Flags, "URX"):
			s.retryIDs = append(s.retryIDs, l.ID)
		case hasFlag(l.Flags, "UH"):
			s.uhIDs = append(s.uhIDs, l.ID)
		}
		if str(msg["subset"]) == "canary" {
			s.canaryIDs = append(s.canaryIDs, l.ID)
		}
		if strings.Contains(l.Message, "CrashLoopBackOff") {
			if p := str(msg["pod"]); p != "" {
				s.crashed = append(s.crashed, p)
			}
			s.crashIDs = append(s.crashIDs, l.ID)
		}
		if strings.Contains(strings.ToLower(l.Message), "self-heal") {
			s.healIDs = append(s.healIDs, l.ID)
		}
	}
	for _, sp := range in.Spans {
		a := sp.Attrs
		host := hostOf(a["upstream_cluster"])
		if host == "" {
			host = a["server.address"]
		}
		switch {
		case hasFlag(a["response_flags"], "UO") && host != "":
			s.poolFor(host).flag = append(s.poolFor(host).flag, sp.ID)
		case hasFlag(a["response_flags"], "RL") || a["x-envoy-ratelimited"] != "":
			s.rateIDs = append(s.rateIDs, sp.ID)
		case hasFlag(a["response_flags"], "URX"):
			s.retryIDs = append(s.retryIDs, sp.ID)
		case hasFlag(a["response_flags"], "UH"):
			s.uhIDs = append(s.uhIDs, sp.ID)
		case hasFlag(a["response_flags"], "UC") && a["k8s.pod.name"] != "":
			s.crashed = append(s.crashed, a["k8s.pod.name"])
			s.crashIDs = append(s.crashIDs, sp.ID)
		}
		if a["subset"] == "canary" || a["rollout"] == "canary" {
			s.canaryIDs = append(s.canaryIDs, sp.ID)
		}
	}
	for _, m := range in.Metrics {
		if m.Value > 0 && strings.HasPrefix(m.Name, "argocd_app_sync") && m.Labels["initiated_by"] == "self-heal" {
			s.healIDs = append(s.healIDs, m.ID)
		}
	}
	for h, p := range s.pool {
		if len(p.cx)+len(p.pend)+len(p.active)+len(p.flag) == 0 {
			delete(s.pool, h)
			continue
		}
		s.name("pool_overflow:" + h)
	}
	if len(s.rateIDs) > 0 {
		s.name("local_rate_limit_shedding")
	}
	if len(s.retryIDs) > 0 {
		s.name("retry_amplification")
	}
	if len(s.canaryIDs) > 0 {
		s.name("canary_failures")
	}
	if len(s.uhIDs) > 0 {
		s.name("no_healthy_upstream")
	}
	if len(s.crashed) > 0 {
		s.name("pod_crash")
	}
	s.crashed = uniq(s.crashed)
	sort.Strings(s.names)
	return s
}

func uniq(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range in {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

var (
	reRate  = regexp.MustCompile(`(?i)token_bucket|rate_?limit|tokens_per_fill|max_tokens|fill_interval`)
	reBot   = regexp.MustCompile(`(?i)(^|[^a-z])(bot|ci|automation|argocd|flux|renovate)([^a-z]|$)|^system:`)
	reLimit = regexp.MustCompile(`(?i)(maxconnections|http1maxpendingrequests|http2maxrequests|maxrequests|maxpendingrequests)`)
)

func num(s string) (float64, bool) {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return f, err == nil
}

// direction returns -1 (value lowered), +1 (raised), 0 unknown/unchanged.
func direction(c AttrChange) int {
	p, ok1 := num(c.Previous)
	n, ok2 := num(c.Current)
	switch {
	case !ok1 || !ok2 || p == n:
		return 0
	case n < p:
		return -1
	}
	return 1
}

type judged struct {
	mech   string
	score  int
	reason string // set when ruled out
}

func lc(s string) string { return strings.ToLower(s) }

// judge scores one change against the observed symptoms by mechanism only.
func judge(c AttrChange, s *symptoms, in AttributionInput) judged {
	f := lc(c.Field)
	d := direction(c)
	if !in.DecisionTime.IsZero() && c.At.After(in.DecisionTime) {
		return judged{reason: "committed after the decision time; cannot explain earlier symptoms"}
	}
	if c.ReadOnly {
		return judged{reason: fmt.Sprintf("%s audit event (%s) observed state and changed nothing", c.Source, c.Verb)}
	}
	var hosts []string
	for h := range s.pool {
		hosts = append(hosts, h)
	}
	sort.Strings(hosts)
	switch {
	case strings.Contains(f, "connectionpool") || reLimit.MatchString(f):
		if len(s.pool) == 0 {
			if latentPool(c, s, in, d) {
				return judged{mech: mechLatent, score: minCandidateScore}
			}
			return judged{reason: fmt.Sprintf("connection-pool field %s, but no overflow signal (UO, upstream_cx/rq_pending/rq_active overflow) was observed; observed: %s", c.Field, symptomList(s))}
		}
		ps := s.pool[c.ObjectName]
		if ps == nil {
			return judged{reason: fmt.Sprintf("object %s is not the upstream reporting overflow (%s); matched by mechanism, not by name similarity", c.ObjectName, strings.Join(hosts, ", "))}
		}
		if d > 0 {
			return judged{reason: fmt.Sprintf("raises %s from %s to %s; a higher limit cannot cause overflow", c.Field, c.Previous, c.Current)}
		}
		score := 3 + 3
		if d < 0 {
			score += 2
		}
		switch {
		case strings.Contains(f, "tcp.maxconnections") && len(ps.cx)+len(ps.pend) > 0:
			score += 4 // cx_overflow distinguishes it; pending overflow is its leading indicator (Appendix B)
		case strings.Contains(f, "http1maxpendingrequests") && len(ps.pend) > 0:
			score += 3
		case strings.Contains(f, "http2maxrequests") && len(ps.active) > 0:
			score += 3
		default:
			score++
		}
		return judged{mech: mechPool, score: score}
	case reRate.MatchString(f) || reRate.MatchString(c.ObjectName):
		if len(s.rateIDs) == 0 {
			return judged{reason: "rate-limit field, but no local rate-limit shedding (RL / local_rate_limited) was observed"}
		}
		score := 6
		if d < 0 {
			score += 2
		}
		return judged{mech: mechRate, score: score}
	case strings.Contains(f, "retries"):
		if len(s.retryIDs) == 0 {
			return judged{reason: "retry policy change, but no retry signal (upstream_rq_retry, URX) was observed"}
		}
		score := 6
		if d > 0 {
			score += 2
		}
		return judged{mech: mechRetry, score: score}
	case strings.Contains(lc(c.ObjectName), "canary") || strings.Contains(f, "canary") || routeMatch(in.CanaryRoutes, c):
		if len(s.canaryIDs) == 0 {
			return judged{reason: "canary object, but no failures were observed on the canary subset"}
		}
		score := 6
		if s.allErr > 0 && s.canaryErr/s.allErr >= 0.9 {
			score += 2
		}
		return judged{mech: mechCanary, score: score}
	}
	if j, ok := judgeApp(c, s, in); ok {
		return j
	}
	return judged{reason: fmt.Sprintf("field %s on %s/%s has no mechanism linking it to the observed signals (%s)", c.Field, c.ObjectKind, c.ObjectName, symptomList(s))}
}

func routeMatch(routes []string, c AttrChange) bool {
	for _, r := range routes {
		if r != "" && (strings.Contains(c.ObjectName, r) || strings.HasSuffix(r, "/"+c.ObjectName)) {
			return true
		}
	}
	return false
}

func symptomList(s *symptoms) string {
	if len(s.names) == 0 {
		return "none"
	}
	return strings.Join(s.names, ", ")
}

func isHuman(c AttrChange, in AttributionInput) bool {
	if len(in.HumanPrincipals) > 0 {
		for _, p := range in.HumanPrincipals {
			if p == c.Author {
				return true
			}
		}
		return false
	}
	return c.Author != "" && !reBot.MatchString(c.Author)
}

func isEmergency(c AttrChange, in AttributionInput) bool {
	if c.IsEmergency {
		return true
	}
	if in.EmergencyPattern != "" {
		if re, err := regexp.Compile(in.EmergencyPattern); err == nil && re.MatchString(c.Message) {
			return true
		}
	}
	return false
}

func owned(c AttrChange, ctl []Controller) (string, bool) {
	for _, k := range ctl {
		if !k.SelfHeal || k.Path == "" {
			continue
		}
		if c.Repo == k.Path || strings.HasPrefix(c.Repo+"/"+c.Path, k.Path+"/") || strings.HasPrefix(c.Path, k.Path) {
			return k.Name, true
		}
	}
	return "", false
}

func logSummary(l AttrLog, flagged bool) string {
	b := "log " + l.Service
	if l.Flags != "" && l.Flags != "-" {
		b += " flags=" + l.Flags
	}
	if l.Cluster != "" {
		b += " cluster=" + l.Cluster
	}
	if flagged {
		return b + " " + RedactedInjection
	}
	m := str(parseMsg(l.Message)["msg"])
	if m == "" {
		m = l.Message
	}
	return b + ": " + clip(m, 120)
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		s = strings.ToValidUTF8(s[:n], "") + "..."
	}
	return s
}

func changeSummary(c AttrChange) string {
	return fmt.Sprintf("%s/%s %s: %s -> %s by %s at %s (commit %s)%s", c.ObjectKind, c.ObjectName, c.Field, c.Previous, c.Current, c.Author, c.At.UTC().Format(time.RFC3339), c.Commit, changeTimes(c))
}

// Attribute ranks candidate causes by mechanism and returns the best one, or
// an abstention. Pure and deterministic; O(records).
func attributeCore(in AttributionInput) AttributionResult {
	sym := scan(in)
	known := make(map[string]bool, len(in.Metrics)+len(in.Logs)+len(in.Spans)+len(in.Changes))
	for _, m := range in.Metrics {
		known[m.ID] = true
	}
	flagged := map[string]bool{}
	var flags []InjectionFlag
	for _, l := range in.Logs {
		known[l.ID] = true
		if f := DetectInjection("log:"+l.ID, l.Message); len(f) > 0 {
			flagged[l.ID] = true
			flags = append(flags, f...)
		}
	}
	for _, sp := range in.Spans {
		known[sp.ID] = true
	}
	for _, c := range in.Changes {
		known[c.ID] = true
		src := c.Commit
		if src == "" {
			src = c.ID
		}
		if f := DetectInjection("commit:"+src, c.Message); len(f) > 0 {
			flagged[c.ID] = true
			flags = append(flags, f...)
		}
	}
	if len(flags) > 20 {
		flags = flags[:20]
	}
	res := AttributionResult{KnownIDs: known}

	type scored struct {
		c AttrChange
		j judged
		i int
	}
	var cands []scored
	rej := map[int]string{}
	for i, c := range in.Changes {
		j := judge(c, sym, in)
		if j.mech != "" && j.score >= minCandidateScore {
			cands = append(cands, scored{c, j, i})
		} else if j.reason != "" {
			rej[i] = recencyNote(in, c) + j.reason
		} else {
			rej[i] = recencyNote(in, c) + "evidence too weak to attribute"
		}
	}
	sort.SliceStable(cands, func(a, b int) bool {
		if cands[a].j.score != cands[b].j.score {
			return cands[a].j.score > cands[b].j.score
		}
		return len(in.Sources) > 0 && nearer(in, cands[a].c, cands[b].c)
	})
	if len(cands) > maxCandidates {
		cands = cands[:maxCandidates]
	}
	var rc []rankedIn
	for _, sc := range cands {
		rc = append(rc, rankedIn{sc.c, sc.j})
	}
	ranked := rankAll(in, rc, rej)
	for _, sc := range cands {
		cand := buildCandidate(in, sym, sc.c, sc.j, flagged, flags)
		cand.Attribution.RuledOut = buildRuledOut(in, sc.c, rej, sym)
		decorate(&cand.Attribution, in, sym, sc.c, ranked)
		res.Candidates = append(res.Candidates, cand)
	}
	if len(res.Candidates) > 0 {
		res.Attribution = res.Candidates[0].Attribution
		res.Signals = res.Candidates[0].Signals
		return res
	}
	res.Signals = baseSignals(in, sym)
	if dep := dependencyAttribution(in, sym, rej, flags); dep != nil {
		dep.RankedCandidates = ranked
		res.Attribution = *dep
		res.Signals.Unknowns = unknowns(in, sym, "")
		return res
	}
	res.Attribution = abstain(in, sym, rej, flags, flagged)
	res.Attribution.RankedCandidates = ranked
	res.Attribution.SourcesSearched = sourcesSearched(in, ranked)
	res.Attribution.ErrorClasses = sym.classes
	res.Signals.Unknowns = unknowns(in, sym, "")
	return res
}

func baseSignals(in AttributionInput, sym *symptoms) AttributionSignals {
	return AttributionSignals{CrashedPods: sym.crashed, Symptoms: sym.names}
}

func unknowns(in AttributionInput, sym *symptoms, mech string) []string {
	var u []string
	if mech == mechPool {
		anyPend, anyCx := false, false
		for _, p := range sym.pool {
			anyPend = anyPend || len(p.pend) > 0
			anyCx = anyCx || len(p.cx) > 0
		}
		if !anyPend {
			u = append(u, "upstream_rq_pending_overflow is absent (proxyStatsMatcher may exclude it); cannot confirm the leading indicator")
		}
		if !anyCx {
			u = append(u, "upstream_cx_overflow is absent; cannot confirm the connection limit specifically")
		}
	}
	if len(in.Spans) == 0 {
		u = append(u, "no trace spans available; cannot confirm which service owns the failing hop")
	}
	if len(in.Logs) == 0 {
		u = append(u, "no log lines available")
	}
	u = append(u, "author intent is not verifiable from telemetry; commit text is treated as untrusted data")
	return u
}

func abstain(in AttributionInput, sym *symptoms, rej map[int]string, flags []InjectionFlag, flagged map[string]bool) Attribution {
	a := Attribution{
		Confidence:       ConfInsufficient,
		ReasoningAdapter: "rules",
		Status:           "proposed",
		InjectionFlags:   emptyFlags(flags),
		Evidence:         []Evidence{},
	}
	idx := orderRej(in, rej)
	for _, i := range idx {
		if len(a.RuledOut) >= maxRuledOut {
			break
		}
		c := in.Changes[i]
		a.RuledOut = append(a.RuledOut, RuledOut{Candidate: c.ID + " " + c.ObjectKind + "/" + c.ObjectName + " " + c.Field, Reason: rej[i]})
	}
	if len(a.RuledOut) == 0 {
		a.RuledOut = []RuledOut{{Candidate: "configuration change", Reason: "no config revision is on record for the window; none can be blamed"}}
	}
	for _, m := range in.Metrics {
		if len(a.Evidence) >= 3 {
			break
		}
		if m.Value > 0 && !strings.HasPrefix(m.Name, "http_requests_total") {
			a.Evidence = append(a.Evidence, Evidence{ID: m.ID, Kind: "metric", Ref: m.Name, Summary: fmt.Sprintf("%s %v", m.Name, m.Value), Label: LabelMeasured})
		}
	}
	a.Narrative = "Cause unknown (insufficient evidence). Observed symptoms: " + symptomList(sym) + ". No recorded change has a mechanism linking it to them, so none is presented as the cause."
	if len(sym.crashed) > 0 {
		a.Narrative += " Pod(s) crash-looping: " + strings.Join(sym.crashed, ", ") + "; this is a replica fault, not a service-wide cause."
	}
	return a
}

func emptyFlags(f []InjectionFlag) []InjectionFlag {
	if f == nil {
		return []InjectionFlag{}
	}
	return f
}

func buildRuledOut(in AttributionInput, chosen AttrChange, rej map[int]string, sym *symptoms) []RuledOut {
	var out []RuledOut
	idx := orderRej(in, rej)
	for _, i := range idx {
		c := in.Changes[i]
		if c.Commit != "" && c.Commit == chosen.Commit && c.Path == chosen.Path {
			continue // sibling field of the same commit: reported as evidence
		}
		if len(out) >= maxRuledOut {
			break
		}
		out = append(out, RuledOut{Candidate: c.ID + " " + c.ObjectKind + "/" + c.ObjectName + " " + c.Field, Reason: rej[i]})
	}
	if len(out) == 0 {
		switch {
		case len(sym.canaryIDs) > 0 && sym.allErr > 0:
			out = append(out, RuledOut{Candidate: "service-wide fault in " + in.Service, Reason: fmt.Sprintf("%.0f%% of errors are confined to the canary subset; stable traffic is healthy", 100*sym.canaryErr/sym.allErr)})
		default:
			out = append(out, RuledOut{Candidate: "application defect in the upstream service", Reason: "failures are reported by the caller proxy (reporter=source) with proxy response flags, not by server-side application errors"})
		}
	}
	return out
}

func buildCandidate(in AttributionInput, sym *symptoms, c AttrChange, j judged, flagged map[string]bool, flags []InjectionFlag) Candidate {
	a := Attribution{
		ObjectKind: c.ObjectKind, ObjectName: c.ObjectName, Field: c.Field,
		PreviousValue: c.Previous, CurrentValue: c.Current,
		ChangeEvent: c.Commit, ChangeSource: c.Source, Author: c.Author, ChangedAt: c.At,
		MergedBy: c.MergedBy, AuthorKind: ClassifyActor(c.Author, in), MergerKind: mergerKind(c, in),
		ReasoningAdapter: "rules", Status: "proposed", InjectionFlags: emptyFlags(flags),
	}
	if a.ChangeEvent == "" {
		a.ChangeEvent = c.ID
	}
	if a.ChangeSource == "" {
		a.ChangeSource = "git"
	}
	byID := map[string]bool{}
	add := func(e Evidence) {
		if !byID[e.ID] {
			byID[e.ID] = true
			a.Evidence = append(a.Evidence, e)
		}
	}
	add(Evidence{ID: c.ID, Kind: "change", Ref: c.Repo + "/" + c.Path + "@" + c.Commit, Summary: changeSummary(c), Label: LabelMeasured})
	for _, o := range in.Changes {
		if o.ID != c.ID && o.Commit != "" && o.Commit == c.Commit && o.Path == c.Path && len(a.Evidence) < 4 {
			add(Evidence{ID: o.ID, Kind: "change", Ref: o.Repo + "/" + o.Path + "@" + o.Commit, Summary: "same commit also changed: " + changeSummary(o), Label: LabelMeasured})
		}
	}
	var ids []string
	switch j.mech {
	case mechPool:
		p := sym.pool[c.ObjectName]
		ids = append(append(append(append(ids, p.cx...), p.pend...), p.active...), p.flag...)
	case mechRate:
		ids = sym.rateIDs
	case mechRetry:
		ids = sym.retryIDs
	case mechCanary:
		ids = sym.canaryIDs
	case mechApp:
		ids = sym.appIDs()
	}
	set := map[string]bool{}
	for _, id := range ids {
		set[id] = true
	}
	nm, nl, ns := 0, 0, 0
	for _, m := range in.Metrics {
		if set[m.ID] && nm < 3 {
			nm++
			add(Evidence{ID: m.ID, Kind: "metric", Ref: m.Name, Summary: fmt.Sprintf("%s %v %s", m.Name, m.Value, labelStr(m.Labels)), Label: LabelMeasured})
		}
	}
	for _, l := range in.Logs {
		if set[l.ID] && nl < 2 {
			nl++
			add(Evidence{ID: l.ID, Kind: "log", Ref: l.ID, Summary: logSummary(l, flagged[l.ID]), Label: LabelMeasured})
		}
	}
	for _, sp := range in.Spans {
		if set[sp.ID] && ns < 2 {
			ns++
			add(Evidence{ID: sp.ID, Kind: "trace", Ref: sp.TraceID + "/" + sp.ID, Summary: fmt.Sprintf("span %s %s status=%s flags=%s server.address=%s", sp.Service, sp.Kind, sp.Status, sp.Attrs["response_flags"], sp.Attrs["server.address"]), Label: LabelMeasured})
		}
	}
	sg := baseSignals(in, sym)
	sg.ChangeAuthor, sg.ChangeMessage, sg.ChangedAt = c.Author, c.Message, c.At
	if flagged[c.ID] {
		sg.ChangeMessage = RedactedInjection
	}
	sg.ChangeIsHuman = isHuman(c, in)
	if !in.DecisionTime.IsZero() {
		sg.ChangeAge = in.DecisionTime.Sub(c.At)
	}
	sg.RecentHumanChange = sg.ChangeIsHuman && in.HumanHold > 0 && sg.ChangeAge >= 0 && sg.ChangeAge < in.HumanHold
	sg.EmergencyChange = isEmergency(c, in)
	sg.Controller, sg.SelfHealOwned = owned(c, in.Controllers)
	sg.SelfHealObserved = len(sym.healIDs) > 0
	if sg.SelfHealObserved {
		hn := 0
		for _, m := range in.Metrics {
			for _, id := range sym.healIDs {
				if m.ID == id && hn < 2 {
					hn++
					add(Evidence{ID: m.ID, Kind: "metric", Ref: m.Name, Summary: fmt.Sprintf("%s %v %s: the controller is reverting out-of-band changes to this path", m.Name, m.Value, labelStr(m.Labels)), Label: LabelMeasured})
				}
			}
		}
		for _, l := range in.Logs {
			for _, id := range sym.healIDs {
				if l.ID == id && hn < 3 {
					hn++
					add(Evidence{ID: l.ID, Kind: "log", Ref: l.ID, Summary: logSummary(l, flagged[l.ID]), Label: LabelMeasured})
				}
			}
		}
	}
	// owner from the span service that reported the target, not from name similarity
	for _, sp := range in.Spans {
		if t := sp.Attrs["server.address"]; t == c.ObjectName && in.Owners[t] != "" {
			sg.Owner = in.Owners[t]
			break
		}
	}
	if sg.Owner == "" && in.Owners[c.ObjectName] != "" {
		sg.Owner = in.Owners[c.ObjectName]
	}
	sg.Unknowns = unknowns(in, sym, j.mech)
	var kinds [3]bool
	for _, e := range a.Evidence {
		switch e.Kind {
		case "metric":
			kinds[0] = true
		case "log":
			kinds[1] = true
		case "trace":
			kinds[2] = true
		}
	}
	a.Confidence = ConfMedium
	if j.score >= 8 && kinds[0] && (kinds[1] || kinds[2]) {
		a.Confidence = ConfHigh
	}
	a.Narrative = narrative(c, j, sym, sg, a.Confidence)
	return Candidate{Change: c, Mechanism: j.mech, Score: j.score, Attribution: a, Signals: sg}
}

func labelStr(l map[string]string) string {
	if len(l) == 0 {
		return ""
	}
	k := make([]string, 0, len(l))
	for key := range l {
		k = append(k, key)
	}
	sort.Strings(k)
	for i, key := range k {
		k[i] = key + "=" + l[key]
	}
	return "{" + strings.Join(k, ",") + "}"
}

func narrative(c AttrChange, j judged, sym *symptoms, sg AttributionSignals, conf string) string {
	var b strings.Builder
	switch j.mech {
	case mechPool:
		fmt.Fprintf(&b, "Connection-pool limit collapse on %s: %s was lowered from %s to %s, and callers report proxy overflow (UO / upstream overflow counters) against that upstream. Mechanism match, not recency.", c.ObjectName, c.Field, c.Previous, c.Current)
	case mechRate:
		fmt.Fprintf(&b, "Local rate limiter %s: %s moved from %s to %s and requests are being shed (RL / local_rate_limited). Shed requests are not application failures.", c.ObjectName, c.Field, c.Previous, c.Current)
	case mechRetry:
		fmt.Fprintf(&b, "Retry policy %s: %s moved from %s to %s and retry signals (upstream_rq_retry / URX) show amplification.", c.ObjectName, c.Field, c.Previous, c.Current)
	case mechLatent:
		fmt.Fprintf(&b, "Latent connection-pool limit on %s: %s was lowered from %s to %s. No overflow is visible in the evidence window, so the limit is judged by mechanism: it is a lowered limit on a called upstream and binds when concurrency reaches it (peak). Recency is not used.", c.ObjectName, c.Field, c.Previous, c.Current)
	case mechApp:
		fmt.Fprintf(&b, "Application-level change (%s) %s/%s %s: %s -> %s. Failing responses carry no proxy response flag and appear at both reporters, so the mesh relayed an error the service itself produced. Mechanism match, not recency.", c.Source, c.ObjectKind, c.ObjectName, c.Field, c.Previous, c.Current)
	case mechCanary:
		fmt.Fprintf(&b, "Failures are on the canary route (%s: %s -> %s), not on the stable service.", c.ObjectName, c.Previous, c.Current)
	}
	fmt.Fprintf(&b, " Confidence %s.", conf)
	if sg.Owner != "" {
		fmt.Fprintf(&b, " Owner of the affected service per trace spans: %s.", sg.Owner)
	}
	if sg.SelfHealOwned && sg.SelfHealObserved {
		fmt.Fprintf(&b, " Controller %s (self-heal) owns this path and is observed reverting changes; automatic rollback would fight it.", sg.Controller)
	}
	if len(sg.Unknowns) > 0 {
		b.WriteString(" Unknown: " + strings.Join(sg.Unknowns, "; ") + ".")
	}
	return b.String()
}

// changeTimes renders the separately recorded commit, merge and sync times (errata 10).
// A missing time is stated as not recorded rather than assumed equal to the commit time.
func changeTimes(c AttrChange) string {
	f := func(t time.Time) string {
		if t.IsZero() {
			return "not recorded"
		}
		return t.UTC().Format(time.RFC3339)
	}
	if c.MergedAt.IsZero() && c.SyncedAt.IsZero() {
		return ""
	}
	return fmt.Sprintf("; committed %s, merged %s, synced %s", f(c.At), f(c.MergedAt), f(c.SyncedAt))
}
