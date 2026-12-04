package app

import (
	"context"
	"errors"
	"testing"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/memstore"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

type noSrc struct{ ports.ScenarioSource }

func (noSrc) Scenario(_ context.Context, id string) (*ports.Scenario, error) {
	return nil, &domain.NotFoundError{Kind: "scenario", ID: id}
}

// A second pod sharing only the store resolves the posted scenario; garbage docs fall back to the source.
func TestLiveSourceReadsSharedStore(t *testing.T) {
	st := memstore.New(nil)
	pod := &liveSource{ScenarioSource: noSrc{}, store: st}
	ctx := context.Background()
	var nf *domain.NotFoundError
	if _, err := pod.Scenario(ctx, LiveScenarioID); !errors.As(err, &nf) {
		t.Fatalf("want delegate NotFound, got %v", err)
	}
	doc := `{"window":{"start":"2026-12-04T09:50:00Z","end":"2026-12-04T10:00:00Z"},"request_observations":{"columns":["timestamp","route","service","outcome"],"rows":[["2026-12-04T09:51:00Z","/v1/pay","payments-api","error"]]}}`
	if err := st.PutLiveScenario(ctx, LiveScenarioID, []byte(doc)); err != nil {
		t.Fatal(err)
	}
	sc, err := pod.Scenario(ctx, LiveScenarioID)
	if err != nil || len(sc.Observations) != 1 || !sc.Observations[0].Error || sc.Observations[0].OffsetSec != 60 {
		t.Fatalf("sc=%+v err=%v", sc, err)
	}
	if err := st.PutLiveScenario(ctx, LiveScenarioID, []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := pod.Scenario(ctx, LiveScenarioID); !errors.As(err, &nf) {
		t.Fatalf("garbage doc must delegate, got %v", err)
	}
}
