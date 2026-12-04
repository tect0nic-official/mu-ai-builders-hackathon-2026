package telemetrylive

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/resilience"
)

func TestBulkheadFailsFastWhenBackendHangs(t *testing.T) {
	release := make(chan struct{})
	u := srv(t, func(w http.ResponseWriter, r *http.Request) { <-release })
	defer close(release)
	p := NewPrometheus(Options{BaseURL: u, Name: "prom-bulk", MaxConcurrent: 1, Timeout: 2 * time.Second})
	go func() { _, _ = p.Query(context.Background(), "up", win) }()
	deadline := time.Now().Add(time.Second)
	for p.c.o.Bulkhead.InFlight() < 1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	start := time.Now()
	_, err := p.Query(context.Background(), "up", win)
	if !errors.Is(err, ErrUnavailable) || time.Since(start) > 500*time.Millisecond {
		t.Fatalf("want fast ErrUnavailable, got %v after %v", err, time.Since(start))
	}
	if resilience.RejectedCount("prom-bulk") != 1 {
		t.Fatal("cha_bulkhead_rejected_total not incremented")
	}
}

func TestRetryIsBudgetedNotUnbounded(t *testing.T) {
	var hits atomic.Int32
	u := srv(t, func(w http.ResponseWriter, r *http.Request) { hits.Add(1); w.WriteHeader(503) })
	p := NewPrometheus(Options{BaseURL: u, Name: "prom-retry", FailureThreshold: 1000, RetryRatio: 0.01})
	for i := 0; i < 20; i++ {
		_, _ = p.Query(context.Background(), "up", win)
	}
	if n := hits.Load(); n < 21 || n > 22 {
		t.Fatalf("20 requests made %d backend hits; retries must be capped by the budget", n)
	}
	if resilience.ExhaustedCount("prom-retry") == 0 {
		t.Fatal("cha_retry_budget_exhausted_total not incremented")
	}
}
