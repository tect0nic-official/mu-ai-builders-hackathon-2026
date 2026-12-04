package resilience

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestBulkheadFailsFastWhenFull(t *testing.T) {
	b := NewBulkhead("t-bulk", 2)
	r1, err1 := b.Acquire()
	r2, err2 := b.Acquire()
	if err1 != nil || err2 != nil {
		t.Fatal("first two must pass")
	}
	if _, err := b.Acquire(); !errors.Is(err, ErrBulkheadFull) {
		t.Fatalf("want ErrBulkheadFull, got %v", err)
	}
	if RejectedCount("t-bulk") != 1 {
		t.Fatalf("rejected metric %d", RejectedCount("t-bulk"))
	}
	r1()
	r1() // double release is harmless
	if r3, err := b.Acquire(); err != nil {
		t.Fatalf("slot not freed: %v", err)
	} else {
		r3()
	}
	r2()
}

func TestRetryBudgetCapsRetriesAtRatio(t *testing.T) {
	rb := NewRetryBudget("t-budget", 0.1, 0) // 10% of requests, no floor
	granted := 0
	for i := 0; i < 100; i++ {
		rb.OnRequest()
		if rb.AllowRetry() {
			granted++
		}
	}
	if granted < 9 || granted > 11 {
		t.Fatalf("retries %d of 100 requests, want ~10", granted)
	}
	if ExhaustedCount("t-budget") == 0 {
		t.Fatal("exhaustion metric not incremented")
	}
}

func TestBreakerOpensAndHalfOpens(t *testing.T) {
	now := time.Unix(0, 0)
	br := NewBreaker(2, time.Minute, func() time.Time { return now })
	br.Failure()
	br.Failure()
	if br.Allow() {
		t.Fatal("must be open")
	}
	now = now.Add(2 * time.Minute)
	if !br.Allow() {
		t.Fatal("must probe after openFor")
	}
	br.Success()
	if br.Open() {
		t.Fatal("must close on success")
	}
}

func TestGuardRetriesOnceWithinBudget(t *testing.T) {
	g := NewGuard("t-guard", 4, 0, 5, time.Minute) // floor of 1 token only
	calls := 0
	boom := errors.New("boom")
	err := g.Call(context.Background(), func(context.Context) error { calls++; return boom }, func(error) bool { return true })
	if !errors.Is(err, boom) || calls != 2 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
	calls = 0
	_ = g.Call(context.Background(), func(context.Context) error { calls++; return boom }, func(error) bool { return true })
	if calls != 1 {
		t.Fatalf("budget spent: second call must not retry, calls=%d", calls)
	}
}

// An outage in one adapter (hung LLM) saturates only its own bulkhead; other adapters keep serving.
func TestLLMOutageDoesNotBlockOtherAdapters(t *testing.T) {
	release := make(chan struct{})
	llm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release }))
	defer llm.Close()
	defer close(release)
	telemetry := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok")) }))
	defer telemetry.Close()

	llmBH, telBH := NewBulkhead("llm-outage", 2), NewBulkhead("telemetry-ok", 2)
	call := func(bh *Bulkhead, url string) error {
		return bh.Do(context.Background(), func(ctx context.Context) error {
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				return err
			}
			return resp.Body.Close()
		})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ { // saturate the LLM bulkhead with hung calls
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = llmBH.Do(ctx, func(ctx context.Context) error {
				req, _ := http.NewRequestWithContext(ctx, http.MethodGet, llm.URL, nil)
				_, err := http.DefaultClient.Do(req)
				return err
			})
		}()
	}
	for llmBH.InFlight() < 2 {
		time.Sleep(time.Millisecond)
	}
	start := time.Now()
	if err := call(llmBH, llm.URL); !errors.Is(err, ErrBulkheadFull) {
		t.Fatalf("LLM bulkhead must fail fast, got %v", err)
	}
	if err := call(telBH, telemetry.URL); err != nil {
		t.Fatalf("telemetry adapter blocked by LLM outage: %v", err)
	}
	if time.Since(start) > time.Second {
		t.Fatal("other adapters were delayed by the LLM outage")
	}
	cancel()
	wg.Wait()
}
