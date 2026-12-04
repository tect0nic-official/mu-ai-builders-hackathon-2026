package domain

import (
	"strings"
	"testing"
	"time"
)

func TestBuildLadderValidation(t *testing.T) {
	f := map[string]string{}
	BuildLadder([]TierSpec{{Tier: 1, Long: "1h", Short: "2h", Factor: 0, Action: "x"}, {Tier: 1, Long: "bad", Short: "5m", Factor: 1, Action: "page"}}, f)
	for _, k := range []string{"ladder[0].short", "ladder[0].factor", "ladder[0].action", "ladder[1].tier", "ladder[1].long"} {
		if f[k] == "" {
			t.Errorf("missing field error %s: %v", k, f)
		}
	}
	f = map[string]string{}
	if l := BuildLadder([]TierSpec{{Tier: 1, Long: "1d", Short: "2h", Factor: 3, Action: "ticket"}}, f); len(f) != 0 || l[0].Long != 24*time.Hour {
		t.Fatalf("%v %v", f, l)
	}
	f = map[string]string{}
	BuildLadder(nil, f)
	if f["ladder"] == "" {
		t.Fatal("empty ladder accepted")
	}
}

func TestValidateScalars(t *testing.T) {
	for _, o := range []float64{0, 1, -1, 1.5} {
		f := map[string]string{}
		ValidateSLOScalars(&o, nil, f)
		if f["objective"] == "" {
			t.Errorf("objective %v accepted", o)
		}
	}
	d := 0
	f := map[string]string{}
	ValidateSLOScalars(nil, &d, f)
	if f["window_days"] == "" {
		t.Fatal("window 0 accepted")
	}
}

func TestSideSignalsSeparate(t *testing.T) {
	obs := []Observation{{Service: "s", Canary: true, Error: true}, {Service: "s", Canary: true}, {Service: "s", MeshRejected: true, Error: true}, {Service: "s"}, {Service: "other", Canary: true}}
	c, s := SideSignals("s", obs)
	if c.Requests != 2 || c.Errors != 1 || c.ErrorRate != 0.5 || s.Requests != 4 || s.Rejected != 1 || s.Rate != 0.25 {
		t.Fatalf("%+v %+v", c, s)
	}
	c, s = SideSignals("s", nil)
	if c.ErrorRate != 0 || s.Rate != 0 {
		t.Fatal("zero traffic must give zero rates")
	}
}

func TestReviewQuestionIsOneQuestion(t *testing.T) {
	q := ReviewQuestionFor([]AttrChange{{ID: "CFG-014", Field: "trafficPolicy.connectionPool.tcp.maxConnections", Previous: "200", Current: "20", At: time.Now()}, {ID: "CFG-009", At: time.Now().Add(-time.Hour)}}, nil, nil)
	if q != "Was CFG-014's maxConnections 200 -> 20 intentional?" || strings.Count(q, "?") != 1 {
		t.Fatal(q)
	}
	if q := ReviewQuestionFor(nil, nil, nil); strings.Count(q, "?") != 1 {
		t.Fatal(q)
	}
}
