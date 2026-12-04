package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"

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
		ID     int64  `json:"id"`
		Number int64  `json:"number"`
		Title  string `json:"title"`
	} `json:"issue"`
	Sender struct {
		Login string `json:"login"`
	} `json:"sender"`
}

// githubWebhook resolves the incident behind an auto-filed issue when that issue is closed.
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
	if r.Header.Get("X-GitHub-Event") != "issues" {
		writeJSON(w, http.StatusOK, map[string]any{"ignored": true})
		return
	}
	var ev issueEvent
	if err := json.Unmarshal(body, &ev); err != nil || ev.Action != "closed" {
		writeJSON(w, http.StatusOK, map[string]any{"ignored": true})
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
	_, err = s.o.Service.ResolveFromIssue(r.Context(), id, actor, "", key)
	var nf *domain.NotFoundError
	var it *domain.InvalidTransitionError
	switch {
	case errors.As(err, &nf):
		writeJSON(w, http.StatusOK, map[string]any{"ignored": true, "reason": "incident not found"})
	case errors.As(err, &it):
		writeJSON(w, http.StatusOK, map[string]any{"ignored": true, "reason": "incident status " + string(it.From) + " is not resolvable from an issue close"})
	case err != nil:
		s.fail(w, r, err)
	default:
		writeJSON(w, http.StatusOK, map[string]any{"incident": id, "status": string(domain.StatusResolved)})
	}
}
