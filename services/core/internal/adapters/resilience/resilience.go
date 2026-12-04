// Package resilience holds the reusable fault-containment primitives every outbound adapter uses:
// a bulkhead (bounded concurrency, fail fast when full), a retry budget (retries capped as a
// percentage of requests) and a circuit breaker. One adapter's outage cannot exhaust another's capacity.
package resilience

import (
	"context"
	"errors"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

var (
	ErrBulkheadFull   = errors.New("bulkhead full: adapter concurrency limit reached")
	ErrBreakerOpen    = errors.New("circuit breaker open")
	ErrRetryExhausted = errors.New("retry budget exhausted")
)

// ---- counters surfaced as cha_bulkhead_rejected_total / cha_retry_budget_exhausted_total ----

var (
	statMu    sync.Mutex
	rejected  = map[string]*atomic.Int64{}
	exhausted = map[string]*atomic.Int64{}
)

func counter(m map[string]*atomic.Int64, name string) *atomic.Int64 {
	statMu.Lock()
	defer statMu.Unlock()
	c, ok := m[name]
	if !ok {
		c = &atomic.Int64{}
		m[name] = c
	}
	return c
}

// Stat is a per-adapter counter snapshot.
type Stat struct {
	Adapter string
	Count   int64
}

func snapshot(m map[string]*atomic.Int64) []Stat {
	statMu.Lock()
	defer statMu.Unlock()
	out := make([]Stat, 0, len(m))
	for k, v := range m {
		out = append(out, Stat{k, v.Load()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Adapter < out[j].Adapter })
	return out
}

// Rejected returns bulkhead rejections per adapter.
func Rejected() []Stat { return snapshot(rejected) }

// Exhausted returns retry-budget exhaustions per adapter.
func Exhausted() []Stat { return snapshot(exhausted) }

// RejectedCount and ExhaustedCount read one adapter's counters (tests, health).
func RejectedCount(adapter string) int64  { return counter(rejected, adapter).Load() }
func ExhaustedCount(adapter string) int64 { return counter(exhausted, adapter).Load() }

// ---- bulkhead ----

// Bulkhead bounds concurrent calls into one adapter with a semaphore; it never queues.
type Bulkhead struct {
	name string
	sem  chan struct{}
	rej  *atomic.Int64
}

// NewBulkhead allows at most max concurrent calls (max < 1 means 1).
func NewBulkhead(adapter string, max int) *Bulkhead {
	if max < 1 {
		max = 1
	}
	return &Bulkhead{name: adapter, sem: make(chan struct{}, max), rej: counter(rejected, adapter)}
}

// Acquire takes a slot or fails fast with ErrBulkheadFull. Call release exactly once.
func (b *Bulkhead) Acquire() (release func(), err error) {
	select {
	case b.sem <- struct{}{}:
		var once sync.Once
		return func() { once.Do(func() { <-b.sem }) }, nil
	default:
		b.rej.Add(1)
		return nil, ErrBulkheadFull
	}
}

// Do runs fn inside the bulkhead.
func (b *Bulkhead) Do(ctx context.Context, fn func(context.Context) error) error {
	rel, err := b.Acquire()
	if err != nil {
		return err
	}
	defer rel()
	return fn(ctx)
}

// InFlight reports the slots currently held.
func (b *Bulkhead) InFlight() int { return len(b.sem) }

// ---- retry budget ----

// RetryBudget is a token bucket: every request adds ratio tokens (for example 0.1 = 10%),
// every retry spends one. min tokens are always available so a quiet adapter can still retry.
type RetryBudget struct {
	mu     sync.Mutex
	ratio  float64
	min    float64
	max    float64
	tokens float64
	ex     *atomic.Int64
}

// NewRetryBudget caps retries at ratio of requests; min is the floor of spendable tokens.
func NewRetryBudget(adapter string, ratio, min float64) *RetryBudget {
	if ratio < 0 {
		ratio = 0
	}
	max := min + 100*ratio
	if max < 1 {
		max = 1
	}
	return &RetryBudget{ratio: ratio, min: min, max: max, tokens: min, ex: counter(exhausted, adapter)}
}

// OnRequest records an original (non-retry) request.
func (r *RetryBudget) OnRequest() {
	r.mu.Lock()
	r.tokens += r.ratio
	if r.tokens > r.max {
		r.tokens = r.max
	}
	r.mu.Unlock()
}

// AllowRetry spends a token; false (and a metric) when the budget is exhausted.
func (r *RetryBudget) AllowRetry() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.tokens >= 1 {
		r.tokens--
		return true
	}
	r.ex.Add(1)
	return false
}

// ---- circuit breaker ----

// Breaker opens after threshold consecutive failures for openFor, then lets one probe through.
type Breaker struct {
	mu        sync.Mutex
	threshold int
	openFor   time.Duration
	now       func() time.Time
	fails     int
	until     time.Time
}

func NewBreaker(threshold int, openFor time.Duration, now func() time.Time) *Breaker {
	if threshold < 1 {
		threshold = 3
	}
	if openFor <= 0 {
		openFor = 15 * time.Second
	}
	if now == nil {
		now = time.Now
	}
	return &Breaker{threshold: threshold, openFor: openFor, now: now}
}

func (b *Breaker) Allow() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return !b.now().Before(b.until)
}

func (b *Breaker) Success() {
	b.mu.Lock()
	b.fails, b.until = 0, time.Time{}
	b.mu.Unlock()
}

func (b *Breaker) Failure() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.fails++
	if b.fails >= b.threshold {
		b.until = b.now().Add(b.openFor)
	}
}

// Open reports whether calls are being short-circuited.
func (b *Breaker) Open() bool { return !b.Allow() }

// ---- guard: all three together ----

// Guard composes bulkhead, retry budget and breaker for one adapter.
type Guard struct {
	Bulkhead *Bulkhead
	Budget   *RetryBudget
	Breaker  *Breaker
}

// NewGuard builds a guard with the given limits.
func NewGuard(adapter string, maxConcurrent int, retryRatio float64, threshold int, openFor time.Duration) *Guard {
	return &Guard{Bulkhead: NewBulkhead(adapter, maxConcurrent), Budget: NewRetryBudget(adapter, retryRatio, 1), Breaker: NewBreaker(threshold, openFor, nil)}
}

// Call runs fn through bulkhead, breaker and (when retryable says so) one budgeted retry.
func (g *Guard) Call(ctx context.Context, fn func(context.Context) error, retryable func(error) bool) error {
	rel, err := g.Bulkhead.Acquire()
	if err != nil {
		return err
	}
	defer rel()
	if !g.Breaker.Allow() {
		return ErrBreakerOpen
	}
	g.Budget.OnRequest()
	err = fn(ctx)
	if err != nil && retryable != nil && retryable(err) && g.Budget.AllowRetry() {
		err = fn(ctx)
	}
	if err != nil && (retryable == nil || retryable(err)) {
		g.Breaker.Failure()
	} else {
		g.Breaker.Success()
	}
	return err
}
