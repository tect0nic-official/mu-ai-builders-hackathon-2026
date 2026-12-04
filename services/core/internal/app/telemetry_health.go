package app

import (
	"context"
	"sync"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// History event types for the telemetry path (R7 degraded mode).
const (
	EvTelemetryDegraded  = "telemetry_degraded"
	EvTelemetryRecovered = "telemetry_recovered"
	EvTelemetryFallback  = "telemetry_fallback"
	PlatformEntity       = "platform"
)

type telState struct {
	mu   sync.Mutex
	down bool
}

// TelemetryDown reports whether the telemetry path is currently considered degraded.
func (s *Service) TelemetryDown() bool {
	s.tel.mu.Lock()
	defer s.tel.mu.Unlock()
	return s.tel.down
}

// NoteTelemetry records a probe result. Only state transitions write history
// (telemetry_degraded / telemetry_recovered); stored incidents are never touched,
// so they keep their last data while the path is down. Returns true on a transition.
func (s *Service) NoteTelemetry(ctx context.Context, ok bool, detail string) (bool, error) {
	s.tel.mu.Lock()
	defer s.tel.mu.Unlock()
	if ok != s.tel.down {
		return false, nil // no transition: ok while up, or down while still down
	}
	typ := EvTelemetryRecovered
	if !ok {
		typ = EvTelemetryDegraded
	}
	err := s.d.Store.InTx(ctx, func(tx ports.Tx) error {
		return tx.AppendHistory(domain.HistoryEvent{EntityID: PlatformEntity, Type: typ, At: s.now(), Actor: "platform", InstanceID: s.d.InstanceID,
			Payload: map[string]any{"detail": detail, "mode": map[bool]string{true: "normal", false: "read_only_analysis"}[ok]}})
	})
	if err != nil {
		return false, err // keep old state so the next probe retries the write
	}
	s.tel.down = !ok
	return true, nil
}

// RecordTelemetryFallback appends a platform history event when a live telemetry port
// failed and the fixture adapter served that port instead.
func (s *Service) RecordTelemetryFallback(ctx context.Context, port, reason string) error {
	return s.d.Store.InTx(ctx, func(tx ports.Tx) error {
		return tx.AppendHistory(domain.HistoryEvent{EntityID: PlatformEntity, Type: EvTelemetryFallback, At: s.now(), Actor: "platform", InstanceID: s.d.InstanceID,
			Payload: map[string]any{"port": port, "reason": reason}})
	})
}
