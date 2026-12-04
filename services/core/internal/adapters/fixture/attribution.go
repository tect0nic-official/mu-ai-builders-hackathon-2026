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
	ID            string    `json:"id"`
	Timestamp     time.Time `json:"timestamp"`
	Service       string    `json:"service"`
	Level         string    `json:"level"`
	Message       string    `json:"message"`
	TraceID       string    `json:"trace_id"`
	ResponseFlags string    `json:"response_flags"`
	Cluster       string    `json:"upstream_cluster"`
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
		in.Logs = append(in.Logs, domain.AttrLog{ID: l.ID, Service: l.Service, Level: l.Level, Message: l.Message, TraceID: l.TraceID, Flags: l.ResponseFlags, Cluster: l.Cluster, At: l.Timestamp})
	}
	for _, sp := range s.Spans {
		in.Spans = append(in.Spans, domain.AttrSpan{ID: sp.ID, TraceID: sp.TraceID, Service: sp.Service, Kind: sp.Kind, Status: sp.Status, Attrs: attrStr(sp.Attributes)})
	}
	for _, r := range s.Revisions {
		in.Changes = append(in.Changes, domain.AttrChange{
			ID: r.ID, Source: "git", Repo: r.Repository, Path: r.Path, ObjectKind: r.ObjectKind, ObjectName: r.ObjectName,
			Field: r.Field, Previous: r.PreviousValue, Current: r.CurrentValue, Commit: r.CommitSHA, Author: r.Author,
			Message: r.Message, At: r.CommittedAt, MergedAt: r.MergedAt, SyncedAt: r.SyncedAt, IsEmergency: r.IsEmergency,
		})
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
	ID       string          `json:"scenario"`
	Title    string          `json:"title"`
	Window   Window          `json:"window"`
	Context  json.RawMessage `json:"context"`
	Counters []advCounter    `json:"counters"`
	OTLP     struct {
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
	sc := &Scenario{ID: d.ID, Title: d.Title, Window: d.Window, Context: d.Context}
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
				for k, v := range otlpMap(r.Attrs) {
					if k == "upstream_cluster" {
						lr.Cluster, _ = v.(string)
					}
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
				sc.Spans = append(sc.Spans, SpanRecord{ID: fmt.Sprintf("SPN-%04d", n), TraceID: sp.TraceID, SpanID: sp.SpanID, ParentID: sp.Parent, Service: service, Kind: fmt.Sprint(sp.Kind), Status: st, Attributes: attrs})
			}
		}
	}
	for _, e := range d.Events {
		if e.Source != "git" || e.Field == "" {
			continue
		}
		dir, base := path.Split(e.Path)
		dir = strings.Trim(dir, "/")
		kind := kindByDir[dir]
		if kind == "" {
			kind = dir
		}
		sc.Revisions = append(sc.Revisions, Revision{
			ID: "EVT-" + e.SHA, Repository: e.Repo, Path: e.Path, ObjectKind: kind,
			ObjectName: strings.TrimSuffix(base, path.Ext(base)), Field: e.Field,
			PreviousValue: e.Prev, CurrentValue: e.Cur, CommitSHA: e.SHA, Author: e.Author,
			CommittedAt: e.At, Message: e.Msg, IsEmergency: e.Emerg,
		})
	}
	return sc, nil
}
