package httpapi_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/remediation/gitpr"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/remediation/sim"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/app"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

type sagaEnv struct {
	*env
	git                          *gitpr.Adapter
	scenario, kind, name, field  string
	attributedValue, previousVal string
}

// newSagaEnv wires the gitpr adapter (a temp bare repo) and the Saga policy into the service.
func newSagaEnv(t *testing.T, cfg app.SagaConfig, swap bool) *sagaEnv {
	t.Helper()
	var g *gitpr.Adapter
	tweakDeps = func(d *app.Deps, s *sim.Sim) {
		var err error
		if g, err = gitpr.New(d.Scenarios, filepath.Join(t.TempDir(), "gitops.git"), s); err != nil {
			t.Fatal(err)
		}
		d.Remediation = g
		if !swap {
			d.Git, d.Saga = g, cfg
		}
	}
	t.Cleanup(func() { tweakDeps = nil })
	return &sagaEnv{env: newEnv(t, nil), git: g}
}

func (e *sagaEnv) attribute(scenario string) string {
	id := e.attributed(scenario)
	inc := e.expect(e.do("GET", "/incidents/"+id, "viewer", "", nil), 200, "")
	at := inc.M["attribution"].(map[string]any)
	e.scenario, e.kind, e.name, e.field = inc.M["scenario"].(string), at["object_kind"].(string), at["object_name"].(string), at["field"].(string)
	e.attributedValue, e.previousVal = at["current_value"].(string), at["previous_value"].(string)
	return id
}

func (e *sagaEnv) op(id, role, op string, code int, errCode string) resp {
	e.t.Helper()
	return e.expect(e.do("POST", "/incidents/"+id+"/remediation/git", role, e.key(), map[string]any{"op": op, "reason": "r"}), code, errCode)
}

func (e *sagaEnv) head(field string) string {
	e.t.Helper()
	v, err := e.git.HeadValue(context.Background(), e.scenario, e.kind, e.name, field)
	if err != nil {
		e.t.Fatal(err)
	}
	return v
}

func (e *sagaEnv) steps(id string) (order []string, status map[string]string) {
	r := e.do("GET", "/incidents/"+id+"/saga", "viewer", "", nil)
	status = map[string]string{}
	for _, s := range r.M["steps"].([]any) {
		m := s.(map[string]any)
		status[m["step"].(string)] = m["status"].(string)
	}
	return compensationOrder(e.do("GET", "/history/"+id, "viewer", "", nil).Raw), status
}

// compensationOrder lists the steps in the order their compensation was recorded.
func compensationOrder(hist []byte) []string {
	var out []string
	for _, ln := range strings.Split(string(hist), `"type":"saga_step"`)[1:] {
		if i := strings.Index(ln, `"status":"compensated`); i >= 0 && i < 400 {
			if j := strings.Index(ln, `"step":"`); j >= 0 {
				rest := ln[j+8:]
				out = append(out, rest[:strings.Index(rest, `"`)])
			}
		}
	}
	return out
}

func TestSagaHappyPath(t *testing.T) {
	e := newSagaEnv(t, app.SagaConfig{VerifyWindow: 15 * time.Minute}, false)
	id := e.attribute("D")
	open := e.op(id, "operator", "open", 201, "")
	if open.M["status"] != "awaiting_approval" || open.M["autonomy"] != "L1" || open.M["incident_status"] != "AWAITING_APPROVAL" {
		t.Fatalf("open: %s", open.Raw)
	}
	pr := open.M["pr"].(map[string]any)
	if pr["status"] != "open" || !strings.Contains(pr["diff"].(string), e.previousVal) || !strings.HasPrefix(pr["branch"].(string), "revert/") {
		t.Fatalf("pr: %v", pr)
	}
	if e.head(e.field) != e.attributedValue {
		t.Fatal("PR must not touch main before merge")
	}
	// approval missing -> 409, recorded; operator cannot approve
	e.op(id, "operator", "advance", 409, "APPROVAL_MISSING")
	e.op(id, "operator", "approve", 403, "FORBIDDEN")
	e.op(id, "approver", "approve", 200, "")
	done := e.op(id, "operator", "advance", 200, "")
	if done.M["status"] != "completed" || done.M["outcome"] != "completed" || done.M["incident_status"] != "VERIFYING" {
		t.Fatalf("advance: %s", done.Raw)
	}
	if e.head(e.field) != e.previousVal {
		t.Fatalf("main not reverted: %q", e.head(e.field))
	}
	if got := e.do("GET", "/incidents/"+id+"/saga", "viewer", "", nil); got.M["id"] != open.M["id"] || got.M["pr"].(map[string]any)["status"] != "merged" {
		t.Fatalf("saga: %s", got.Raw)
	}
	h := e.do("GET", "/history/"+id, "viewer", "", nil).Raw
	for _, step := range domain.SagaSteps {
		if !bytes.Contains(h, []byte(`"step":"`+string(step)+`"`)) {
			t.Fatalf("no saga_step for %s", step)
		}
	}
	v := e.expect(e.do("POST", "/incidents/"+id+"/verification", "operator", e.key(), map[string]any{}), 200, "")
	if measure(v.M)["cause_removed"] != true {
		t.Fatalf("verification: %s", v.Raw)
	}
	e.op(id, "operator", "advance", 409, "INVALID_TRANSITION") // terminal
}

func TestSagaViewerCannotOpenAndSimHasNoSaga(t *testing.T) {
	e := newSagaEnv(t, app.SagaConfig{VerifyWindow: time.Minute}, false)
	id := e.attribute("A")
	e.op(id, "viewer", "open", 403, "FORBIDDEN")
	e.expect(e.do("POST", "/incidents/"+id+"/remediation/git", "operator", e.key(), map[string]any{"op": "bogus"}), 400, "VALIDATION_FAILED")
	e.expect(e.do("GET", "/incidents/"+id+"/saga", "viewer", "", nil), 404, "NOT_FOUND")
	e.expect(e.do("POST", "/incidents/INC-nope/remediation/git", "operator", e.key(), map[string]any{"op": "open"}), 404, "NOT_FOUND")
	s := newSagaEnv(t, app.SagaConfig{}, true) // adapter without the Git port
	sid := s.attribute("A")
	s.op(sid, "operator", "open", 400, "VALIDATION_FAILED")
}

func TestSagaSyncWindowHoldsThenResumes(t *testing.T) {
	cfg := app.SagaConfig{VerifyWindow: 15 * time.Minute, Windows: []domain.SyncWindow{{Name: "freeze", Schedule: "0 9 * * *", Duration: 2 * time.Hour, Timezone: "UTC"}}}
	e := newSagaEnv(t, cfg, false) // clock 10:00 UTC is inside 09:00-11:00
	id := e.attribute("D")
	e.op(id, "operator", "open", 201, "")
	e.op(id, "approver", "approve", 200, "")
	held := e.op(id, "operator", "advance", 200, "")
	hold, _ := held.M["hold"].(map[string]any)
	if held.M["status"] != "held" || hold["guard"] != domain.GuardSyncWindow || held.M["incident_status"] != "EXECUTING" {
		t.Fatalf("held: %s", held.Raw)
	}
	if !bytes.Contains(e.do("GET", "/history/"+id, "viewer", "", nil).Raw, []byte(`"guard":"sync_window"`)) {
		t.Fatal("hold not recorded as a sync_window refusal")
	}
	if e.head(e.field) != e.previousVal { // merged, just not synced
		t.Fatal("PR should be merged while sync is held")
	}
	e.op(id, "operator", "advance", 200, "") // still inside the window: stays held
	if _, st := e.steps(id); st["sync"] != "held" {
		t.Fatalf("steps %v", st)
	}
	e.clock.Add(2 * time.Hour)
	done := e.op(id, "operator", "advance", 200, "")
	if done.M["status"] != "completed" || done.M["hold"] != nil {
		t.Fatalf("resume: %s", done.Raw)
	}
}

func TestSagaRevertConflictFieldLevel(t *testing.T) {
	// 1. same field changed again after the attributed commit: escalate with the conflicting values.
	e := newSagaEnv(t, app.SagaConfig{VerifyWindow: time.Minute}, false)
	id := e.attribute("D")
	if err := e.git.CommitField(context.Background(), e.scenario, e.kind, e.name, e.field, "77777", "EMERGENCY-1: tune again"); err != nil {
		t.Fatal(err)
	}
	r := e.op(id, "operator", "open", 201, "")
	c, _ := r.M["conflict"].(map[string]any)
	if r.M["status"] != "compensated" || r.M["outcome"] != "conflict" || c["ours"] != "77777" || c["base"] != e.attributedValue || c["theirs"] != e.previousVal || r.M["incident_status"] != "ESCALATED" {
		t.Fatalf("conflict: %s", r.Raw)
	}
	if e.head(e.field) != "77777" {
		t.Fatal("conflicting later edit must survive")
	}
	// 2. an unrelated field edited concurrently survives the revert (field-level, not whole-commit).
	e2 := newSagaEnv(t, app.SagaConfig{VerifyWindow: time.Minute}, false)
	id2 := e2.attribute("D")
	e2.op(id2, "operator", "open", 201, "")
	if err := e2.git.CommitField(context.Background(), e2.scenario, e2.kind, e2.name, "extra.http1MaxPendingRequests", "10", "EMERGENCY-2: cap queue"); err != nil {
		t.Fatal(err)
	}
	e2.op(id2, "approver", "approve", 200, "")
	if d := e2.op(id2, "operator", "advance", 200, ""); d.M["status"] != "completed" {
		t.Fatalf("advance: %s", d.Raw)
	}
	if e2.head(e2.field) != e2.previousVal || e2.head("extra.http1MaxPendingRequests") != "10" {
		t.Fatalf("field-level merge lost an edit: %q %q", e2.head(e2.field), e2.head("extra.http1MaxPendingRequests"))
	}
	// 3. the field changes again between PR open and merge: compensated at merge, PR closed.
	e3 := newSagaEnv(t, app.SagaConfig{VerifyWindow: time.Minute}, false)
	id3 := e3.attribute("D")
	e3.op(id3, "operator", "open", 201, "")
	e3.op(id3, "approver", "approve", 200, "")
	if err := e3.git.CommitField(context.Background(), e3.scenario, e3.kind, e3.name, e3.field, "99", "late edit"); err != nil {
		t.Fatal(err)
	}
	d := e3.op(id3, "operator", "advance", 200, "")
	if d.M["outcome"] != "conflict" || d.M["pr"].(map[string]any)["status"] != "open" {
		t.Fatalf("merge conflict: %s", d.Raw)
	}
	if pr, _ := e3.git.PR(d.M["pr"].(map[string]any)["id"].(string)); pr.Status != "closed" {
		t.Fatalf("PR %s", pr.Status)
	}
}

func TestSagaNoopWhenAlreadyReverted(t *testing.T) {
	e := newSagaEnv(t, app.SagaConfig{VerifyWindow: time.Minute}, false)
	id := e.attribute("D")
	if err := e.git.CommitField(context.Background(), e.scenario, e.kind, e.name, e.field, e.previousVal, "manual revert"); err != nil {
		t.Fatal(err)
	}
	r := e.op(id, "operator", "open", 201, "")
	if r.M["outcome"] != "noop" || r.M["status"] != "completed" || r.M["incident_status"] != "VERIFYING" {
		t.Fatalf("noop: %s", r.Raw)
	}
}

// Each failure compensates the executed steps in reverse order and leaves the repository and cluster restored.
func TestSagaCompensationInReverse(t *testing.T) {
	boom := errors.New("injected")
	cases := []struct {
		name    string
		fail    string // adapter operation to fail, or "drift"
		outcome string
		want    []string // compensation order
	}{
		{"open_pr", "open_pr", "failed", []string{"open_pr", "safety_chain"}},
		{"merge", "merge_pr", "failed", []string{"merge_pr", "approval", "open_pr", "safety_chain"}},
		{"sync", "sync", "failed", []string{"sync", "merge_pr", "approval", "open_pr", "safety_chain"}},
		{"verify regression", "drift", "regression", []string{"verify", "sync", "merge_pr", "approval", "open_pr", "safety_chain"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newSagaEnv(t, app.SagaConfig{VerifyWindow: 10 * time.Minute, SyncInterval: 10 * time.Minute}, false)
			id := e.attribute("D")
			if c.fail == "open_pr" {
				e.git.FailNext("open_pr", boom)
			}
			e.op(id, "operator", "open", 201, "")
			if c.fail != "open_pr" {
				e.op(id, "approver", "approve", 200, "")
				switch c.fail {
				case "drift":
					if err := e.git.InjectDrift(e.scenario, e.kind, e.name, e.field, e.attributedValue, 8*time.Minute); err != nil {
						t.Fatal(err)
					}
				default:
					e.git.FailNext(c.fail, boom)
				}
				r := e.op(id, "operator", "advance", 200, "")
				if r.M["outcome"] != c.outcome || r.M["status"] != "compensated" || r.M["incident_status"] != "ESCALATED" {
					t.Fatalf("advance: %s", r.Raw)
				}
				if c.fail == "drift" && r.M["regression"] == nil {
					t.Fatal("regression not recorded")
				}
			}
			order, st := e.steps(id)
			if strings.Join(order, ",") != strings.Join(c.want, ",") {
				t.Fatalf("compensation order %v want %v (%v)", order, c.want, st)
			}
			if e.head(e.field) != e.attributedValue {
				t.Fatalf("repository not restored: %q", e.head(e.field))
			}
			if c.fail == "open_pr" {
				if got := e.do("GET", "/incidents/"+id+"/saga", "viewer", "", nil); got.M["outcome"] != "failed" {
					t.Fatalf("saga %s %v", got.Raw, st)
				}
			}
			// a new saga can be opened after a compensated one
			e.op(id, "operator", "open", 409, "INVALID_TRANSITION") // incident is ESCALATED: needs a human reopen first
		})
	}
}

func TestSagaSafetyChainRefusalAndReject(t *testing.T) {
	e := newSagaEnv(t, app.SagaConfig{VerifyWindow: time.Minute}, false)
	id := e.attribute("D")
	e.expect(e.do("POST", "/control/kill-switch", "admin", e.key(), map[string]any{"engaged": true, "reason": "drill"}), 200, "")
	e.op(id, "operator", "open", 409, "INVALID_TRANSITION")
	if got := e.do("GET", "/incidents/"+id+"/saga", "viewer", "", nil); got.M["outcome"] != "refused" || got.M["steps"].([]any)[0].(map[string]any)["status"] != "failed" {
		t.Fatalf("saga %s", got.Raw)
	}
	// reject by an approver compensates and closes the PR
	r := newSagaEnv(t, app.SagaConfig{VerifyWindow: time.Minute}, false)
	rid := r.attribute("D")
	open := r.op(rid, "operator", "open", 201, "")
	r.op(rid, "operator", "reject", 403, "FORBIDDEN")
	rej := r.op(rid, "approver", "reject", 200, "")
	if rej.M["outcome"] != "rejected" || rej.M["incident_status"] != "NEEDS_REVIEW" {
		t.Fatalf("reject: %s", rej.Raw)
	}
	if pr, _ := r.git.PR(open.M["pr"].(map[string]any)["id"].(string)); pr.Status != "closed" {
		t.Fatalf("PR %s", pr.Status)
	}
}

func TestSagaReplayIdempotent(t *testing.T) {
	e := newSagaEnv(t, app.SagaConfig{VerifyWindow: time.Minute}, false)
	id := e.attribute("D")
	k := e.key()
	body := map[string]any{"op": "open"}
	first := e.expect(e.do("POST", "/incidents/"+id+"/remediation/git", "operator", k, body), 201, "")
	again := e.expect(e.do("POST", "/incidents/"+id+"/remediation/git", "operator", k, body), 200, "")
	if again.M["replayed"] != true || again.M["id"] != first.M["id"] {
		t.Fatalf("replay: %s", again.Raw)
	}
	e.expect(e.do("POST", "/incidents/"+id+"/remediation/git", "operator", k, map[string]any{"op": "abort", "reason": "x"}), 422, "IDEMPOTENCY_MISMATCH")
	if prs, _ := e.git.PRsWithKeyPrefix(first.M["id"].(string)); len(prs) != 1 {
		t.Fatalf("PRs %d", len(prs))
	}
	e.op(id, "approver", "approve", 200, "")
	ak := e.key()
	e.expect(e.do("POST", "/incidents/"+id+"/remediation/git", "operator", ak, map[string]any{"op": "advance"}), 200, "")
	rp := e.expect(e.do("POST", "/incidents/"+id+"/remediation/git", "operator", ak, map[string]any{"op": "advance"}), 200, "")
	if rp.M["replayed"] != true || rp.M["status"] != "completed" {
		t.Fatalf("advance replay: %s", rp.Raw)
	}
	// a fresh key on a completed saga does not redo steps
	e.op(id, "operator", "advance", 409, "INVALID_TRANSITION")
	if n := strings.Count(string(e.do("GET", "/history/"+id, "viewer", "", nil).Raw), `"step":"merge_pr","status":"done"`); n > 1 {
		t.Fatalf("merge recorded %d times", n)
	}
}

// Same incident, adapter swapped by config: both reach VERIFYING with the cause measurably removed;
// gitpr additionally leaves a merged field-level PR and the reverted value in the repository.
func TestAdapterSwapSimVsGitpr(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		s := newEnv(t, nil)
		sid := s.attributed("D")
		execRollback(s, sid)
		sv := s.expect(s.do("POST", "/incidents/"+sid+"/verification", "operator", s.key(), map[string]any{}), 200, "")

		g := newSagaEnv(t, app.SagaConfig{}, true)
		gid := g.attribute("D")
		execRollback(g.env, gid)
		gv := g.expect(g.do("POST", "/incidents/"+gid+"/verification", "operator", g.key(), map[string]any{}), 200, "")
		if measure(sv.M)["cause_removed"] != true || measure(gv.M)["cause_removed"] != true || sv.M["status"] != gv.M["status"] {
			t.Fatalf("sim %v gitpr %v", measure(sv.M), measure(gv.M))
		}
		if g.head(g.field) != g.previousVal {
			t.Fatalf("repo head %q want %q", g.head(g.field), g.previousVal)
		}
		prs, err := g.git.PRsWithKeyPrefix("")
		if err != nil || len(prs) == 0 || prs[0].Status != "merged" || prs[0].Diff == "" {
			t.Fatalf("prs %v %v", prs, err)
		}
	})
}

// Judges rename ids: nothing may be keyed on service, object or user names.
func TestSagaRenamedIds(t *testing.T) {
	forEachStore(t, func(t *testing.T) {
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, "corrected"), 0o700); err != nil {
			t.Fatal(err)
		}
		rep := strings.NewReplacer("payments-to-ledger", "vault-route", ".retries.attempts", ".retries.tries")
		for _, f := range []string{"index.json", "scenario-D.compact.json"} {
			b, err := os.ReadFile(filepath.Join(correctFx, f))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "corrected", f), []byte(rep.Replace(string(b))), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		var g *gitpr.Adapter
		tweakDeps = func(d *app.Deps, s *sim.Sim) {
			g, _ = gitpr.New(d.Scenarios, filepath.Join(t.TempDir(), "r.git"), s)
			d.Remediation, d.Git, d.Saga = g, g, app.SagaConfig{VerifyWindow: time.Minute}
		}
		t.Cleanup(func() { tweakDeps = nil })
		e := &sagaEnv{env: newEnvFx(t, nil, filepath.Join(root, "corrected")), git: g}
		id := e.attribute("D")
		if strings.Contains(e.name, "ledger") || strings.Contains(e.field, "attempts") {
			t.Fatalf("rename not applied: %s %s", e.name, e.field)
		}
		e.op(id, "operator", "open", 201, "")
		e.op(id, "approver", "approve", 200, "")
		if r := e.op(id, "operator", "advance", 200, ""); r.M["status"] != "completed" || e.head(e.field) != e.previousVal {
			t.Fatalf("renamed saga: %s", r.Raw)
		}
	})
}
