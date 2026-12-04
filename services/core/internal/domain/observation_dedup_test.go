package domain

import (
	"fmt"
	"testing"
	"time"
)

var dedupT0 = time.Date(2026, 12, 3, 1, 30, 0, 0, time.UTC)

func TestNormalizeService(t *testing.T) {
	for in, want := range map[string]string{
		"Ledger-Service": "ledger-service", " ledger-service.payments.svc.cluster.local:8080 ": "ledger-service",
		"outbound|8080||ledger-service.payments.svc.cluster.local": "ledger-service", "fx-rates-cache": "fx-rates-cache",
	} {
		if got := NormalizeService(in); got != want {
			t.Errorf("%q -> %q want %q", in, got, want)
		}
	}
}

func TestDedup_SameThingOnceSimilarNamesSeparate(t *testing.T) {
	evs := []ObsEvent{
		{ID: "a", Source: "trace", Service: "fx-rates-service", Kind: "UO", At: dedupT0},
		{ID: "b", Source: "trace", Service: "FX-Rates-Service.pay.svc.cluster.local", Kind: "uo", At: dedupT0.Add(20 * time.Second)},
		{ID: "c", Source: "trace", Service: "fx-rates-cache", Kind: "UO", At: dedupT0},
		{ID: "d", Source: "log", Service: "fx-rates-service", Kind: "UO", At: dedupT0},
		{ID: "e", Source: "trace", Service: "fx-rates-service", Kind: "UO", At: dedupT0.Add(5 * time.Minute)},
	}
	g := DedupObservations(evs, time.Minute)
	if len(g) != 4 || g[0].Count != 2 {
		t.Fatalf("%+v", g)
	}
	if got := DedupObservations(nil, time.Minute); len(got) != 0 {
		t.Fatal("empty input")
	}
}

func TestCollapseStorm_FifteenServicesOneIncident(t *testing.T) {
	var evs []ObsEvent
	for i := 0; i < 15; i++ {
		svc := fmt.Sprintf("svc-%02d", i)
		if i == 7 {
			svc = "ledger-service"
		}
		for k := 0; k < 3; k++ { // 3 duplicate alerts each
			evs = append(evs, ObsEvent{ID: fmt.Sprintf("%d-%d", i, k), Source: "alert", Service: svc, Kind: "5xx", At: dedupT0})
		}
	}
	d := CollapseStorm(evs, time.Minute, "ledger-service")
	if d.Total != 45 || len(d.Symptoms) != 15 || d.Deduplicated != 30 {
		t.Fatalf("%+v", d)
	}
	if !d.Symptoms[0].Primary || d.Symptoms[0].Service != "ledger-service" {
		t.Fatalf("cause must lead: %+v", d.Symptoms[0])
	}
	var linked int
	for _, s := range d.Symptoms[1:] {
		if s.Primary {
			t.Fatal("one primary only")
		}
		linked++
	}
	if linked != 14 {
		t.Fatal(linked)
	}
}

func TestEvidenceGaps(t *testing.T) {
	if FindEvidenceGaps(AttributionInput{}) != nil {
		t.Fatal("corrected-format input must not be judged")
	}
	in := AttributionInput{Sources: []string{"git"}, Spans: []AttrSpan{{ID: "s"}}, Logs: []AttrLog{{ID: "l"}},
		DataGaps: []string{"gap"}, Changes: []AttrChange{{ID: "c", Source: "git", Commit: "abc", Author: "a@x"}}}
	g := FindEvidenceGaps(in)
	if len(g) != 1 || g[0].Kind != "scrape_gap" || g[0].Blocks {
		t.Fatalf("scrape gap is informational only: %+v", g)
	}
	in.Changes = append(in.Changes, AttrChange{ID: "d", Source: "git", Commit: "unknown", Author: "unknown", Message: "force-push: history unavailable"},
		AttrChange{ID: "e", Source: "gitops", Commit: "zzz", ObjectName: "app"})
	n := 0
	for _, x := range FindEvidenceGaps(in) {
		if x.Kind == "history_rewritten" && x.Blocks {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("marker + unreachable gitops revision: %d", n)
	}
}
