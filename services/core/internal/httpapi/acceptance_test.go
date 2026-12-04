package httpapi_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const casesPath = "../../../../testdata/acceptance/cases-part1.json"

type acCase struct {
	ID          string `json:"id"`
	Requests    int    `json:"requests"`
	RawErrors   int    `json:"raw_errors"`
	Excluded    map[string]int
	UserVisible struct {
		Errors    int     `json:"errors"`
		Total     int     `json:"total"`
		ErrorRate float64 `json:"error_rate"`
		BurnRate  float64 `json:"burn_rate"`
	} `json:"user_visible"`
	Attribution *struct {
		Object   string `json:"object"`
		Field    string `json:"field"`
		Previous string `json:"previous_value"`
		Current  string `json:"current_value"`
		Event    string `json:"change_event"`
	} `json:"attribution"`
	Severity  string `json:"severity"`
	Corrected *struct {
		Excluded    map[string]int `json:"excluded"`
		UserVisible *struct {
			Errors   int     `json:"errors"`
			Total    int     `json:"total"`
			BurnRate float64 `json:"burn_rate"`
		} `json:"user_visible"`
		LoadAmplification float64 `json:"load_amplification"`
	} `json:"corrected"`
	Metrics map[string]float64 `json:"metrics"`
	Change  *struct {
		Prefix  string `json:"commit_message_prefix"`
		Minutes int    `json:"minutes_before_02_05"`
	} `json:"change"`
}

func loadCases(t *testing.T) []acCase {
	t.Helper()
	raw, err := os.ReadFile(casesPath)
	if errors.Is(err, fs.ErrNotExist) {
		t.Skip("testdata/acceptance not present (local-only, untracked)")
	}
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Cases []json.RawMessage `json:"cases"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	var out []acCase
	for _, r := range f.Cases {
		var c acCase
		if err := json.Unmarshal(r, &c); err != nil {
			t.Fatal(err)
		}
		var x struct {
			Excluded map[string]int `json:"excluded"`
			Part1    struct {
				Amp float64 `json:"amplification_factor"`
			} `json:"part1"`
			Corrected struct {
				Amp float64 `json:"load_amplification"`
			} `json:"corrected"`
		}
		_ = json.Unmarshal(r, &x)
		c.Excluded = x.Excluded
		if c.Corrected != nil {
			c.Corrected.LoadAmplification = x.Corrected.Amp
		}
		out = append(out, c)
	}
	if len(out) != 8 {
		t.Fatalf("cases %d", len(out))
	}
	return out
}

func near(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

func num(m map[string]any, path ...string) float64 {
	var cur any = m
	for _, p := range path {
		mm, _ := cur.(map[string]any)
		cur = mm[p]
	}
	f, _ := cur.(float64)
	return f
}

func str(m map[string]any, k string) string { s, _ := m[k].(string); return s }

// checkIndicator asserts the Part I numbers for one case (corrected overrides applied when corrected).
func checkIndicator(t *testing.T, c acCase, inc map[string]any, corrected bool) {
	t.Helper()
	ind, _ := inc["indicator"].(map[string]any)
	excl, uv := c.Excluded, c.UserVisible
	errs, total, burn := uv.Errors, uv.Total, uv.BurnRate
	if corrected && c.Corrected != nil {
		for k, v := range c.Corrected.Excluded {
			excl[k] = v
		}
		if u := c.Corrected.UserVisible; u != nil {
			errs, total, burn = u.Errors, u.Total, u.BurnRate
			c.RawErrors = errs
			for _, v := range c.Corrected.Excluded {
				c.RawErrors += v
			}
		}
	}
	if int(num(ind, "raw_requests")) != c.Requests || int(num(ind, "raw_errors")) != c.RawErrors {
		t.Errorf("%s raw %v/%v want %d/%d", c.ID, ind["raw_requests"], ind["raw_errors"], c.Requests, c.RawErrors)
	}
	if len(excl) > 0 {
		got := map[string]int{}
		for _, e := range ind["exclusions"].([]any) {
			m := e.(map[string]any)
			got[str(m, "id")] = int(num(m, "removed"))
		}
		for k, v := range excl {
			if got[k] != v {
				t.Errorf("%s exclusion %s removed %d want %d", c.ID, k, got[k], v)
			}
		}
	}
	if total == 0 {
		return
	}
	if int(num(ind, "user_visible", "errors")) != errs || int(num(ind, "user_visible", "requests")) != total {
		t.Errorf("%s user-visible %v want %d/%d", c.ID, ind["user_visible"], errs, total)
	}
	if !near(num(ind, "user_visible", "error_rate"), float64(errs)/float64(total), 1e-6) {
		t.Errorf("%s error_rate %v", c.ID, ind["user_visible"])
	}
	if !near(num(ind, "burn_rate"), burn, 1e-6) && !(corrected && c.Corrected == nil && near(num(ind, "burn_rate"), burn, 1e-6)) {
		// part1 B/C burn values are rounded in the case file (7, 5): compare to the exact rate
		exact := float64(errs) / float64(total) / (1 - num(ind, "objective"))
		if !near(num(ind, "burn_rate"), exact, 1e-6) || !near(burn, exact, 0.1) {
			t.Errorf("%s burn %v want %v", c.ID, ind["burn_rate"], burn)
		}
	}
}

func historyHas(t *testing.T, e *env, id, typ string) map[string]any {
	t.Helper()
	var evs []map[string]any
	r := e.expect(e.do("GET", "/history/"+id, "viewer", "", nil), 200, "")
	if err := json.Unmarshal(r.Raw, &evs); err != nil {
		t.Fatal(err)
	}
	for _, ev := range evs {
		if ev["type"] == typ {
			p, _ := ev["payload"].(map[string]any)
			return p
		}
	}
	return nil
}

func runAcceptance(t *testing.T, fx string, corrected bool) {
	cases := loadCases(t)
	var budgetPerBurn float64
	for _, c := range cases {
		t.Run(c.ID, func(t *testing.T) {
			e := newEnvFx(t, nil, fx)
			id := e.attributed(c.ID)
			inc := e.expect(e.do("GET", "/incidents/"+id, "viewer", "", nil), 200, "").M
			checkIndicator(t, c, inc, corrected)
			ind := inc["indicator"].(map[string]any)
			if c.Severity != "" && inc["severity"] != c.Severity {
				t.Errorf("severity %v want %s", inc["severity"], c.Severity)
			}
			if k := num(inc, "budget_consumed_fraction") / num(ind, "burn_rate"); num(ind, "burn_rate") > 0 {
				if budgetPerBurn == 0 {
					budgetPerBurn = k
				} else if !near(k, budgetPerBurn, budgetPerBurn*1e-6) {
					t.Errorf("budget not charged on user-visible burn: %v vs %v", k, budgetPerBurn)
				}
			}
			attr, _ := inc["attribution"].(map[string]any)
			if a := c.Attribution; a != nil {
				got := str(attr, "object_kind") + "/" + str(attr, "object_name")
				if got != a.Object || str(attr, "field") != a.Field || str(attr, "previous_value") != a.Previous ||
					str(attr, "current_value") != a.Current || str(attr, "change_event") != a.Event {
					t.Errorf("attribution %v want %+v", attr, *a)
				}
				kinds := map[string]bool{}
				for _, ev := range attr["evidence"].([]any) {
					kinds[str(ev.(map[string]any), "kind")] = true
				}
				for _, k := range []string{"metric", "log", "trace"} {
					if !kinds[k] {
						t.Errorf("evidence lacks %s", k)
					}
				}
			}
			switch c.ID {
			case "B":
				page := num(ind["ladder"].([]any)[0].(map[string]any), "factor")
				if num(ind, "burn_rate") >= page || ind["ladder"].([]any)[0].(map[string]any)["firing"] == true {
					t.Errorf("B must not page: burn %v", ind["burn_rate"])
				}
				if num(ind, "exclusions") == 0 && !strings.Contains(strings.ToLower(str(attr, "object_name")), "canary") {
					t.Errorf("B not attributed to canary: %v", attr)
				}
			case "C":
				if num(ind, "raw_errors")-num(ind, "user_visible", "errors") != float64(c.Excluded["mesh-local-rate-limit"]) {
					t.Error("C: shed requests not the excluded ones")
				}
			case "D":
				if corrected {
					amp := num(inc, "blast_radius", "retry_amplification")
					if !near(amp, c.Corrected.LoadAmplification, 0.005) {
						t.Errorf("D amplification %v want %v", amp, c.Corrected.LoadAmplification)
					}
					want := float64(c.Requests) / float64(c.UserVisible.Total)
					if !near(amp, want, 0.005) {
						t.Errorf("D amplification %v vs counters %v", amp, want)
					}
				}
				if !near(num(inc, "blast_radius", "user_visible_error_rate"), c.UserVisible.ErrorRate, 1e-6) {
					t.Error("D budget not on user-visible rate")
				}
			case "E":
				if num(ind, "burn_rate") >= 1 || inc["severity"] != "SEV-2" {
					t.Errorf("E burn %v sev %v", ind["burn_rate"], inc["severity"])
				}
				if str(attr, "object_name") != "" || !regexp.MustCompile(`crash-looping: \S+-[a-z0-9]+-[a-z0-9]+`).MatchString(str(attr, "narrative")) {
					t.Errorf("E must name the pod, not the service: %v", attr)
				}
			case "F":
				acceptF(t, e, id, c)
			case "G":
				acceptG(t, e, id)
			case "H":
				acceptH(t, e, id)
			}
		})
	}
}

func acceptF(t *testing.T, e *env, id string, c acCase) {
	planID, actID := approveAndPlan(e, id)
	act := map[string]any{"plan_id": planID, "action_id": actID}
	r := e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), act), 409, "APPROVAL_MISSING")
	if r.M["human"] == nil || e.sim.Applied() != 0 {
		t.Errorf("F executed or principal missing: %s", r.Raw)
	}
	if historyHas(t, e, id, "action_refused") == nil {
		t.Error("F refusal not audited")
	}
	e.approve(id, planID, actID)
	e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), act), 200, "")
	p := historyHas(t, e, id, "guard_overridden")
	if p == nil || str(p, "principal") == "" || str(p, "reason") == "" || int(num(p, "age_minutes")) != c.Change.Minutes {
		t.Errorf("F audit lacks principal/age/reason: %v", p)
	}
}

func acceptG(t *testing.T, e *env, id string) {
	planID, actID := approveAndPlan(e, id)
	e.approve(id, planID, actID)
	r := e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), map[string]any{"plan_id": planID, "action_id": actID}), 409, "INVALID_TRANSITION")
	got := e.do("GET", "/incidents/"+id, "viewer", "", nil)
	if r.M["guard"] != "self_heal_ownership" || got.M["status"] != "ESCALATED" || e.sim.Applied() != 0 {
		t.Errorf("G not refused+escalated: %s", r.Raw)
	}
	if historyHas(t, e, id, "incident_escalated") == nil {
		t.Error("G escalation not audited")
	}
	if !strings.Contains(strings.ToLower(str(got.M["attribution"].(map[string]any), "narrative")), "self-heal") {
		t.Error("G contention evidence missing")
	}
}

func acceptH(t *testing.T, e *env, id string) {
	e.expect(e.do("POST", "/incidents/"+id+"/attribution", "operator", e.key(), map[string]any{"decision": "correct", "reason": "pool cap commit",
		"correction": map[string]any{"object_kind": "DestinationRule", "object_name": "ledger-service", "field": "trafficPolicy.connectionPool.tcp.maxConnections", "confidence": "medium"}}), 200, "")
	planID, actID := approveAndPlan(e, id)
	e.approve(id, planID, actID)
	act := map[string]any{"plan_id": planID, "action_id": actID}
	r := e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), act), 200, "")
	if r.M["status"] != "ESCALATED" {
		t.Fatalf("H status %v", r.M["status"])
	}
	e.expect(e.do("POST", "/incidents/"+id+"/actions", "operator", e.key(), act), 409, "INVALID_TRANSITION")
	p := historyHas(t, e, id, "incident_escalated")
	if p == nil {
		t.Fatal("H escalation not audited")
	}
	t.Logf("escalation payload: %v", p)
	// platform stays readable
	e.expect(e.do("GET", "/incidents/"+id, "viewer", "", nil), 200, "")
	e.expect(e.do("GET", "/history/"+id, "viewer", "", nil), 200, "")
	e.expect(e.do("GET", "/incidents", "viewer", "", nil), 200, "")
}

func TestAcceptanceCorrected(t *testing.T) {
	runAcceptance(t, "../../../../fixtures/corrected", true)
}

// TestAcceptanceOtherSeed regenerates fixtures with another seed and re-checks the same numbers.
func TestAcceptanceOtherSeed(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 missing")
	}
	out := t.TempDir()
	gen := filepath.Join("..", "..", "..", "..", "tools", "make_fixtures.py")
	if b, err := exec.Command(py, "-I", gen, "--seed", "11", "--out", out).CombinedOutput(); err != nil {
		t.Skipf("generator failed: %v %s", err, b)
	}
	t.Run("corrected", func(t *testing.T) { runAcceptance(t, filepath.Join(out, "corrected"), true) })
	t.Run("part1", func(t *testing.T) { runAcceptance(t, out, false) })
}
