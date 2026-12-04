package fixture_test

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/fixture"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/config"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

const (
	root         = "../../../../.."
	correctedDir = root + "/fixtures/corrected"
	acceptance   = root + "/testdata/acceptance/cases-part1.json"
	sloPath      = "../../../config/slo.yaml"
)

type userVisible struct {
	Errors    int64   `json:"errors"`
	Total     int64   `json:"total"`
	ErrorRate float64 `json:"error_rate"`
	BurnRate  float64 `json:"burn_rate"`
}

type caseT struct {
	ID          string             `json:"id"`
	Fixture     string             `json:"fixture"`
	Requests    int64              `json:"requests"`
	RawErrors   *int64             `json:"raw_errors"`
	Excluded    map[string]int64   `json:"excluded"`
	UserVisible *userVisible       `json:"user_visible"`
	Severity    string             `json:"severity"`
	Metrics     map[string]float64 `json:"metrics"`
	Corrected   *struct {
		Excluded          map[string]int64 `json:"excluded"`
		UserVisible       *userVisible     `json:"user_visible"`
		FailedAttemptRate float64          `json:"failed_attempt_rate"`
		LoadAmplification float64          `json:"load_amplification"`
	} `json:"corrected"`
}

func loadCases(t *testing.T) []caseT {
	t.Helper()
	b, err := os.ReadFile(acceptance)
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Objective float64 `json:"objective"`
		Cases     []caseT `json:"cases"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	return f.Cases
}

func sliInput(t *testing.T, sc *fixture.Scenario, objective float64) domain.SLIInput {
	t.Helper()
	slo, err := config.LoadSLO(sloPath)
	if err != nil {
		t.Fatal(err)
	}
	rules, err := slo.ExclusionRules()
	if err != nil {
		t.Fatal(err)
	}
	sv, _ := slo.Service("payments-api")
	if objective == 0 {
		objective = sv.Objective
	}
	return domain.SLIInput{Service: "payments-api", MeasuredAt: sv.MeasuredAt, Objective: objective,
		WindowStart: sc.Window.Start, WindowEnd: sc.Window.End, BudgetWindow: time.Duration(sv.WindowDays) * 24 * time.Hour,
		Rules: rules, Tiers: slo.Tiers(), Observations: sc.Observations}
}

func near(a, b, relTol, absTol float64) bool {
	return math.Abs(a-b) <= absTol+relTol*math.Abs(b)
}

func TestCorrectedScenariosMatchAcceptance(t *testing.T) {
	cases := loadCases(t)
	if len(cases) != 8 {
		t.Fatalf("expected 8 cases, got %d", len(cases))
	}
	files, _ := filepath.Glob(correctedDir + "/scenario-*.compact.json")
	if len(files) != len(cases) {
		t.Fatalf("%d fixtures vs %d cases", len(files), len(cases))
	}
	for _, c := range cases {
		t.Run(c.ID, func(t *testing.T) {
			sc, err := fixture.LoadFile(filepath.Join(correctedDir, c.Fixture))
			if err != nil {
				t.Fatal(err)
			}
			res, err := domain.ComputeSLI(sliInput(t, sc, 0))
			if err != nil {
				t.Fatal(err)
			}
			ind := res.Indicator
			if ind.RawRequests != c.Requests {
				t.Errorf("requests %d want %d", ind.RawRequests, c.Requests)
			}
			excluded, uv := c.Excluded, c.UserVisible
			if c.Corrected != nil {
				if c.Corrected.Excluded != nil {
					excluded = map[string]int64{}
					for k, v := range c.Excluded {
						excluded[k] = v
					}
					for k, v := range c.Corrected.Excluded {
						excluded[k] = v
					}
				}
				if c.Corrected.UserVisible != nil {
					uv = c.Corrected.UserVisible
				}
			}
			if c.RawErrors != nil && c.Corrected == nil && ind.RawErrors != *c.RawErrors {
				t.Errorf("raw errors %d want %d", ind.RawErrors, *c.RawErrors)
			}
			for _, ex := range ind.Exclusions {
				if want, ok := excluded[ex.ID]; ok && ex.Removed != want {
					t.Errorf("excluded[%s]=%d want %d", ex.ID, ex.Removed, want)
				}
			}
			if uv != nil {
				if ind.UserVisible.Errors != uv.Errors {
					t.Errorf("uv errors %d want %d", ind.UserVisible.Errors, uv.Errors)
				}
				if uv.Total != 0 && ind.UserVisible.Requests != uv.Total {
					t.Errorf("uv total %d want %d", ind.UserVisible.Requests, uv.Total)
				}
				if !near(ind.BurnRate, uv.BurnRate, 0.01, 0.01) {
					t.Errorf("burn %v want %v", ind.BurnRate, uv.BurnRate)
				}
				if uv.ErrorRate != 0 && !near(ind.UserVisible.ErrorRate, uv.ErrorRate, 0.01, 1e-6) {
					t.Errorf("rate %v want %v", ind.UserVisible.ErrorRate, uv.ErrorRate)
				}
			}
			// retry amplification from the fixture's own counters (corrected D).
			if c.Corrected != nil && c.Corrected.LoadAmplification != 0 {
				total, _ := sc.MetricValue("envoy_cluster_upstream_rq_total", nil)
				retry, _ := sc.MetricValue("envoy_cluster_upstream_rq_retry", nil)
				if got := domain.RetryAmplification(int64(total), int64(retry)); !near(got, c.Corrected.LoadAmplification, 0.005, 0) {
					t.Errorf("amplification %v want %v", got, c.Corrected.LoadAmplification)
				}
				if got := domain.FailedAttemptRate(ind.RawErrors, ind.RawRequests); !near(got, c.Corrected.FailedAttemptRate, 0.005, 0) {
					t.Errorf("failed attempt rate %v want %v", got, c.Corrected.FailedAttemptRate)
				}
			}
			// severity from measured impact.
			if c.Severity != "" {
				in := sliInput(t, sc, 0)
				in.LadderAssume = domain.AssumeSustained
				sres, _ := domain.ComputeSLI(in)
				si := domain.SeverityInput{Subset: c.ID == "E", UserVisible: ind.UserVisible.Errors > 0}
				if r, ok := domain.PageFiring(sres.Indicator.Ladder); ok {
					si.PageFiring, si.FiringTier, si.Threshold = true, r.Tier, r.Factor
				}
				sev := domain.ClassifySeverity(si)
				if string(sev) != c.Severity {
					t.Errorf("severity %s want %s", sev, c.Severity)
				}
			}
			// every window the fixture covers must produce finite numbers.
			for _, v := range []float64{ind.BurnRate, ind.BudgetConsumed, ind.RawErrorRate} {
				if math.IsNaN(v) || math.IsInf(v, 0) {
					t.Errorf("non finite %+v", ind)
				}
			}
			if l := ind.Ladder[0]; !l.InsufficientData || l.Firing {
				t.Errorf("5-minute fixture has no 1h window; ladder must flag insufficient data: %+v", l)
			}
		})
	}
}

func TestScenarioAEdgeBurnAndErrorRateWithoutRule(t *testing.T) {
	sc, err := fixture.LoadFile(filepath.Join(correctedDir, "scenario-B.compact.json"))
	if err != nil {
		t.Fatal(err)
	}
	res, _ := domain.ComputeSLI(sliInput(t, sc, 0))
	ex := res.Indicator.Exclusions[0]
	if ex.ID != "canary-route" || !near(ex.ErrorRateWithoutRule, 0.142, 1e-9, 0) {
		t.Fatalf("%+v", ex)
	}
	if res.Indicator.BurnRate >= 14.4 {
		t.Fatal("canary-only failure must not page")
	}
}

func TestObjectiveChangeRecomputes(t *testing.T) {
	sc, err := fixture.LoadFile(filepath.Join(correctedDir, "scenario-A.compact.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ obj, burn float64 }{{0.999, 142}, {0.99, 14.2}, {0.9, 1.42}} {
		res, err := domain.ComputeSLI(sliInput(t, sc, tc.obj))
		if err != nil {
			t.Fatal(err)
		}
		if !near(res.Indicator.BurnRate, tc.burn, 1e-9, 0) || res.Indicator.Objective != tc.obj {
			t.Errorf("obj %v burn %v want %v", tc.obj, res.Indicator.BurnRate, tc.burn)
		}
	}
	a, _ := domain.ComputeSLI(sliInput(t, sc, 0.999))
	b, _ := domain.ComputeSLI(sliInput(t, sc, 0.99))
	if !(a.Indicator.BudgetConsumed > b.Indicator.BudgetConsumed*9.9) {
		t.Errorf("budget must scale with 1/(1-objective): %v %v", a.Indicator.BudgetConsumed, b.Indicator.BudgetConsumed)
	}
}

func TestScenarioMetadataAndRevisions(t *testing.T) {
	sc, err := fixture.LoadFile(filepath.Join(correctedDir, "scenario-F.compact.json"))
	if err != nil {
		t.Fatal(err)
	}
	if sc.ID != "F" || sc.Window.End.Sub(sc.Window.Start) != 5*time.Minute || len(sc.Revisions) == 0 || len(sc.Metrics) == 0 {
		t.Fatalf("%+v", sc.Window)
	}
	if !strings.HasPrefix(sc.Revisions[len(sc.Revisions)-1].Message, "EMERGENCY-") {
		t.Fatal("scenario F carries the emergency revision")
	}
	if fixture.RequestID(0) != "REQ-00001" || fixture.RequestID(29999) != "REQ-30000" {
		t.Fatal("request id derivation")
	}
	if _, ok := sc.MetricValue("nope", nil); ok {
		t.Fatal("unknown metric")
	}
}

func TestLoadMalformed(t *testing.T) {
	hdr := `{"scenario":"X","request_observations":{"columns":["timestamp","route","service","outcome","attempt_number","is_canary","mesh_rejected","latency_ms"],"rows":`
	good := `[0,"/r","payments-api","success",1,false,false,3]`
	tests := []struct {
		name, in, wantErr string
	}{
		{"valid", hdr + `[` + good + `]}}`, ""},
		{"empty rows", hdr + `[]}}`, ""},
		{"no request_observations", `{"scenario":"X"}`, ""},
		{"empty input", ``, "EOF"},
		{"truncated", hdr + `[` + good, "end of"},
		{"not an object", `[]`, "expected"},
		{"short row", hdr + `[[0,"/r"]]}}`, "cells"},
		{"unknown outcome", hdr + `[[0,"/r","s","maybe",1,false,false,3]]}}`, "unknown outcome"},
		{"outcome wrong type", hdr + `[[0,"/r","s",5,1,false,false,3]]}}`, "outcome"},
		{"negative timestamp", hdr + `[[-1,"/r","s","error",1,false,false,3]]}}`, "timestamp"},
		{"fractional timestamp", hdr + `[[1.5,"/r","s","error",1,false,false,3]]}}`, "timestamp"},
		{"attempt zero", hdr + `[[0,"/r","s","error",0,false,false,3]]}}`, "attempt"},
		{"bool wrong type", hdr + `[[0,"/r","s","error",1,"yes",false,3]]}}`, "bool"},
		{"row not array", hdr + `[{"a":1}]}}`, "row 0"},
		{"rows before columns", `{"request_observations":{"rows":[]}}`, "before columns"},
		{"missing required columns", `{"request_observations":{"columns":["route"],"rows":[]}}`, "must include"},
		{"bad window", `{"window":{"start":"nope"}}`, "window"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := fixture.Load(strings.NewReader(tc.in))
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatal(err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Fatalf("err=%v want %q", err, tc.wantErr)
			}
		})
	}
}

func TestMalformedRowReportsRequestID(t *testing.T) {
	in := `{"request_observations":{"columns":["timestamp","outcome"],"rows":[[0,"success"],[1,"boom"]]}}`
	_, err := fixture.Load(strings.NewReader(in))
	if err == nil || !strings.Contains(err.Error(), "REQ-00002") {
		t.Fatalf("%v", err)
	}
}

func TestAllScenariosLoadAndAreCountedExactly(t *testing.T) {
	files, _ := filepath.Glob(correctedDir + "/scenario-*.compact.json")
	for _, f := range files {
		sc, err := fixture.LoadFile(f)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if len(sc.Observations) == 0 {
			t.Fatalf("%s: no observations", f)
		}
	}
	if _, err := fixture.LoadFile("does-not-exist.json"); err == nil {
		t.Fatal("missing file")
	}
}

func BenchmarkSLIScenarioA(b *testing.B) {
	sc, err := fixture.LoadFile(filepath.Join(correctedDir, "scenario-A.compact.json"))
	if err != nil {
		b.Fatal(err)
	}
	slo, _ := config.LoadSLO(sloPath)
	rules, _ := slo.ExclusionRules()
	sv, _ := slo.Service("payments-api")
	in := domain.SLIInput{Service: "payments-api", Objective: sv.Objective, WindowStart: sc.Window.Start, WindowEnd: sc.Window.End,
		BudgetWindow: 30 * 24 * time.Hour, Rules: rules, Tiers: slo.Tiers(), Observations: sc.Observations}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := domain.ComputeSLI(in); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkLoadScenarioA(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := fixture.LoadFile(filepath.Join(correctedDir, "scenario-A.compact.json")); err != nil {
			b.Fatal(err)
		}
	}
}
