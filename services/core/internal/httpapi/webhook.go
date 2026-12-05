package httpapi

import (
	"bytes"
	"compress/gzip"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/app"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

var (
	incidentRe = regexp.MustCompile(`INC-[0-9]+`)
	keySafeRe  = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,100}$`)
)

// verifyGithubSignature checks "sha256=<hex>" against HMAC-SHA256(body, secret) in constant time.
// An empty secret or a malformed/missing header never verifies.
func verifyGithubSignature(secret string, body []byte, header string) bool {
	if secret == "" {
		return false
	}
	hexSig, ok := strings.CutPrefix(header, "sha256=")
	if !ok {
		return false
	}
	got, err := hex.DecodeString(hexSig)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hmac.Equal(got, mac.Sum(nil))
}

type issueEvent struct {
	Action string `json:"action"`
	Issue  struct {
		ID          int64  `json:"id"`
		Number      int64  `json:"number"`
		Title       string `json:"title"`
		State       string `json:"state"`
		StateReason string `json:"state_reason"`
	} `json:"issue"`
	Sender struct {
		Login string `json:"login"`
	} `json:"sender"`
}

// githubStatusToIncident maps a lowercased GitHub issue Status to the incident status it sets.
var githubStatusToIncident = map[string]domain.Status{
	"backlog":     domain.StatusDetected,
	"todo":        domain.StatusDetected,
	"in progress": domain.StatusExecuting,
	"in review":   domain.StatusNeedsReview,
	"done":        domain.StatusResolved,
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}

func compactJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return clip(string(b), 300)
}

// statusKeys returns sorted keys of m containing "status" (case-insensitive) with their values.
func statusKeys(m map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		if strings.Contains(strings.ToLower(k), "status") {
			out[k] = v
		}
	}
	return out
}

// logWebhookDiscovery logs the shape of an authentic delivery (never the secret, signature or full body)
// so the location of the GitHub issue Status field can be read from the logs.
func (s *server) logWebhookDiscovery(r *http.Request, ev issueEvent, raw map[string]any) {
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	issue, _ := raw["issue"].(map[string]any)
	st := map[string]any{}
	if v := statusKeys(raw); len(v) > 0 {
		st["top"] = v
	}
	if v := statusKeys(issue); len(v) > 0 {
		st["issue"] = v
	}
	s.o.Log.InfoContext(r.Context(), "github webhook received",
		"event", clip(r.Header.Get("X-GitHub-Event"), 40),
		"action", clip(ev.Action, 40),
		"issue_number", ev.Issue.Number,
		"issue_state", clip(ev.Issue.State, 20),
		"issue_state_reason", clip(ev.Issue.StateReason, 40),
		"top_keys", clip(strings.Join(keys, ","), 300),
		"changes", compactJSON(raw["changes"]),
		"issue_type", compactJSON(issue["type"]),
		"status_fields", compactJSON(st))
}

// statusString extracts a status label from a string or an object like {"name":..} / {"to":..}.
func statusString(v any) string {
	switch t := v.(type) {
	case string:
		return strings.ToLower(strings.TrimSpace(t))
	case map[string]any:
		for _, k := range []string{"to", "name", "value", "title"} {
			if x, ok := t[k]; ok {
				if str := statusString(x); str != "" {
					return str
				}
			}
		}
	}
	return ""
}

// detectGithubStatus looks for an issue Status at the likely locations: top-level "status",
// issue.status, and any "status"-named entry under "changes". Returns "" when none is found.
func detectGithubStatus(raw map[string]any) string {
	if v := statusString(raw["status"]); v != "" {
		return v
	}
	if issue, ok := raw["issue"].(map[string]any); ok {
		if v := statusString(issue["status"]); v != "" {
			return v
		}
	}
	if ch, ok := raw["changes"].(map[string]any); ok {
		keys := make([]string, 0, len(ch))
		for k := range ch {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if strings.Contains(strings.ToLower(k), "status") {
				if v := statusString(ch[k]); v != "" {
					return v
				}
			}
		}
	}
	return ""
}

// decodeWebhookBody inflates a gzip-encoded delivery. The signature check already
// passed on the transmitted bytes, so a corrupt stream here is a client error:
// the reader stops at maxBody to keep a decompression bomb bounded.
func decodeWebhookBody(w http.ResponseWriter, r *http.Request, body []byte) ([]byte, error) {
	if !strings.Contains(strings.ToLower(r.Header.Get("Content-Encoding")), "gzip") {
		return body, nil
	}
	zr, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	defer func() { _ = zr.Close() }()
	out, err := io.ReadAll(http.MaxBytesReader(w, zr, maxBody))
	if err != nil {
		return nil, err
	}
	return out, nil
}

// githubWebhook syncs an incident with its auto-filed GitHub issue (close, reopen, Status change).
// Called by GitHub (no console role); authenticity comes solely from the HMAC signature.
// Every authentic, well-formed delivery gets a 2xx so GitHub does not retry or disable the hook.
func (s *server) githubWebhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		writeJSON(w, http.StatusRequestEntityTooLarge, errBody{Error: domain.CodeValidationFailed, Message: "request body too large or unreadable"})
		return
	}
	if !verifyGithubSignature(s.o.GithubWebhookSecret, body, r.Header.Get("X-Hub-Signature-256")) {
		writeJSON(w, http.StatusUnauthorized, errBody{Error: "UNAUTHORIZED", Message: "invalid webhook signature"})
		return
	}
	// GitHub signs the bytes it transmits, so verification runs before decoding;
	// a gzipped body must then be inflated or json.Unmarshal sees binary garbage.
	if body, err = decodeWebhookBody(w, r, body); err != nil {
		writeJSON(w, http.StatusRequestEntityTooLarge, errBody{Error: domain.CodeValidationFailed, Message: "request body too large or unreadable"})
		return
	}
	var ev issueEvent
	var raw map[string]any
	if err := json.Unmarshal(body, &ev); err != nil {
		ev = issueEvent{}
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		raw = nil
	}
	s.logWebhookDiscovery(r, ev, raw)
	if r.Header.Get("X-GitHub-Event") != "issues" || raw == nil {
		writeJSON(w, http.StatusOK, map[string]any{"ignored": true, "reason": "not an issues event"})
		return
	}
	var target domain.Status
	if gs := detectGithubStatus(raw); gs != "" {
		target = githubStatusToIncident[gs]
	}
	if target == "" && ev.Action != "closed" && ev.Action != "reopened" {
		writeJSON(w, http.StatusOK, map[string]any{"ignored": true, "reason": "action " + clip(ev.Action, 40) + " not handled"})
		return
	}
	id := incidentRe.FindString(ev.Issue.Title)
	if id == "" {
		writeJSON(w, http.StatusOK, map[string]any{"ignored": true, "reason": "no incident id in issue title"})
		return
	}
	actor := ev.Sender.Login
	if actor == "" || len(actor) > 100 {
		actor = "unknown"
	}
	key := "gh-issue-" + strconv.FormatInt(ev.Issue.ID, 10)
	if d := r.Header.Get("X-GitHub-Delivery"); keySafeRe.MatchString(d) {
		key = "gh-delivery-" + d // redelivery of the same delivery replays; a later reopen+close is a new delivery
	}
	var res app.Result
	switch {
	case target != "":
		res, err = s.o.Service.SetStatusFromIssue(r.Context(), id, target, actor, "", key)
	case ev.Action == "reopened":
		res, err = s.o.Service.ReopenFromIssue(r.Context(), id, actor, "", key)
	default:
		res, err = s.o.Service.ResolveFromIssue(r.Context(), id, actor, "", key)
	}
	// report the incident's resulting status (a no-op leaves it unchanged)
	var out struct {
		Status string `json:"status"`
	}
	if jerr := json.Unmarshal(res.Body, &out); jerr != nil {
		out.Status = ""
	}
	final := out.Status
	var nf *domain.NotFoundError
	var it *domain.InvalidTransitionError
	switch {
	case errors.As(err, &nf):
		writeJSON(w, http.StatusOK, map[string]any{"ignored": true, "reason": "incident not found"})
	case errors.As(err, &it):
		writeJSON(w, http.StatusOK, map[string]any{"ignored": true, "reason": "incident status " + string(it.From) + " cannot be changed by this issue event"})
	case err != nil:
		s.fail(w, r, err)
	default:
		writeJSON(w, http.StatusOK, map[string]any{"incident": id, "status": final})
	}
}
