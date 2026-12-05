package httpapi_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/httpapi"
)

var hookSeq int

const whSecret = "test-webhook-secret"

// hook posts a GitHub-style delivery to a router sharing the env's service.
func (e *env) hook(event, action, title, sig string) resp {
	e.t.Helper()
	return e.hookExtra(event, action, title, sig, nil)
}

// hookExtra is hook with extra top-level payload fields (e.g. a simulated Status change).
func (e *env) hookExtra(event, action, title, sig string, extra map[string]any) resp {
	e.t.Helper()
	p := map[string]any{"action": action, "issue": map[string]any{"id": 42, "title": title}, "sender": map[string]any{"login": "octocat"}}
	for k, v := range extra {
		p[k] = v
	}
	body, _ := json.Marshal(p)
	if sig == "valid" {
		m := hmac.New(sha256.New, []byte(whSecret))
		m.Write(body)
		sig = "sha256=" + hex.EncodeToString(m.Sum(nil))
	}
	h := httpapi.NewRouter(httpapi.Options{Service: e.svc, Instance: "api-t", GithubWebhookSecret: whSecret})
	req := httptest.NewRequest("POST", "/webhooks/github", bytes.NewReader(body))
	req.Header.Set("X-GitHub-Event", event)
	hookSeq++
	req.Header.Set("X-GitHub-Delivery", "test-delivery-"+strconv.Itoa(hookSeq))
	if sig != "" {
		req.Header.Set("X-Hub-Signature-256", sig)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	r := resp{Code: rec.Code, Raw: rec.Body.Bytes(), H: http.Header(rec.Header())}
	_ = json.Unmarshal(r.Raw, &r.M)
	return r
}

func TestGithubWebhookIssueClosedResolves(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, noCause{})
		id := e.attributed("A")
		if s := e.status(id); s != "NEEDS_REVIEW" {
			t.Fatalf("status %s", s)
		}
		title := id + " NEEDS_REVIEW"

		// bad / missing signature: 401, unchanged
		for _, sig := range []string{"", "sha256=deadbeef"} {
			e.expect(e.hook("issues", "closed", title, sig), 401, "")
		}
		if s := e.status(id); s != "NEEDS_REVIEW" {
			t.Fatalf("status changed to %s", s)
		}
		// not a close: ignored
		r := e.expect(e.hook("issues", "opened", title, "valid"), 200, "")
		if r.M["ignored"] != true || e.status(id) != "NEEDS_REVIEW" {
			t.Fatalf("opened not ignored: %s", r.Raw)
		}
		r = e.expect(e.hook("ping", "closed", title, "valid"), 200, "")
		if r.M["ignored"] != true {
			t.Fatalf("ping not ignored: %s", r.Raw)
		}
		// unknown incident: ignored 200
		r = e.expect(e.hook("issues", "closed", "INC-99999999 ESCALATED", "valid"), 200, "")
		if r.M["ignored"] != true || !strings.Contains(r.M["reason"].(string), "not found") {
			t.Fatalf("unknown: %s", r.Raw)
		}
		// valid close resolves
		r = e.expect(e.hook("issues", "closed", title, "valid"), 200, "")
		if r.M["incident"] != id || r.M["status"] != "RESOLVED" || e.status(id) != "RESOLVED" {
			t.Fatalf("resolve: %s status=%s", r.Raw, e.status(id))
		}
		if len(e.events(id, "incident_resolved")) != 1 {
			t.Fatal("expected one resolved history event")
		}
		// already resolved: idempotent
		r = e.expect(e.hook("issues", "closed", title, "valid"), 200, "")
		if r.M["status"] != "RESOLVED" || e.status(id) != "RESOLVED" || len(e.events(id, "incident_resolved")) != 1 {
			t.Fatalf("idempotent: %s", r.Raw)
		}
	})
}

// hookGzip posts the same delivery gzip-compressed, as GitHub does when the
// payload exceeds its plain-text threshold: signature covers the wire bytes.
func (e *env) hookGzip(event, action, title string) resp {
	e.t.Helper()
	p := map[string]any{"action": action, "issue": map[string]any{"id": 42, "title": title}, "sender": map[string]any{"login": "octocat"}}
	body, _ := json.Marshal(p)
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(body); err != nil {
		e.t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		e.t.Fatal(err)
	}
	m := hmac.New(sha256.New, []byte(whSecret))
	m.Write(buf.Bytes())
	h := httpapi.NewRouter(httpapi.Options{Service: e.svc, Instance: "api-t", GithubWebhookSecret: whSecret})
	req := httptest.NewRequest("POST", "/webhooks/github", bytes.NewReader(buf.Bytes()))
	req.Header.Set("X-GitHub-Event", event)
	req.Header.Set("Content-Encoding", "gzip")
	hookSeq++
	req.Header.Set("X-GitHub-Delivery", "test-delivery-"+strconv.Itoa(hookSeq))
	req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(m.Sum(nil)))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	r := resp{Code: rec.Code, Raw: rec.Body.Bytes(), H: http.Header(rec.Header())}
	_ = json.Unmarshal(r.Raw, &r.M)
	return r
}

func TestGithubWebhookGzipBody(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, noCause{})
		id := e.attributed("A")
		title := id + " NEEDS_REVIEW"
		// a gzipped close must resolve, not fall through to "not an issues event"
		r := e.expect(e.hookGzip("issues", "closed", title), 200, "")
		if r.M["incident"] != id || r.M["status"] != "RESOLVED" || e.status(id) != "RESOLVED" {
			t.Fatalf("gzip resolve: %s status=%s", r.Raw, e.status(id))
		}
		// a gzipped body with a bad signature is still 401
		body := []byte(`{"action":"closed"}`)
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		if _, err := zw.Write(body); err != nil {
			e.t.Fatal(err)
		}
		if err := zw.Close(); err != nil {
			e.t.Fatal(err)
		}
		h := httpapi.NewRouter(httpapi.Options{Service: e.svc, Instance: "api-t", GithubWebhookSecret: whSecret})
		req := httptest.NewRequest("POST", "/webhooks/github", bytes.NewReader(buf.Bytes()))
		req.Header.Set("X-GitHub-Event", "issues")
		req.Header.Set("Content-Encoding", "gzip")
		req.Header.Set("X-Hub-Signature-256", "sha256=deadbeef")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 401 {
			t.Fatalf("bad sig gzip: %d %s", rec.Code, rec.Body.String())
		}
	})
}

func TestGithubWebhookReopenAndStatus(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		e := newEnv(t, noCause{})
		id := e.attributed("A")
		title := id + " NEEDS_REVIEW"

		// reopened on an active incident: 200 no-op
		r := e.expect(e.hook("issues", "reopened", title, "valid"), 200, "")
		if r.M["status"] != "NEEDS_REVIEW" || len(e.events(id, "incident_reopened")) != 0 {
			t.Fatalf("reopen active: %s", r.Raw)
		}
		// unmapped status: ignored, unchanged
		r = e.expect(e.hookExtra("issues", "edited", title, "valid", map[string]any{"status": "weird"}), 200, "")
		if r.M["ignored"] != true || e.status(id) != "NEEDS_REVIEW" {
			t.Fatalf("unmapped: %s", r.Raw)
		}
		// mapped status moves the incident
		r = e.expect(e.hookExtra("issues", "edited", title, "valid", map[string]any{"changes": map[string]any{"status": map[string]any{"to": "In progress"}}}), 200, "")
		if r.M["status"] != "EXECUTING" || e.status(id) != "EXECUTING" || len(e.events(id, "incident_status_set")) != 1 {
			t.Fatalf("in progress: %s", r.Raw)
		}
		r = e.expect(e.hookExtra("issues", "edited", title, "valid", map[string]any{"status": "In review"}), 200, "")
		if r.M["status"] != "NEEDS_REVIEW" || e.status(id) != "NEEDS_REVIEW" {
			t.Fatalf("in review: %s", r.Raw)
		}
		// bad signature still 401
		e.expect(e.hookExtra("issues", "edited", title, "sha256=00", map[string]any{"status": "done"}), 401, "")
		// done resolves; reopen brings it back to NEEDS_REVIEW
		r = e.expect(e.hookExtra("issues", "edited", title, "valid", map[string]any{"status": "Done"}), 200, "")
		if r.M["status"] != "RESOLVED" || e.status(id) != "RESOLVED" {
			t.Fatalf("done: %s", r.Raw)
		}
		r = e.expect(e.hook("issues", "reopened", title, "valid"), 200, "")
		if r.M["status"] != "NEEDS_REVIEW" || e.status(id) != "NEEDS_REVIEW" || len(e.events(id, "incident_reopened")) != 1 {
			t.Fatalf("reopen resolved: %s", r.Raw)
		}
		// unknown incident on a status change: ignored 200
		r = e.expect(e.hookExtra("issues", "edited", "INC-99999999 x", "valid", map[string]any{"status": "in review"}), 200, "")
		if r.M["ignored"] != true {
			t.Fatalf("unknown: %s", r.Raw)
		}
	})
}

func TestSetStatusFromIssueTargets(t *testing.T) {
	e := newEnv(t, noCause{})
	id := e.attributed("A")
	ctx := context.Background()
	if _, err := e.svc.SetStatusFromIssue(ctx, id, "BOGUS", "octocat", "", "k-bogus"); err == nil {
		t.Fatal("expected error for unknown target")
	}
	if _, err := e.svc.SetStatusFromIssue(ctx, id, "PLANNING", "octocat", "", "k-plan"); err != nil {
		t.Fatal(err)
	}
	if s := e.status(id); s != "PLANNING" {
		t.Fatalf("status %s", s)
	}
	if _, err := e.svc.SetStatusFromIssue(ctx, id, "PLANNING", "octocat", "", "k-plan2"); err != nil {
		t.Fatal(err)
	}
	if n := len(e.events(id, "incident_status_set")); n != 1 {
		t.Fatalf("same-status set should be a no-op, events=%d", n)
	}
}
