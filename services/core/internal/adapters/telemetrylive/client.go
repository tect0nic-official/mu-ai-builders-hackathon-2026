// Package telemetrylive implements the telemetry query ports against real
// Prometheus, Loki and Tempo HTTP APIs using net/http only. Every call has a
// context timeout, a bounded response size and a circuit breaker.
package telemetrylive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/resilience"
)

var (
	// ErrUnavailable: network error, timeout, 5xx or open breaker. Callers treat the backend as down.
	ErrUnavailable = errors.New("telemetry backend unavailable")
	// ErrMalformed: the backend answered but the body was not the expected shape.
	ErrMalformed = errors.New("telemetry backend returned malformed response")
	// ErrNotFound: 404 from the backend (for example an unknown trace id).
	ErrNotFound = errors.New("telemetry item not found")
	// ErrUnsupported: this path cannot answer the question; never fabricated.
	ErrUnsupported = errors.New("telemetry query not supported by this adapter")
)

// Options tune one backend client. Zero values get safe defaults.
type Options struct {
	BaseURL          string
	Timeout          time.Duration // per request, default 5s
	MaxBytes         int64         // response cap, default 4 MiB
	MaxItems         int           // result cap (samples/lines/spans), default 5000
	FailureThreshold int           // consecutive failures that open the breaker, default 3
	OpenFor          time.Duration // breaker open duration, default 15s
	HTTP             *http.Client
	Schema           MetricSchema // edge request counter names, used by Prometheus.Observations
	Now              func() time.Time
	// Name labels the adapter in resilience metrics (prometheus|loki|tempo).
	Name string
	// MaxConcurrent bounds in-flight calls per backend (bulkhead, default 16); fail fast when full.
	MaxConcurrent int
	// RetryRatio caps retries as a fraction of requests (default 0.1).
	RetryRatio float64
	Bulkhead   *resilience.Bulkhead
	Retry      *resilience.RetryBudget
}

func (o *Options) defaults() {
	if o.Timeout <= 0 {
		o.Timeout = 5 * time.Second
	}
	if o.MaxBytes <= 0 {
		o.MaxBytes = 4 << 20
	}
	if o.MaxItems <= 0 {
		o.MaxItems = 5000
	}
	if o.FailureThreshold <= 0 {
		o.FailureThreshold = 3
	}
	if o.OpenFor <= 0 {
		o.OpenFor = 15 * time.Second
	}
	if o.HTTP == nil {
		o.HTTP = &http.Client{}
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	o.BaseURL = strings.TrimRight(o.BaseURL, "/")
	if o.Name == "" {
		o.Name = "telemetry"
	}
	if o.MaxConcurrent <= 0 {
		o.MaxConcurrent = 16
	}
	if o.RetryRatio <= 0 {
		o.RetryRatio = 0.1
	}
	if o.Bulkhead == nil {
		o.Bulkhead = resilience.NewBulkhead(o.Name, o.MaxConcurrent)
	}
	if o.Retry == nil {
		o.Retry = resilience.NewRetryBudget(o.Name, o.RetryRatio, 1)
	}
}

type client struct {
	o     Options
	mu    sync.Mutex
	fails int
	until time.Time
}

func newClient(o Options) *client { o.defaults(); return &client{o: o} }

func (c *client) allow() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.o.Now().Before(c.until) // after openFor one probe request goes through (half-open)
}

func (c *client) record(ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ok {
		c.fails, c.until = 0, time.Time{}
		return
	}
	c.fails++
	if c.fails >= c.o.FailureThreshold {
		c.until = c.o.Now().Add(c.o.OpenFor)
	}
}

// BreakerOpen reports whether calls are currently being short-circuited.
func (c *client) BreakerOpen() bool { return !c.allow() }

// get runs one bounded GET through the bulkhead, with at most one retry paid from the retry budget
// (only for unavailable backends; malformed or not-found answers never retry).
func (c *client) get(ctx context.Context, path string, q url.Values, out any) error {
	rel, err := c.o.Bulkhead.Acquire()
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer rel()
	c.o.Retry.OnRequest()
	err = c.doGet(ctx, path, q, out, false)
	if errors.Is(err, ErrUnavailable) && c.allow() && ctx.Err() == nil && c.o.Retry.AllowRetry() {
		err = c.doGet(ctx, path, q, out, true) // a retry does not count as a second breaker failure
	}
	return err
}

// doGet performs one bounded GET and decodes JSON into out (nil = discard).
func (c *client) doGet(ctx context.Context, path string, q url.Values, out any, retry bool) error {
	fail := func() {
		if !retry {
			c.record(false)
		}
	}
	if !c.allow() {
		return fmt.Errorf("%w: circuit breaker open", ErrUnavailable)
	}
	ctx, cancel := context.WithTimeout(ctx, c.o.Timeout)
	defer cancel()
	u := c.o.BaseURL + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return fmt.Errorf("%w: bad url", ErrUnavailable)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.o.HTTP.Do(req)
	if err != nil {
		fail()
		if errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("%w: timeout", ErrUnavailable)
		}
		return fmt.Errorf("%w: request failed", ErrUnavailable) // err text may embed the URL
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		c.record(true) // backend is healthy, the item is absent
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return ErrNotFound
	case resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests:
		fail()
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("%w: http %d", ErrUnavailable, resp.StatusCode)
	case resp.StatusCode >= 400:
		c.record(true) // our query is bad; the backend is fine
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("%w: http %d", ErrMalformed, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, c.o.MaxBytes+1))
	if err != nil {
		fail()
		return fmt.Errorf("%w: read failed", ErrUnavailable)
	}
	if int64(len(body)) > c.o.MaxBytes {
		c.record(true)
		return fmt.Errorf("%w: response exceeds %d bytes", ErrMalformed, c.o.MaxBytes)
	}
	c.record(true)
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("%w: invalid json", ErrMalformed)
	}
	return nil
}

// stepFor picks a query_range step so a window never returns more than ~maxPoints points per series.
func stepFor(start, end time.Time, floor time.Duration, maxPoints int) time.Duration {
	if floor <= 0 {
		floor = 15 * time.Second
	}
	d := end.Sub(start)
	step := d / time.Duration(maxPoints)
	if step < floor {
		step = floor
	}
	return step.Truncate(time.Second)
}
