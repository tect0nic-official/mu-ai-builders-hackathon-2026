package telemetrylive

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

func TestEnricherTimeoutFallsBackAndNeverInvents(t *testing.T) {
	u := srv(t, func(w http.ResponseWriter, r *http.Request) { time.Sleep(300 * time.Millisecond) })
	var got []string
	fb := &Fallbacks{OnFallback: func(p, r string) { got = append(got, p+":"+r) }}
	e := &Enricher{Metrics: NewPrometheus(Options{BaseURL: u, Timeout: 30 * time.Millisecond}), Fallbacks: fb}
	base := &ports.Scenario{WindowStart: win.Start, WindowEnd: win.End, Observations: []domain.Observation{{Route: "/x", Service: "s"}}}
	sc := e.Apply(context.Background(), base)
	if len(sc.Observations) != 1 || len(got) != 1 || got[0] != "metrics:timeout" {
		t.Fatalf("obs=%d events=%v", len(sc.Observations), got)
	}
}

func TestEmptyLiveWindowIsNoDataFallback(t *testing.T) {
	u := srv(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"status":"success","data":{"resultType":"matrix","result":[]}}`)
	})
	fb := &Fallbacks{}
	e := &Enricher{Metrics: NewPrometheus(Options{BaseURL: u}), Fallbacks: fb}
	sc := e.Apply(context.Background(), &ports.Scenario{WindowStart: win.Start, WindowEnd: win.End, Observations: []domain.Observation{{}}})
	if len(sc.Observations) != 1 || fb.Degraded()[0] != "metrics: no_data" {
		t.Fatalf("%v", fb.Degraded())
	}
}

func TestObservationsDeltasAndCounterReset(t *testing.T) {
	st := win.Start.Unix()
	u := srv(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, `{"status":"success","data":{"resultType":"matrix","result":[{"metric":{"route":"/a","service":"s","outcome":"error","is_canary":"true"},"values":[[%d,"0"],[%d,"3"],[%d,"1"]]}]}}`, st, st+60, st+120)
	})
	obs, err := NewPrometheus(Options{BaseURL: u}).Observations(context.Background(), "s", win)
	if err != nil || len(obs) != 4 { // 3 then reset to 1
		t.Fatalf("%v %d", err, len(obs))
	}
	if !obs[0].Error || !obs[0].Canary || obs[0].Attempt != 1 || obs[0].OffsetSec != 0 || obs[3].OffsetSec != 60 {
		t.Fatalf("%+v", obs)
	}
}
