package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// LiveScenarioID is the one scenario id whose evidence is ingested from the request body.
const LiveScenarioID = "Kolapata"

const (
	maxIngestRows    = 200000
	maxIngestChanges = 1000
	maxIngestLogs    = 5000
	maxIngestSvcs    = 500
)

// liveSource serves the latest ingested live scenario for LiveScenarioID from the shared
// store (so every API and worker pod sees it) and delegates every other id, plus
// Services/Revisions, to the wrapped source. A parsed copy is cached per document.
type liveSource struct {
	ports.ScenarioSource
	store ports.Store
	mu    sync.Mutex
	doc   []byte
	sc    *ports.Scenario
}

func (l *liveSource) Scenario(ctx context.Context, id string) (*ports.Scenario, error) {
	if id == LiveScenarioID {
		doc, err := l.store.GetLiveScenario(ctx, id)
		if err == nil {
			if sc, perr := l.parsed(doc); perr == nil {
				return sc, nil
			}
		}
	}
	return l.ScenarioSource.Scenario(ctx, id)
}

func (l *liveSource) parsed(doc []byte) (*ports.Scenario, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.sc != nil && bytes.Equal(l.doc, doc) {
		return l.sc, nil
	}
	sc, err := parseLive(doc)
	if err != nil {
		return nil, err
	}
	l.doc, l.sc = append([]byte(nil), doc...), sc
	return sc, nil
}

type liveBody struct {
	Title  string `json:"title"`
	Window struct {
		Start string `json:"start"`
		End   string `json:"end"`
	} `json:"window"`
	Context struct {
		EdgePath     any    `json:"edge_path"`
		DecisionTime string `json:"decision_time"`
		Services     []struct {
			ID       string `json:"id"`
			Owner    string `json:"owner"`
			EdgePath any    `json:"edge_path"`
		} `json:"services"`
	} `json:"context"`
	Requests struct {
		Columns []string              `json:"columns"`
		Rows    []([]json.RawMessage) `json:"rows"`
	} `json:"request_observations"`
	Revisions []struct {
		ID          string `json:"id"`
		Repository  string `json:"repository"`
		Path        string `json:"path"`
		ObjectKind  string `json:"object_kind"`
		ObjectName  string `json:"object_name"`
		Field       string `json:"field"`
		Previous    string `json:"previous_value"`
		Current     string `json:"current_value"`
		CommitSHA   string `json:"commit_sha"`
		Author      string `json:"author"`
		CommittedAt string `json:"committed_at"`
		Message     string `json:"message"`
		IsEmergency bool   `json:"is_emergency"`
		MergedAt    string `json:"merged_at"`
		SyncedAt    string `json:"synced_at"`
		Source      string `json:"source"`
	} `json:"config_revisions"`
}

func bad(field, msg string) error {
	return &domain.ValidationError{Fields: map[string]string{field: msg}}
}

func ts(field, v string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, v)
	if err != nil {
		return time.Time{}, bad(field, "must be RFC3339")
	}
	return t, nil
}

func optTS(v string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, v)
	return t
}

// parseLive maps an untrusted Kolapata compact fixture into a Scenario. Nothing in the
// body is executed; fields are only copied and bounded.
func parseLive(body []byte) (*ports.Scenario, error) {
	var b liveBody
	if err := json.NewDecoder(bytes.NewReader(body)).Decode(&b); err != nil {
		return nil, bad("body", "must be a Kolapata JSON fixture: "+err.Error())
	}
	start, err := ts("window.start", b.Window.Start)
	if err != nil {
		return nil, err
	}
	end, err := ts("window.end", b.Window.End)
	if err != nil {
		return nil, err
	}
	if !end.After(start) {
		return nil, bad("window", "end must be after start")
	}
	if len(b.Requests.Rows) == 0 {
		return nil, bad("request_observations", "no rows")
	}
	if len(b.Requests.Rows) > maxIngestRows {
		return nil, bad("request_observations", fmt.Sprintf("too many rows (max %d)", maxIngestRows))
	}
	if len(b.Revisions) > maxIngestChanges {
		return nil, bad("config_revisions", fmt.Sprintf("too many revisions (max %d)", maxIngestChanges))
	}
	col := map[string]int{}
	for i, c := range b.Requests.Columns {
		col[c] = i
	}
	for _, need := range []string{"timestamp", "route", "service", "outcome"} {
		if _, ok := col[need]; !ok {
			return nil, bad("request_observations.columns", "missing column "+need)
		}
	}
	str := func(row []json.RawMessage, name string) string {
		i, ok := col[name]
		if !ok || i >= len(row) {
			return ""
		}
		var s string
		_ = json.Unmarshal(row[i], &s)
		return s
	}
	num := func(row []json.RawMessage, name string) int32 {
		i, ok := col[name]
		if !ok || i >= len(row) {
			return 0
		}
		var f float64
		if json.Unmarshal(row[i], &f) != nil || f < 0 || f > 1<<30 {
			return 0
		}
		return int32(f)
	}
	flag := func(row []json.RawMessage, name string) bool {
		i, ok := col[name]
		if !ok || i >= len(row) {
			return false
		}
		var v bool
		_ = json.Unmarshal(row[i], &v)
		return v
	}
	obs := make([]domain.Observation, 0, len(b.Requests.Rows))
	for n, row := range b.Requests.Rows {
		t, err := time.Parse(time.RFC3339Nano, str(row, "timestamp"))
		if err != nil {
			return nil, bad("request_observations.rows", fmt.Sprintf("row %d: bad timestamp", n))
		}
		off := int32(t.Sub(start) / time.Second)
		if off < 0 {
			off = 0
		}
		obs = append(obs, domain.Observation{OffsetSec: off, Route: str(row, "route"), Service: str(row, "service"),
			Error: str(row, "outcome") == "error", Attempt: num(row, "attempt_number"), Canary: flag(row, "is_canary"),
			MeshRejected: flag(row, "mesh_rejected"), LatencyMs: num(row, "latency_ms")})
	}
	decision := optTS(b.Context.DecisionTime)
	if decision.IsZero() {
		decision = end
	}
	sc := &ports.Scenario{ID: LiveScenarioID, Title: b.Title, WindowStart: start, WindowEnd: end, DecisionTime: decision, Observations: obs}
	if sc.Title == "" {
		sc.Title = "Kolapata live ingest"
	}
	edge, _ := b.Context.EdgePath.(string)
	for i, sv := range b.Context.Services {
		if i >= maxIngestSvcs {
			break
		}
		onEdge := sv.ID != "" && sv.ID == edge
		if v, ok := sv.EdgePath.(bool); ok {
			onEdge = v
		} else if s, ok := sv.EdgePath.(string); ok && s != "" {
			onEdge = true
		}
		sc.Services = append(sc.Services, ports.ServiceInfo{Name: sv.ID, OwnerTeam: sv.Owner, EdgePath: onEdge})
	}
	for _, r := range b.Revisions {
		id := r.CommitSHA
		if id == "" {
			id = r.ID
		}
		src := r.Source
		switch src {
		case "git", "gitops", "k8s_audit", "feature_flag":
		default:
			src = "git"
		}
		sc.Changes = append(sc.Changes, ports.Change{ID: id, Source: src, Repository: r.Repository, Path: r.Path, ObjectKind: r.ObjectKind,
			ObjectName: r.ObjectName, Field: r.Field, PreviousValue: r.Previous, CurrentValue: r.Current, Author: r.Author, Message: r.Message,
			At: optTS(r.CommittedAt), MergedAt: optTS(r.MergedAt), SyncedAt: optTS(r.SyncedAt), IsEmergency: r.IsEmergency, IsHuman: strings.Contains(r.Author, "@")})
	}
	return sc, nil
}

// IngestScenario maps a posted Kolapata telemetry fixture to a scenario, persists the
// raw document in the shared store (so every pod resolves it) and runs
// the normal detect/measure/ladder/blast pipeline.
func (s *Service) IngestScenario(ctx context.Context, a Actor, key string, body []byte) (Result, error) {
	if _, ok := s.d.Scenarios.(*liveSource); !ok {
		return Result{}, bad("scenario", "live ingestion unavailable")
	}
	if _, err := parseLive(body); err != nil {
		return Result{}, err
	}
	if err := s.d.Store.PutLiveScenario(ctx, LiveScenarioID, body); err != nil {
		return Result{}, err
	}
	return s.RunScenario(ctx, a, key, LiveScenarioID)
}
