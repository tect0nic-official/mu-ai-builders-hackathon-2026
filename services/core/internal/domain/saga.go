package domain

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// SagaStep names one step of the R11 Git remediation Saga, in execution order.
type SagaStep string

const (
	SagaStepSafety   SagaStep = "safety_chain"
	SagaStepOpenPR   SagaStep = "open_pr"
	SagaStepApproval SagaStep = "approval"
	SagaStepMerge    SagaStep = "merge_pr"
	SagaStepSync     SagaStep = "sync"
	SagaStepVerify   SagaStep = "verify"
)

// SagaSteps is the fixed execution order. Compensation runs it in reverse.
var SagaSteps = []SagaStep{SagaStepSafety, SagaStepOpenPR, SagaStepApproval, SagaStepMerge, SagaStepSync, SagaStepVerify}

type SagaStepStatus string

const (
	StepPending            SagaStepStatus = "pending"
	StepDone               SagaStepStatus = "done"
	StepFailed             SagaStepStatus = "failed"
	StepHeld               SagaStepStatus = "held"
	StepCompensated        SagaStepStatus = "compensated"
	StepCompensationFailed SagaStepStatus = "compensation_failed"
)

type SagaStatus string

const (
	SagaAwaitingApproval SagaStatus = "awaiting_approval"
	SagaRunning          SagaStatus = "running"
	SagaHeld             SagaStatus = "held"
	SagaCompleted        SagaStatus = "completed"
	SagaCompensated      SagaStatus = "compensated"
)

// Terminal reports whether no further step can run.
func (s SagaStatus) Terminal() bool { return s == SagaCompleted || s == SagaCompensated }

// SagaStepState is the persisted state of one step.
type SagaStepState struct {
	Step   SagaStep       `json:"step"`
	Status SagaStepStatus `json:"status"`
	Detail string         `json:"detail,omitempty"`
	At     time.Time      `json:"at"`
}

// PullRequest is the local record of a Git revert PR.
type PullRequest struct {
	ID        string `json:"id"`
	Key       string `json:"key,omitempty"`
	Branch    string `json:"branch"`
	Path      string `json:"path"`
	Field     string `json:"field"`
	From      string `json:"from"` // value on the base branch when the PR was opened
	To        string `json:"to"`   // reverted value
	Diff      string `json:"diff"`
	Status    string `json:"status"` // open | merged | closed
	BaseSHA   string `json:"base_sha,omitempty"`
	MergedSHA string `json:"merged_sha,omitempty"`
}

// RevertConflict is a field changed again after the attributed commit.
type RevertConflict struct {
	Field  string `json:"field"`
	Base   string `json:"base"`   // value written by the attributed commit
	Ours   string `json:"ours"`   // value at the repository head now
	Theirs string `json:"theirs"` // value the revert wants (the pre-change value)
}

func (c RevertConflict) Error() string {
	return fmt.Sprintf("revert conflict on %s: attributed value %q, head now %q, revert wants %q", c.Field, c.Base, c.Ours, c.Theirs)
}

// SagaApproval is the named human decision on the revert PR.
type SagaApproval struct {
	Approver string    `json:"approver"`
	Reason   string    `json:"reason"`
	At       time.Time `json:"at"`
}

// SagaHold explains a step parked by a guard (e.g. a closed sync window).
type SagaHold struct {
	Guard  string `json:"guard"`
	Reason string `json:"reason"`
}

// Saga is the persisted state of one Git remediation.
type Saga struct {
	ID             string          `json:"id"`
	IncidentID     string          `json:"incident_id"`
	Status         SagaStatus      `json:"status"`
	Outcome        string          `json:"outcome,omitempty"` // completed|noop|conflict|regression|failed|rejected|aborted|refused
	Autonomy       Autonomy        `json:"autonomy"`
	ObjectKind     string          `json:"object_kind"`
	ObjectName     string          `json:"object_name"`
	Field          string          `json:"field"`
	AttributedTo   string          `json:"attributed_value"` // value the attributed change wrote
	RevertTo       string          `json:"revert_to"`        // value the revert restores
	Steps          []SagaStepState `json:"steps"`
	PR             *PullRequest    `json:"pr,omitempty"`
	Approval       *SagaApproval   `json:"approval,omitempty"`
	Conflict       *RevertConflict `json:"conflict,omitempty"`
	Hold           *SagaHold       `json:"hold,omitempty"`
	Prediction     string          `json:"prediction,omitempty"`
	Regression     string          `json:"regression,omitempty"`
	Notes          []string        `json:"notes,omitempty"`
	IncidentStatus Status          `json:"incident_status,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

// Step returns the state of s, or nil.
func (g *Saga) Step(s SagaStep) *SagaStepState {
	for i := range g.Steps {
		if g.Steps[i].Step == s {
			return &g.Steps[i]
		}
	}
	return nil
}

// NewSaga starts every step pending.
func NewSaga(id, incident string, at time.Time) Saga {
	g := Saga{ID: id, IncidentID: incident, Status: SagaRunning, Autonomy: L1, CreatedAt: at, UpdatedAt: at}
	for _, s := range SagaSteps {
		g.Steps = append(g.Steps, SagaStepState{Step: s, Status: StepPending, At: at})
	}
	return g
}

// MergeKind is the outcome of a field-level three-way merge.
type MergeKind string

const (
	MergeClean    MergeKind = "clean"    // head still holds the attributed value: apply the revert
	MergeNoop     MergeKind = "noop"     // head already holds the reverted value
	MergeConflict MergeKind = "conflict" // the field changed again to something else
)

// Merge3 is a field-level three-way merge. base is the value the attributed change wrote,
// ours the value at head, theirs the value the revert wants. Unrelated fields never reach this
// function: they are untouched because only the attributed field is edited.
func Merge3(base, ours, theirs string) (string, MergeKind) {
	if ours == theirs {
		return ours, MergeNoop
	}
	if ours == base {
		return theirs, MergeClean
	}
	return ours, MergeConflict
}

// SyncWindow is a deny window of a GitOps controller: a daily cron start plus a duration.
type SyncWindow struct {
	Name     string        `json:"name"`
	Schedule string        `json:"schedule"` // "M H * * *"
	Duration time.Duration `json:"duration"`
	Timezone string        `json:"timezone"`
}

func (w SyncWindow) startAt(day time.Time) (time.Time, error) {
	f := strings.Fields(w.Schedule)
	if len(f) != 5 || f[2] != "*" || f[3] != "*" || f[4] != "*" {
		return time.Time{}, fmt.Errorf("sync window %q: schedule must be \"M H * * *\"", w.Name)
	}
	m, err1 := strconv.Atoi(f[0])
	h, err2 := strconv.Atoi(f[1])
	if err1 != nil || err2 != nil || m < 0 || m > 59 || h < 0 || h > 23 {
		return time.Time{}, fmt.Errorf("sync window %q: invalid schedule %q", w.Name, w.Schedule)
	}
	return time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, day.Location()), nil
}

// Validate checks the schedule, duration and timezone.
func (w SyncWindow) Validate() error {
	if w.Duration <= 0 {
		return fmt.Errorf("sync window %q: duration must be positive", w.Name)
	}
	if w.Timezone != "" {
		if _, err := time.LoadLocation(w.Timezone); err != nil {
			return fmt.Errorf("sync window %q: %w", w.Name, err)
		}
	}
	_, err := w.startAt(time.Now())
	return err
}

// Active reports whether now falls inside the window (today's or yesterday's occurrence).
func (w SyncWindow) Active(now time.Time) bool {
	loc := time.UTC
	if w.Timezone != "" {
		if l, err := time.LoadLocation(w.Timezone); err == nil {
			loc = l
		}
	}
	local := now.In(loc)
	for _, d := range []int{0, -1} {
		st, err := w.startAt(local.AddDate(0, 0, d))
		if err == nil && !local.Before(st) && local.Before(st.Add(w.Duration)) {
			return true
		}
	}
	return false
}

// ActiveSyncWindow returns the first deny window active at now.
func ActiveSyncWindow(ws []SyncWindow, now time.Time) (SyncWindow, bool) {
	for _, w := range ws {
		if w.Active(now) {
			return w, true
		}
	}
	return SyncWindow{}, false
}

// History event types for the Saga.
const (
	EvSagaStep  = "saga_step"
	EvSagaState = "saga_state"
)
