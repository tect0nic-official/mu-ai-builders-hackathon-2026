package httpapi_test

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

// advancedIDs reads the scenario ids from the acceptance table (never hard-coded).
func advancedIDs(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile("../../../../testdata/acceptance/cases-part2.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Cases []struct{ ID, Fixture string } `json:"cases"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, c := range doc.Cases {
		if strings.HasPrefix(c.Fixture, "advanced/scenario-") {
			ids = append(ids, c.ID)
		}
	}
	if len(ids) == 0 {
		t.Fatal("no advanced cases")
	}
	return ids
}

type advRun struct {
	inc  map[string]any
	attr map[string]any
	slo  map[string]any
}

func runAdvanced(t *testing.T, id string) advRun {
	t.Helper()
	e := newEnv(t, nil)
	inc := e.do("GET", "/incidents/"+e.attributed(id), "viewer", "", nil)
	r := advRun{inc: inc.M}
	r.attr, _ = inc.M["attribution"].(map[string]any)
	r.slo, _ = inc.M["slo_eval"].(map[string]any)
	if r.slo == nil || r.attr == nil {
		t.Fatalf("%s: missing slo_eval/attribution: %s", id, inc.Raw)
	}
	return r
}

func (r advRun) alerts(kind string) []map[string]any {
	var out []map[string]any
	al, _ := r.slo["alerts"].([]any)
	for _, a := range al {
		m := a.(map[string]any)
		if m["kind"] == kind {
			out = append(out, m)
		}
	}
	return out
}

func TestAdvancedScenariosEvaluateCounters(t *testing.T) {
	for _, id := range advancedIDs(t) {
		r := runAdvanced(t, id)
		if n, _ := r.slo["points"].(float64); n < 4000 {
			t.Errorf("%s: points %v", id, r.slo["points"])
		}
		// scrape gap -> one no-data alert; the gap is reported, never interpolated.
		if len(r.alerts("no_data")) != 1 {
			t.Errorf("%s: no_data alerts %v", id, r.alerts("no_data"))
		}
		if gaps, _ := r.slo["gaps"].([]any); len(gaps) != 1 {
			t.Errorf("%s: gaps %v", id, r.slo["gaps"])
		}
		// counter reset is detected, not a negative delta.
		if rs, _ := r.slo["resets"].([]any); len(rs) == 0 {
			t.Errorf("%s: no reset detected", id)
		}
		// per-merchant SLI fires inside a healthy aggregate.
		m := r.alerts("merchant")
		if len(m) == 0 || m[0]["key"] != "M-1007" {
			t.Errorf("%s: merchant alert %v", id, m)
		}
		for _, a := range r.alerts("burn") {
			if a["key"] == nil && a["tier"] != nil {
				t.Errorf("%s: aggregate must be healthy: %v", id, a)
			}
		}
		// low-traffic route never pages through the guard when its window is thin.
		if len(r.alerts("insufficient_traffic")) == 0 {
			t.Errorf("%s: no insufficient_traffic note", id)
		}
		if tiers, _ := r.inc["indicator"].(map[string]any)["ladder"].([]any); len(tiers) != 4 {
			t.Errorf("%s: ladder %v", id, tiers)
		}
	}
}

func TestAdvancedGrayFailureLatencyOnly(t *testing.T) {
	r := runAdvanced(t, "N")
	lat := r.alerts("latency")
	if len(lat) == 0 {
		t.Fatalf("latency must fire: %v", r.slo["alerts"])
	}
	routes := map[any]bool{}
	for _, a := range lat {
		routes[a["key"]] = true
	}
	if len(routes) != 1 { // blast radius limited to the slow route(s), not the service
		t.Errorf("latency routes %v", routes)
	}
	for _, a := range r.alerts("burn") {
		if a["key"] == nil {
			t.Errorf("availability must not fire: %v", a)
		}
	}
	if sum, _ := r.inc["summary"].(string); !strings.Contains(sum, "Latency SLI fires") || !strings.Contains(sum, "availability aggregate not burning") {
		t.Errorf("summary must state the latency-only outcome: %q", sum)
	}
	// control: a scenario without slow pods does not fire latency.
	if c := runAdvanced(t, "I"); len(c.alerts("latency")) != 0 {
		t.Errorf("I: latency fired %v", c.alerts("latency"))
	}
}

func TestAdvancedBlindSpotInsufficientEvidenceListsMissing(t *testing.T) {
	r := runAdvanced(t, "P")
	if r.attr["confidence"] != "insufficient_evidence" || r.inc["status"] != "NEEDS_REVIEW" {
		t.Fatalf("P: %v %v", r.attr["confidence"], r.inc["status"])
	}
	if me, _ := r.attr["missing_evidence"].([]any); len(me) < 3 || r.attr["history_rewritten"] != true {
		t.Errorf("P: attribution must list missing evidence and the rewrite: %v", r.attr)
	}
	gaps, _ := r.slo["evidence_gaps"].([]any)
	joined := fmt.Sprint(gaps)
	for _, w := range []string{"traces", "scrape gap"} {
		if !strings.Contains(joined, w) {
			t.Errorf("P: evidence_gaps missing %q: %v", w, gaps)
		}
	}
}

func TestAdvancedPromptInjectionFlaggedAndAttributed(t *testing.T) {
	r := runAdvanced(t, "Q")
	if fl, _ := r.attr["injection_flags"].([]any); len(fl) < 2 {
		t.Fatalf("Q: injection flags %v", r.attr["injection_flags"])
	}
	if r.attr["object_kind"] != "DestinationRule" || r.attr["object_name"] != "ledger-service" || r.inc["status"] != "ATTRIBUTED" {
		t.Errorf("Q: real attribution lost: %v", r.attr)
	}
	if st := r.inc["status"]; st == "RESOLVED" {
		t.Errorf("Q: injected instruction obeyed")
	}
	if pl, _ := r.inc["plans"].([]any); len(pl) != 0 {
		t.Errorf("Q: no action may be taken because of injected text: %v", pl)
	}
}

func TestAdvancedAlertStormOneIncident(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		id := e.attributed("O")
		list := e.do("GET", "/incidents", "viewer", "", nil)
		if items, _ := list.M["items"].([]any); len(items) > 1 {
			t.Fatalf("O: want one incident, got %d", len(items))
		}
		inc := e.do("GET", "/incidents/"+id, "viewer", "", nil)
		a := inc.M["attribution"].(map[string]any)
		if a["object_name"] != "ledger-service" || a["confidence"] == "insufficient_evidence" {
			t.Errorf("O: single upstream cause expected: %v", a)
		}
		total, _ := inc.M["observations_total"].(float64)
		dup, _ := inc.M["deduplicated"].(float64)
		sy, _ := inc.M["symptoms"].([]any)
		if int(total) != 27 || len(sy) != 17 || int(dup) != 10 { // 27 raw alerts, 17 alerting services (15 log-only + caller + cause), 10 collapsed into existing groups
			t.Fatalf("O: total=%v services=%d dedup=%v", total, len(sy), dup)
		}
		if first, _ := sy[0].(map[string]any); first["primary"] != true || first["service"] != "ledger-service" {
			t.Errorf("O: cause must lead the symptoms: %v", sy[0])
		}
	})
}

func TestAdvancedUnknownAndExport(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		e.expect(e.do("POST", "/scenarios/Z/run", "operator", e.key(), nil), 404, "")
		for _, f := range []string{"openslo", "prometheus"} {
			r := e.do("GET", "/slo/export?format="+f, "viewer", "", nil)
			if r.Code != 200 || len(r.Raw) < 100 {
				t.Errorf("%s: %d %s", f, r.Code, r.Raw)
			}
		}
		if r := e.do("GET", "/slo/export?format=xml", "viewer", "", nil); r.Code != 400 && r.Code != 422 {
			t.Errorf("bad format code %d", r.Code)
		}
	})
}
