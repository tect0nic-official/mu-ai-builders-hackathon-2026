package httpapi_test

import (
	"strings"
	"testing"
)

func TestCalibrationEmpty(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		r := e.expect(e.do("GET", "/calibration", "viewer", "", nil), 200, "")
		if r.M["count"].(float64) != 0 || r.M["brier_score"] != nil || len(r.M["buckets"].([]any)) != 0 {
			t.Fatalf("empty calibration: %s", r.Raw)
		}
	})
}

func TestReviewUnknown404(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		e.expect(e.do("GET", "/incidents/INC-nope/review", "viewer", "", nil), 404, "")
	})
}

func TestReviewUnresolvedIsPartial(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		id := e.attributed("A")
		r := e.expect(e.do("GET", "/incidents/"+id+"/review", "viewer", "", nil), 200, "")
		if r.M["complete"] != false || !strings.HasPrefix(r.M["label"].(string), "PARTIAL") {
			t.Fatalf("want partial: %s", r.Raw)
		}
		md := r.M["markdown"].(string)
		for _, s := range []string{"## Timeline", "+06:00", "## Ruled out", "## Error budget", "## What the agent got wrong", "## Follow-ups"} {
			if !strings.Contains(md, s) {
				t.Fatalf("markdown missing %q:\n%s", s, md)
			}
		}
	})
}

func TestCorrectionReusedAndCalibrated(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, nil)
		first := e.attributed("A")
		orig := e.expect(e.do("GET", "/incidents/"+first, "viewer", "", nil), 200, "").M["attribution"].(map[string]any)["confidence"]
		e.expect(e.do("POST", "/incidents/"+first+"/attribution", "operator", e.key(), map[string]any{"decision": "decline", "reason": "wrong object"}), 200, "")
		second := e.attributed("A")
		att := e.expect(e.do("GET", "/incidents/"+second, "viewer", "", nil), 200, "").M["attribution"].(map[string]any)
		ac, ok := att["applied_correction"].(map[string]any)
		if !ok {
			t.Fatalf("no applied_correction (orig confidence %v): %v", orig, att)
		}
		if ac["source_incident"] != first || ac["effect"] != "lowered" || att["confidence"] == orig || len(att["evidence"].([]any)) == 0 {
			t.Fatalf("bad applied correction %v conf %v orig %v", ac, att["confidence"], orig)
		}
		e.expect(e.do("POST", "/incidents/"+second+"/attribution", "operator", e.key(), map[string]any{"decision": "confirm", "reason": "ok"}), 200, "")
		c := e.expect(e.do("GET", "/calibration", "viewer", "", nil), 200, "")
		if c.M["count"].(float64) != 2 || c.M["brier_score"] == nil {
			t.Fatalf("calibration %s", c.Raw)
		}
		m := e.do("GET", "/metrics", "viewer", "", nil)
		if !strings.Contains(string(m.Raw), "cha_attribution_calibration") {
			t.Fatal("metric missing")
		}
		rv := e.expect(e.do("GET", "/incidents/"+second+"/review", "viewer", "", nil), 200, "")
		if !strings.Contains(rv.M["markdown"].(string), "prior correction from "+first) {
			t.Fatal("PIR omits applied correction")
		}
		rv1 := e.expect(e.do("GET", "/incidents/"+first+"/review", "viewer", "", nil), 200, "")
		if len(rv1.M["agent_errors"].([]any)) == 0 {
			t.Fatal("PIR omits the decline")
		}
	})
}
