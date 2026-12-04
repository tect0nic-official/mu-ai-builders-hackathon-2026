package httpapi_test

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/httpapi"
)

const whSecret = "test-webhook-secret"

// hook posts a GitHub-style delivery to a router sharing the env's service.
func (e *env) hook(event, action, title, sig string) resp {
	e.t.Helper()
	body, _ := json.Marshal(map[string]any{"action": action, "issue": map[string]any{"id": 42, "title": title}, "sender": map[string]any{"login": "octocat"}})
	if sig == "valid" {
		m := hmac.New(sha256.New, []byte(whSecret))
		m.Write(body)
		sig = "sha256=" + hex.EncodeToString(m.Sum(nil))
	}
	h := httpapi.NewRouter(httpapi.Options{Service: e.svc, Instance: "api-t", GithubWebhookSecret: whSecret})
	req := httptest.NewRequest("POST", "/webhooks/github", bytes.NewReader(body))
	req.Header.Set("X-GitHub-Event", event)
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
