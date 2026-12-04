package notifylog

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestLogOnlyWritesStructuredLine(t *testing.T) {
	var buf bytes.Buffer
	n := New(Options{Log: slog.New(slog.NewJSONHandler(&buf, nil))})
	if err := n.Notify(context.Background(), "INC-1 ESCALATED", "status changed"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), `"subject":"INC-1 ESCALATED"`) {
		t.Fatalf("log: %s", buf.String())
	}
	if n.Notify(context.Background(), "", "x") == nil {
		t.Fatal("empty subject must be rejected")
	}
}

func TestWebhookPostsAndBreakerOpens(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1); w.WriteHeader(500) }))
	defer srv.Close()
	n := New(Options{Log: slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil)), WebhookURL: srv.URL, Threshold: 2, OpenFor: time.Minute})
	for i := 0; i < 4; i++ {
		if n.Notify(context.Background(), "s", "b") == nil {
			t.Fatal("5xx must surface as an error")
		}
	}
	before := hits.Load()
	_ = n.Notify(context.Background(), "s", "b")
	if hits.Load() != before {
		t.Fatal("open breaker must short-circuit the webhook")
	}
}

func TestWebhookTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(300 * time.Millisecond) }))
	defer srv.Close()
	n := New(Options{Log: slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil)), WebhookURL: srv.URL, Timeout: 50 * time.Millisecond})
	start := time.Now()
	if n.Notify(context.Background(), "s", "b") == nil {
		t.Fatal("timeout must error")
	}
	if time.Since(start) > 250*time.Millisecond {
		t.Fatal("timeout not enforced")
	}
}

func TestWebhookSuccess(t *testing.T) {
	var got atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got.Add(1); w.WriteHeader(204) }))
	defer srv.Close()
	n := New(Options{Log: slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil)), WebhookURL: srv.URL})
	if err := n.Notify(context.Background(), "s", "b"); err != nil || got.Load() != 1 {
		t.Fatalf("err=%v got=%d", err, got.Load())
	}
}
