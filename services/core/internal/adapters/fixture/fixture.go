// Package fixture loads organizer scenario fixtures (compact columns+rows form)
// into domain observations. It is an adapter: it may use encoding/json freely.
package fixture

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

type Window struct {
	Start             time.Time `json:"start"`
	End               time.Time `json:"end"`
	RequestsPerSecond float64   `json:"requests_per_second"`
	StepSeconds       int       `json:"step_seconds"`
}

type Metric struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Labels      map[string]string `json:"labels"`
	WindowStart time.Time         `json:"window_start"`
	WindowEnd   time.Time         `json:"window_end"`
	Value       float64           `json:"value"`
}

type Revision struct {
	ID            string    `json:"id"`
	Repository    string    `json:"repository"`
	Path          string    `json:"path"`
	ObjectKind    string    `json:"object_kind"`
	ObjectName    string    `json:"object_name"`
	Field         string    `json:"field"`
	PreviousValue string    `json:"previous_value"`
	CurrentValue  string    `json:"current_value"`
	CommitSHA     string    `json:"commit_sha"`
	Author        string    `json:"author"`
	CommittedAt   time.Time `json:"committed_at"`
	Message       string    `json:"message"`
	IsEmergency   bool      `json:"is_emergency"`
	MergedAt      time.Time `json:"merged_at"`
	SyncedAt      time.Time `json:"synced_at"`
	Source        string    `json:"source,omitempty"` // git|gitops|k8s_audit|feature_flag
	MergedBy      string    `json:"merged_by,omitempty"`
	Verb          string    `json:"verb,omitempty"`
	Unsigned      bool      `json:"unsigned,omitempty"`
}

type Scenario struct {
	ID           string          `json:"scenario"`
	Title        string          `json:"title"`
	Window       Window          `json:"window"`
	Context      json.RawMessage `json:"context"`
	Corrections  []string        `json:"corrections"`
	sources      []string
	onset        time.Time
	Observations []domain.Observation   `json:"-"`
	Metrics      []Metric               `json:"metric_series"`
	Revisions    []Revision             `json:"config_revisions"`
	Logs         []LogRecord            `json:"log_lines"`
	Spans        []SpanRecord           `json:"trace_spans"`
	Counters     []domain.CounterSeries `json:"-"` // Part II 1-minute counters
	// ReasoningAdapter forces the reasoning adapter for this fixture scenario only (scenario R: "fault").
	ReasoningAdapter string `json:"-"`
}

// MetricValue returns the first metric called name whose labels contain all of want.
func (s *Scenario) MetricValue(name string, want map[string]string) (float64, bool) {
	for _, m := range s.Metrics {
		if m.Name != name {
			continue
		}
		ok := true
		for k, v := range want {
			if m.Labels[k] != v {
				ok = false
				break
			}
		}
		if ok {
			return m.Value, true
		}
	}
	return 0, false
}

// RequestID derives the REQ-%05d id for row index i (0-based).
func RequestID(i int) string { return fmt.Sprintf("REQ-%05d", i+1) }

// LoadFile loads one compact scenario file.
func LoadFile(path string) (*Scenario, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return Load(f)
}

// Load streams a compact scenario from r. Rows are decoded one at a time.
func Load(r io.Reader) (*Scenario, error) {
	dec := json.NewDecoder(bufio.NewReaderSize(r, 1<<16))
	if err := expectDelim(dec, '{'); err != nil {
		return nil, err
	}
	sc := &Scenario{}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, _ := kt.(string)
		switch key {
		case "scenario":
			err = dec.Decode(&sc.ID)
		case "title":
			err = dec.Decode(&sc.Title)
		case "window":
			err = dec.Decode(&sc.Window)
		case "corrections":
			err = dec.Decode(&sc.Corrections)
		case "context":
			err = dec.Decode(&sc.Context)
		case "metric_series":
			err = dec.Decode(&sc.Metrics)
		case "config_revisions":
			err = dec.Decode(&sc.Revisions)
		case "log_lines":
			err = dec.Decode(&sc.Logs)
		case "trace_spans":
			err = dec.Decode(&sc.Spans)
		case "request_observations":
			sc.Observations, err = decodeObservations(dec)
		default:
			var skip json.RawMessage
			err = dec.Decode(&skip)
		}
		if err != nil {
			return nil, fmt.Errorf("fixture key %q: %w", key, err)
		}
	}
	if err := expectDelim(dec, '}'); err != nil {
		return nil, err
	}
	return sc, nil
}

func expectDelim(dec *json.Decoder, want json.Delim) error {
	t, err := dec.Token()
	if err != nil {
		return err
	}
	if d, ok := t.(json.Delim); !ok || d != want {
		return fmt.Errorf("expected %q, got %v", want, t)
	}
	return nil
}

type colIdx struct{ ts, route, svc, outcome, attempt, canary, mesh, latency int }

func decodeObservations(dec *json.Decoder) ([]domain.Observation, error) {
	if err := expectDelim(dec, '{'); err != nil {
		return nil, err
	}
	var cols []string
	var out []domain.Observation
	ci := colIdx{-1, -1, -1, -1, -1, -1, -1, -1}
	intern := map[string]string{}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, err
		}
		switch kt.(string) {
		case "columns":
			if err := dec.Decode(&cols); err != nil {
				return nil, err
			}
			for i, c := range cols {
				switch c {
				case "timestamp":
					ci.ts = i
				case "route":
					ci.route = i
				case "service":
					ci.svc = i
				case "outcome":
					ci.outcome = i
				case "attempt_number":
					ci.attempt = i
				case "is_canary":
					ci.canary = i
				case "mesh_rejected":
					ci.mesh = i
				case "latency_ms":
					ci.latency = i
				}
			}
			if ci.ts < 0 || ci.outcome < 0 {
				return nil, errors.New("columns must include timestamp and outcome")
			}
		case "rows":
			if cols == nil {
				return nil, errors.New("rows before columns")
			}
			if err := expectDelim(dec, '['); err != nil {
				return nil, err
			}
			out = make([]domain.Observation, 0, 32768)
			row := make([]any, 0, len(cols))
			for n := 0; dec.More(); n++ {
				if err := expectDelim(dec, '['); err != nil {
					return nil, fmt.Errorf("row %d: %w", n, err)
				}
				row = row[:0]
				for dec.More() {
					t, err := dec.Token()
					if err != nil {
						return nil, fmt.Errorf("row %d: %w", n, err)
					}
					row = append(row, t)
				}
				if err := expectDelim(dec, ']'); err != nil {
					return nil, err
				}
				o, err := toObservation(row, ci, len(cols), intern)
				if err != nil {
					return nil, fmt.Errorf("row %d (%s): %w", n, RequestID(n), err)
				}
				out = append(out, o)
			}
			if err := expectDelim(dec, ']'); err != nil {
				return nil, err
			}
		default:
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return nil, err
			}
		}
	}
	return out, expectDelim(dec, '}')
}

func num(v any) (int32, bool) {
	f, ok := v.(float64)
	if !ok || f != float64(int32(f)) {
		return 0, false
	}
	return int32(f), true
}

func toObservation(row []any, ci colIdx, ncols int, intern map[string]string) (domain.Observation, error) {
	var o domain.Observation
	if len(row) != ncols {
		return o, fmt.Errorf("has %d cells, want %d", len(row), ncols)
	}
	var ok bool
	if o.OffsetSec, ok = num(row[ci.ts]); !ok || o.OffsetSec < 0 {
		return o, errors.New("bad timestamp")
	}
	s, ok := row[ci.outcome].(string)
	if !ok {
		return o, errors.New("bad outcome")
	}
	switch strings.ToLower(s) {
	case "error":
		o.Error = true
	case "success":
	default:
		return o, fmt.Errorf("unknown outcome %q", s)
	}
	str := func(i int) (string, error) {
		if i < 0 {
			return "", nil
		}
		v, ok := row[i].(string)
		if !ok {
			return "", errors.New("expected string cell")
		}
		if c, ok := intern[v]; ok {
			return c, nil
		}
		intern[v] = v
		return v, nil
	}
	var err error
	if o.Route, err = str(ci.route); err != nil {
		return o, err
	}
	if o.Service, err = str(ci.svc); err != nil {
		return o, err
	}
	o.Attempt = 1
	if ci.attempt >= 0 {
		if o.Attempt, ok = num(row[ci.attempt]); !ok || o.Attempt < 1 {
			return o, errors.New("bad attempt_number")
		}
	}
	boolean := func(i int) (bool, error) {
		if i < 0 {
			return false, nil
		}
		b, ok := row[i].(bool)
		if !ok {
			return false, errors.New("expected bool cell")
		}
		return b, nil
	}
	if o.Canary, err = boolean(ci.canary); err != nil {
		return o, err
	}
	if o.MeshRejected, err = boolean(ci.mesh); err != nil {
		return o, err
	}
	if ci.latency >= 0 {
		if o.LatencyMs, ok = num(row[ci.latency]); !ok {
			return o, errors.New("bad latency_ms")
		}
	}
	return o, nil
}
