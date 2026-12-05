// Package notifygithub implements ports.Notification by filing a GitHub issue when an incident
// reaches a human-needed state (ESCALATED or NEEDS_REVIEW) and commenting on it for later activity.
// It is a no-op without token/repo.
package notifygithub

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Options configure the adapter.
type Options struct {
	Repo       string // owner/name
	Token      string
	Log        *slog.Logger
	HTTPClient *http.Client
	BaseURL    string // default https://api.github.com
}

// Adapter files GitHub issues.
type Adapter struct {
	Repo, Token string
	log         *slog.Logger
	http        *http.Client
	base        string
	once        sync.Once
}

// New builds the adapter with safe defaults.
func New(o Options) *Adapter {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.HTTPClient == nil {
		o.HTTPClient = &http.Client{Timeout: 3 * time.Second}
	}
	if o.BaseURL == "" {
		o.BaseURL = "https://api.github.com"
	}
	return &Adapter{Repo: o.Repo, Token: o.Token, log: o.Log, http: o.HTTPClient, base: strings.TrimRight(o.BaseURL, "/")}
}

var states = []string{"ESCALATED", "NEEDS_REVIEW"}

var incRe = regexp.MustCompile(`INC-[0-9]+`)

// Notify creates an issue for ESCALATED / NEEDS_REVIEW subjects. Any other incident activity is
// posted as a comment on the incident's existing issue (skipped if the incident has none).
func (a *Adapter) Notify(ctx context.Context, subject, body string) error {
	if a.Token == "" || a.Repo == "" {
		a.once.Do(func() { a.log.Info("github issue notifier disabled: PAT_TOKEN or GITHUB_ISSUE_REPO unset") })
		return nil
	}
	id := incRe.FindString(subject)
	if id == "" {
		return nil
	}
	state := ""
	for _, s := range states {
		if strings.HasSuffix(subject, " "+s) {
			state = s
		}
	}
	if state == "" {
		n, found := a.findIssue(ctx, id)
		if !found || n <= 0 {
			return nil
		}
		text := "**" + clean(subject, 200) + "**"
		if b := clean(body, 2000); b != "" {
			text += "\n\n" + b
		}
		text += "\n\n_\u2014 CHA-BAGAN OPS AI_"
		if err := a.comment(ctx, n, text); err != nil {
			a.log.Warn("github issue comment failed", "incident", id, "err", err)
			return err
		}
		return nil
	}
	if _, found := a.findIssue(ctx, id); found {
		return nil
	}
	payload, err := json.Marshal(map[string]any{
		"title":  clean(subject, 200),
		"body":   clean(body, 4000) + "\n\n_Filed automatically by CHA-BAGAN OPS AI._",
		"labels": []string{"incident", strings.ToLower(state)},
	})
	if err != nil {
		return err
	}
	req, err := a.newReq(ctx, http.MethodPost, a.base+"/repos/"+a.Repo+"/issues", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.http.Do(req)
	if err != nil {
		return fmt.Errorf("github issue create: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("github issue create: status %d: %s", resp.StatusCode, clean(string(b), 300))
	}
	return nil
}

// comment posts a comment on an existing issue.
func (a *Adapter) comment(ctx context.Context, number int, body string) error {
	payload, err := json.Marshal(map[string]string{"body": body})
	if err != nil {
		return err
	}
	u := fmt.Sprintf("%s/repos/%s/issues/%d/comments", a.base, a.Repo, number)
	req, err := a.newReq(ctx, http.MethodPost, u, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.http.Do(req)
	if err != nil {
		return fmt.Errorf("github issue comment: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("github issue comment: status %d: %s", resp.StatusCode, clean(string(b), 300))
	}
	return nil
}

func (a *Adapter) newReq(ctx context.Context, method, u string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+a.Token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "cha-bagan-ops")
	return req, nil
}

// findIssue looks up the issue titled with the incident id (best-effort) and returns its number.
func (a *Adapter) findIssue(ctx context.Context, id string) (int, bool) {
	q := "repo:" + a.Repo + " in:title " + id + " type:issue"
	req, err := a.newReq(ctx, http.MethodGet, a.base+"/search/issues?q="+url.QueryEscape(q), nil)
	if err != nil {
		a.log.Warn("github issue lookup failed", "err", err)
		return 0, false
	}
	resp, err := a.http.Do(req)
	if err != nil {
		a.log.Warn("github issue lookup failed", "err", err)
		return 0, false
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		a.log.Warn("github issue lookup failed", "status", resp.StatusCode)
		return 0, false
	}
	var out struct {
		Items []struct {
			Number int    `json:"number"`
			Title  string `json:"title"`
		} `json:"items"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		a.log.Warn("github issue lookup decode failed", "err", err)
		return 0, false
	}
	for _, it := range out.Items {
		if strings.Contains(it.Title, id) {
			return it.Number, true
		}
	}
	return 0, false
}

// clean strips control chars, collapses whitespace and caps to n runes.
func clean(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		s = string(r[:n])
	}
	return s
}
