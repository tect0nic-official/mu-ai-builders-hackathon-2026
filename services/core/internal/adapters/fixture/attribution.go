package fixture

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"strings"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

// LogRecord is one fixture log line (compact Part I form).
type LogRecord struct {
	ID            string         `json:"id"`
	Timestamp     time.Time      `json:"timestamp"`
	Service       string         `json:"service"`
	Level         string         `json:"level"`
	Message       string         `json:"message"`
	TraceID       string         `json:"trace_id"`
	ResponseFlags string         `json:"response_flags"`
	Cluster       string         `json:"upstream_cluster"`
	Attributes    map[string]any `json:"attributes,omitempty"`
}

// SpanRecord is one fixture trace span.
type SpanRecord struct {
	ID         string         `json:"id"`
	TraceID    string         `json:"trace_id"`
	SpanID     string         `json:"span_id"`
	ParentID   string         `json:"parent_span_id"`
	Service    string         `json:"service"`
	Kind       string         `json:"span_kind"`
	Status     string         `json:"status_code"`
	Attributes map[string]any `json:"attributes"`
	At         time.Time      `json:"at,omitempty"`
}

type ctxFacts struct {
	Services []struct {
		ID    string `json:"id"`
		Owner string `json:"owner"`
	} `json:"services"`
	EmergencyPattern string   `json:"declared_emergency_pattern"`
	DecisionTime     string   `json:"decision_time"`
	HumanPrincipals  []string `json:"human_principals"`
	Controllers      []struct {
		Name     string `json:"name"`
		Path     string `json:"path"`
		SelfHeal bool   `json:"self_heal"`
	} `json:"controllers"`
	Canary []struct {
		Route  string `json:"route"`
		Subset string `json:"subset"`
	} `json:"active_canary_routes"`
}

func attrStr(m map[string]any) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		switch t := v.(type) {
		case string:
			out[k] = t
		case float64:
			out[k] = fmt.Sprintf("%g", t)
		case bool:
			out[k] = fmt.Sprint(t)
		}
	}
	return out
}

// AttributionInput normalises the scenario into the domain's attribution input.
// pol supplies the human-change hold, emergency pattern and controller ownership
// from configuration; scenario context adds to them.
func (s *Scenario) AttributionInput(service string, pol domain.SafetyPolicy) domain.AttributionInput {
	var cf ctxFacts
	if len(s.Context) > 0 {
		_ = json.Unmarshal(s.Context, &cf)
	}
	in := domain.AttributionInput{
		Service: service, DecisionTime: s.Window.End, HumanHold: pol.HumanChangeHold,
		EmergencyPattern: pol.EmergencyPattern, HumanPrincipals: cf.HumanPrincipals,
		Controllers: append([]domain.Controller(nil), pol.Controllers...),
		Owners:      map[string]string{},
	}
	if cf.EmergencyPattern != "" {
		in.EmergencyPattern = cf.EmergencyPattern
	}
	if t, err := time.Parse(time.RFC3339, cf.DecisionTime); err == nil {
		in.DecisionTime = t
	}
	for _, sv := range cf.Services {
		in.Owners[sv.ID] = sv.Owner
	}
	for _, c := range cf.Controllers {
		in.Controllers = append(in.Controllers, domain.Controller{Name: c.Name, Path: c.Path, SelfHeal: c.SelfHeal})
	}
	for _, c := range cf.Canary {
		in.CanaryRoutes = append(in.CanaryRoutes, c.Route, c.Subset)
	}
	for _, m := range s.Metrics {
		in.Metrics = append(in.Metrics, domain.AttrMetric{ID: m.ID, Name: m.Name, Labels: m.Labels, Value: m.Value})
	}
	for _, l := range s.Logs {
		in.Logs = append(in.Logs, domain.AttrLog{ID: l.ID, Service: l.Service, Level: l.Level, Message: l.Message, TraceID: l.TraceID, Flags: l.ResponseFlags, Cluster: l.Cluster, At: l.Timestamp, Attrs: attrStr(l.Attributes)})
	}
	for _, sp := range s.Spans {
		in.Spans = append(in.Spans, domain.AttrSpan{ID: sp.ID, TraceID: sp.TraceID, Service: sp.Service, Kind: sp.Kind, Status: sp.Status, Attrs: attrStr(sp.Attributes)})
	}
	for _, r := range s.Revisions {
		in.Changes = append(in.Changes, domain.AttrChange{
			ID: r.ID, Source: revSource(r), Repo: r.Repository, Path: r.Path, ObjectKind: r.ObjectKind, ObjectName: r.ObjectName,
			Field: r.Field, Previous: r.PreviousValue, Current: r.CurrentValue, Commit: r.CommitSHA, Author: r.Author,
			Message: r.Message, At: r.CommittedAt, MergedAt: r.MergedAt, SyncedAt: r.SyncedAt, IsEmergency: r.IsEmergency,
			MergedBy: r.MergedBy, Verb: r.Verb, ReadOnly: readOnlyVerb(r.Verb), Unsigned: r.Unsigned,
		})
	}
	in.DataGaps = scrapeGaps(s.Counters)
	if len(s.sources) > 0 {
		in.Sources = append([]string(nil), s.sources...)
		in.OnsetAt = s.onset
		in.ContenderWindow = pol.ContenderWindow
	}
	return in
}

// ---- advanced (Part II) format -------------------------------------------

type advCounter struct {
	Name   string            `json:"name"`
	Labels map[string]string `json:"labels"`
	Values []*float64        `json:"values"`
	Type   string            `json:"type"`
}

type advEvent struct {
	Source string    `json:"source"`
	At     time.Time `json:"at"`
	Repo   string    `json:"repo"`
	SHA    string    `json:"sha"`
	Author string    `json:"author"`
	Path   string    `json:"path"`
	Field  string    `json:"field"`
	Prev   string    `json:"previous"`
	Cur    string    `json:"current"`
	Msg    string    `json:"message"`
	Emerg  bool      `json:"is_emergency"`

	MergedBy    string `json:"merged_by"`
	Signed      *bool  `json:"signed"`
	Controller  string `json:"controller"`
	App         string `json:"app"`
	Event       string `json:"event"`
	Revision    string `json:"revision"`
	Image       string `json:"image"`
	InitiatedBy string `json:"initiated_by"`
	Result      string `json:"result"`
	Provider    string `json:"provider"`
	Flag        string `json:"flag"`
	Actor       string `json:"actor"`
	Verb        string `json:"verb"`
	Resource    string `json:"resource"`
	User        string `json:"user"`
	UserAgent   string `json:"user_agent"`
	Value       string `json:"value"`
	Note        string `json:"note"`
}

// allSources are the change sources every advanced scenario is searched across.
var allSources = []string{"git", "gitops", "k8s_audit", "feature_flag"}

func readOnlyVerb(v string) bool { return v == "get" || v == "list" || v == "watch" }

func capFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// revisionOf maps one change event, whatever its source, to a Revision.
func revisionOf(e advEvent, n int) (Revision, bool) {
	r := Revision{Source: e.Source, CommittedAt: e.At, Message: e.Msg}
	switch e.Source {
	case "git":
		dir, base := path.Split(e.Path)
		dir = strings.Trim(dir, "/")
		kind := kindByDir[dir]
		if kind == "" {
			kind = dir
		}
		r.ID, r.Repository, r.Path, r.ObjectKind = "EVT-"+e.SHA, e.Repo, e.Path, kind
		r.ObjectName, r.Field = strings.TrimSuffix(base, path.Ext(base)), e.Field
		r.PreviousValue, r.CurrentValue, r.CommitSHA, r.Author = e.Prev, e.Cur, e.SHA, e.Author
		r.IsEmergency, r.MergedBy = e.Emerg, e.MergedBy
		r.Unsigned = e.Signed != nil && !*e.Signed
	case "gitops":
		r.ID = fmt.Sprintf("EVT-gitops-%d", n)
		r.Repository, r.Path, r.ObjectKind, r.ObjectName = e.Controller, e.Controller+"/"+e.App, "Application", e.App
		r.Field, r.CurrentValue, r.CommitSHA = "revision", e.Revision, e.Revision
		if e.Image != "" {
			r.Field, r.CurrentValue = "image", e.Image
		}
		r.Author = e.Controller
		if r.Author == "" {
			r.Author = e.InitiatedBy
		}
		r.Message = strings.TrimSpace(e.Event + " " + e.InitiatedBy + " " + e.Result)
	case "k8s_audit":
		r.ID = fmt.Sprintf("EVT-k8s-%d", n)
		kind, name, _ := strings.Cut(e.Resource, "/")
		if k := kindByDir[strings.ToLower(kind)+"s"]; k != "" {
			kind = k
		} else {
			kind = capFirst(kind)
		}
		r.ObjectKind, r.ObjectName, r.Field, r.PreviousValue = kind, name, e.Field, e.Prev
		r.CurrentValue = firstOf(e.Value, e.Cur)
		r.Author, r.Verb = e.User, e.Verb
		r.Message = strings.TrimSpace(e.Verb + " " + e.UserAgent + " " + e.Note)
	case "feature_flag":
		r.ID = fmt.Sprintf("EVT-flag-%d", n)
		r.Repository, r.ObjectKind, r.ObjectName, r.Field = e.Provider, "FeatureFlag", e.Flag, "state"
		r.PreviousValue, r.CurrentValue, r.Author = e.Prev, e.Cur, e.Actor
	default:
		return r, false
	}
	return r, true
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// onsetOf finds the first sample at which the dominant 5xx/429 series that was flat
// for the first half of the window starts to grow (baseline noise is ignored).
func onsetOf(cs []domain.CounterSeries, start time.Time, step time.Duration) time.Time {
	best, bestTotal := -1, 0.0
	for _, c := range cs {
		code := c.Labels["response_code"]
		if c.Name != "istio_requests_total" || (code != "429" && (len(code) != 3 || code[0] != '5')) {
			continue
		}
		first, prev, total, ups := -1, (*float64)(nil), 0.0, 0
		for i, v := range c.Values {
			if v == nil {
				continue
			}
			if prev != nil && *v > *prev {
				if first < 0 {
					first = i
				}
				total += *v - *prev
				ups++
			}
			prev = v
		}
		if first < 0 || first < len(c.Values)/2 || ups < (len(c.Values)-first)/2 { // sustained growth only
			continue
		}
		if total > bestTotal {
			best, bestTotal = first, total // the dominant new error series sets onset
		}
	}
	if best < 0 || step <= 0 {
		return time.Time{}
	}
	return start.Add(time.Duration(best) * step)
}

type otlpAttr struct {
	Key   string `json:"key"`
	Value struct {
		S string   `json:"stringValue"`
		I string   `json:"intValue"`
		B *bool    `json:"boolValue"`
		D *float64 `json:"doubleValue"`
	} `json:"value"`
}

func otlpMap(as []otlpAttr) map[string]any {
	m := map[string]any{}
	for _, a := range as {
		switch {
		case a.Value.S != "":
			m[a.Key] = a.Value.S
		case a.Value.I != "":
			m[a.Key] = a.Value.I
		}
	}
	return m
}

type otlpResource struct {
	Resource struct {
		Attributes []otlpAttr `json:"attributes"`
	} `json:"resource"`
}

type advDoc struct {
	ID        string          `json:"scenario"`
	Title     string          `json:"title"`
	Window    Window          `json:"window"`
	Context   json.RawMessage `json:"context"`
	Reasoning string          `json:"reasoning_adapter"`
	Counters  []advCounter    `json:"counters"`
	OTLP      struct {
		Traces struct {
			ResourceSpans []struct {
				otlpResource
				ScopeSpans []struct {
					Spans []struct {
						TraceID string `json:"traceId"`
						SpanID  string `json:"spanId"`
						Parent  string `json:"parentSpanId"`
						Kind    int    `json:"kind"`
						Status  struct {
							Code int `json:"code"`
						} `json:"status"`
						Start string     `json:"startTimeUnixNano"`
						Name  string     `json:"name"`
						Attrs []otlpAttr `json:"attributes"`
					} `json:"spans"`
				} `json:"scopeSpans"`
			} `json:"resourceSpans"`
		} `json:"traces"`
		Logs struct {
			ResourceLogs []struct {
				otlpResource
				ScopeLogs []struct {
					LogRecords []struct {
						Nano string `json:"timeUnixNano"`
						Sev  string `json:"severityText"`
						Body struct {
							S string `json:"stringValue"`
						} `json:"body"`
						Attrs []otlpAttr `json:"attributes"`
						Trace string     `json:"traceId"`
					} `json:"logRecords"`
				} `json:"scopeLogs"`
			} `json:"resourceLogs"`
		} `json:"logs"`
	} `json:"otlp"`
	Events []advEvent `json:"change_events"`
}

var kindByDir = map[string]string{
	"destinationrules": "DestinationRule", "virtualservices": "VirtualService",
	"envoyfilters": "EnvoyFilter", "gateways": "Gateway", "peerauthentications": "PeerAuthentication",
}

// LoadAdvancedFile loads a Part II scenario into the same Scenario shape.
// Counters become window-delta metrics over the last `points` samples (gauges
// keep their last value); change events with a field become revisions.
func LoadAdvancedFile(file string, points int) (*Scenario, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var d advDoc
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, err
	}
	if points < 1 {
		points = 5
	}
	sc := &Scenario{ID: d.ID, Title: d.Title, Window: d.Window, Context: d.Context, ReasoningAdapter: d.Reasoning}
	for _, c := range d.Counters {
		sc.Counters = append(sc.Counters, domain.CounterSeries{Name: c.Name, Labels: c.Labels, Values: c.Values, Gauge: c.Type == "gauge"})
	}
	for i, c := range d.Counters {
		var last, first *float64
		n := 0
		for j := len(c.Values) - 1; j >= 0 && n <= points; j-- {
			if c.Values[j] == nil {
				continue
			}
			if last == nil {
				last = c.Values[j]
			}
			first = c.Values[j]
			n++
		}
		if last == nil {
			continue
		}
		v := *last
		if c.Type != "gauge" && first != nil && v >= *first {
			v -= *first
		}
		sc.Metrics = append(sc.Metrics, Metric{ID: fmt.Sprintf("CTR-%02d", i+1), Name: c.Name, Labels: c.Labels, WindowEnd: d.Window.End, Value: v})
	}
	n := 0
	for _, rl := range d.OTLP.Logs.ResourceLogs {
		svc := fmt.Sprint(otlpMap(rl.Resource.Attributes)["service.name"])
		for _, sl := range rl.ScopeLogs {
			for _, r := range sl.LogRecords {
				n++
				var ns int64
				if _, err := fmt.Sscan(r.Nano, &ns); err != nil {
					return nil, err
				}
				at := time.Unix(0, ns).UTC()
				lr := LogRecord{ID: fmt.Sprintf("LOG-%04d", n), Timestamp: at, Service: svc, Level: strings.ToLower(r.Sev), Message: r.Body.S, TraceID: r.Trace}
				if strings.Contains(r.Body.S, "reset reason: overflow") {
					lr.ResponseFlags = "UO"
				}
				lr.Attributes = otlpMap(r.Attrs)
				if v, ok := lr.Attributes["upstream_cluster"].(string); ok {
					lr.Cluster = v
				}
				sc.Logs = append(sc.Logs, lr)
			}
		}
	}
	n = 0
	for _, rs := range d.OTLP.Traces.ResourceSpans {
		svc := fmt.Sprint(otlpMap(rs.Resource.Attributes)["service.name"])
		for _, ss := range rs.ScopeSpans {
			for _, sp := range ss.Spans {
				n++
				st := "OK"
				if sp.Status.Code == 2 {
					st = "ERROR"
				}
				attrs := otlpMap(sp.Attrs)
				service := svc
				if sp.Kind == 3 {
					attrs["name"] = sp.Name
				}
				var at time.Time
				var sn int64
				if _, err := fmt.Sscan(sp.Start, &sn); err == nil && sn > 0 {
					at = time.Unix(0, sn).UTC()
				}
				sc.Spans = append(sc.Spans, SpanRecord{At: at, ID: fmt.Sprintf("SPN-%04d", n), TraceID: sp.TraceID, SpanID: sp.SpanID, ParentID: sp.Parent, Service: service, Kind: fmt.Sprint(sp.Kind), Status: st, Attributes: attrs})
			}
		}
	}
	for i, e := range d.Events {
		if r, ok := revisionOf(e, i+1); ok {
			sc.Revisions = append(sc.Revisions, r)
		}
	}
	sc.sources = append([]string(nil), allSources...)
	sc.onset = onsetOf(sc.Counters, d.Window.Start, time.Duration(d.Window.StepSeconds)*time.Second)
	return sc, nil
}

// scrapeGaps reports the longest run of null (missing) scrape points per scenario.
func scrapeGaps(cs []domain.CounterSeries) []string {
	most := 0
	for _, c := range cs {
		n := 0
		for _, v := range c.Values {
			if v == nil {
				n++
			}
		}
		if n > most {
			most = n
		}
	}
	if most == 0 {
		return nil
	}
	return []string{fmt.Sprintf("%d scrape sample(s) missing in the counter series", most)}
}
