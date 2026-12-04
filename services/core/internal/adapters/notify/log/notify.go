// Package notifylog implements ports.Notification: structured log lines, plus an optional webhook
// (NOTIFY_WEBHOOK_URL) protected by a timeout, bulkhead, retry budget and circuit breaker.
package notifylog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/resilience"
)

// Options configure the notifier. Zero values get safe defaults.
type Options struct {
	Log           *slog.Logger
	WebhookURL    string        // empty = log only
	Timeout       time.Duration // per webhook call, default 2s
	MaxConcurrent int           // bulkhead, default 4
	RetryRatio    float64       // retry budget, default 0.1
	Threshold     int           // breaker failures, default 3
	OpenFor       time.Duration // breaker open time, default 30s
	HTTP          *http.Client
}

type Notifier struct {
	o Options
	g *resilience.Guard
}

func New(o Options) *Notifier {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Timeout <= 0 {
		o.Timeout = 2 * time.Second
	}
	if o.MaxConcurrent <= 0 {
		o.MaxConcurrent = 4
	}
	if o.RetryRatio <= 0 {
		o.RetryRatio = 0.1
	}
	if o.Threshold <= 0 {
		o.Threshold = 3
	}
	if o.OpenFor <= 0 {
		o.OpenFor = 30 * time.Second
	}
	if o.HTTP == nil {
		o.HTTP = &http.Client{}
	}
	return &Notifier{o: o, g: resilience.NewGuard("notify", o.MaxConcurrent, o.RetryRatio, o.Threshold, o.OpenFor)}
}

var errWebhook = errors.New("notify webhook failed")

// Notify always logs; when a webhook is configured it also posts there. A webhook failure is
// returned (wrapped) after the log line is written, so notification never blocks the caller for long.
func (n *Notifier) Notify(ctx context.Context, subject, body string) error {
	if subject == "" {
		return errors.New("notification subject required")
	}
	n.o.Log.InfoContext(ctx, "notification", "subject", subject, "body", body)
	if n.o.WebhookURL == "" {
		return nil
	}
	payload, _ := json.Marshal(map[string]string{"subject": subject, "body": body, "at": time.Now().UTC().Format(time.RFC3339)})
	err := n.g.Call(ctx, func(ctx context.Context) error { return n.post(ctx, payload) }, func(err error) bool { return errors.Is(err, errWebhook) })
	if err != nil {
		n.o.Log.WarnContext(ctx, "notification webhook failed", "subject", subject, "err", err)
		return fmt.Errorf("%w: %v", errWebhook, err)
	}
	return nil
}

func (n *Notifier) post(ctx context.Context, payload []byte) error {
	ctx, cancel := context.WithTimeout(ctx, n.o.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.o.WebhookURL, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("%w: bad url", errWebhook)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := n.o.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("%w: request failed", errWebhook) // err text may embed the URL
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%w: http %d", errWebhook, resp.StatusCode)
	}
	return nil
}
