package app

import (
	"context"
	"testing"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/memstore"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

func TestTelemetryDegradedTransitionsRecordHistoryOnce(t *testing.T) {
	st := memstore.New(nil)
	s := &Service{d: Deps{Store: st, Clock: fakeClock{}, InstanceID: "t"}}
	ctx := context.Background()
	steps := []struct {
		ok      bool
		changed bool
	}{{true, false}, {false, true}, {false, false}, {false, false}, {true, true}, {true, false}}
	for i, step := range steps {
		ch, err := s.NoteTelemetry(ctx, step.ok, "collector unreachable")
		if err != nil || ch != step.changed {
			t.Fatalf("step %d: changed=%v err=%v", i, ch, err)
		}
		if s.TelemetryDown() != !step.ok {
			t.Fatalf("step %d: down=%v", i, s.TelemetryDown())
		}
	}
	h, err := st.History(ctx, PlatformEntity)
	if err != nil || len(h) != 2 || h[0].Type != EvTelemetryDegraded || h[1].Type != EvTelemetryRecovered {
		t.Fatalf("history %+v err %v", h, err)
	}
	if h[0].Payload["mode"] != "read_only_analysis" || h[1].Payload["mode"] != "normal" {
		t.Fatalf("modes %+v", h)
	}
}

type fakeClock struct{}

func (fakeClock) Now() time.Time { return time.Unix(1700000000, 0).UTC() }

var _ ports.Clock = fakeClock{}
