// Package domain is the pure core: stdlib only, no I/O. Types mirror docs/API_CONTRACT.md.
package domain

import "time"

type Status string

const (
	StatusDetected         Status = "DETECTED"
	StatusAttributing      Status = "ATTRIBUTING"
	StatusAttributed       Status = "ATTRIBUTED"
	StatusNeedsReview      Status = "NEEDS_REVIEW"
	StatusPlanning         Status = "PLANNING"
	StatusAwaitingApproval Status = "AWAITING_APPROVAL"
	StatusExecuting        Status = "EXECUTING"
	StatusVerifying        Status = "VERIFYING"
	StatusResolved         Status = "RESOLVED"
	StatusEscalated        Status = "ESCALATED"
)

type Severity string

const (
	Sev1         Severity = "SEV-1"
	Sev2         Severity = "SEV-2"
	Sev3         Severity = "SEV-3"
	Unattributed Severity = "UNATTRIBUTED"
)

type Autonomy string

const (
	L0 Autonomy = "L0"
	L1 Autonomy = "L1"
	L2 Autonomy = "L2"
	L3 Autonomy = "L3"
)

func (a Autonomy) rank() int {
	switch a {
	case L1:
		return 1
	case L2:
		return 2
	case L3:
		return 3
	}
	return 0
}

// Valid reports whether a is a known autonomy level.
func (a Autonomy) Valid() bool { return a == L0 || a == L1 || a == L2 || a == L3 }

// AtLeast reports a >= b.
func (a Autonomy) AtLeast(b Autonomy) bool { return a.rank() >= b.rank() }

type EvidenceLabel string

const (
	LabelImplemented EvidenceLabel = "implemented"
	LabelSimulated   EvidenceLabel = "simulated"
	LabelMeasured    EvidenceLabel = "measured"
	LabelProposed    EvidenceLabel = "proposed"
)

type ExclusionResult struct {
	ID                   string  `json:"id"`
	Enabled              bool    `json:"enabled"`
	Removed              int64   `json:"removed"`
	ErrorRateWithoutRule float64 `json:"error_rate_without_rule"`
	Explanation          string  `json:"explanation,omitempty"`
}

type UserVisible struct {
	Requests  int64   `json:"requests"`
	Errors    int64   `json:"errors"`
	ErrorRate float64 `json:"error_rate"`
}

type LadderResult struct {
	Tier             int      `json:"tier"`
	Factor           float64  `json:"factor"`
	Action           string   `json:"action,omitempty"`
	LongAssumed      bool     `json:"long_assumed,omitempty"` // window longer than the data; burn rests on the stated assumption
	ShortAssumed     bool     `json:"short_assumed,omitempty"`
	Long             string   `json:"long"`
	Short            string   `json:"short"`
	LongBurn         *float64 `json:"long_burn"`
	ShortBurn        *float64 `json:"short_burn"`
	Firing           bool     `json:"firing"`
	InsufficientData bool     `json:"insufficient_data"`
}

type Indicator struct {
	Service      string            `json:"service"`
	MeasuredAt   string            `json:"measured_at"`
	Objective    float64           `json:"objective"`
	WindowStart  time.Time         `json:"window_start"`
	WindowEnd    time.Time         `json:"window_end"`
	RawRequests  int64             `json:"raw_requests"`
	RawErrors    int64             `json:"raw_errors"`
	RawErrorRate float64           `json:"raw_error_rate"`
	Exclusions   []ExclusionResult `json:"exclusions"`
	UserVisible  UserVisible       `json:"user_visible"`
	BurnRate     float64           `json:"burn_rate"`
	// Flap is set when a self-healing controller and an out-of-band fix contend for one object.
	Flap           *Flap          `json:"flap,omitempty"`
	BudgetConsumed float64        `json:"budget_consumed_fraction"`
	Ladder         []LadderResult `json:"ladder"`
	// LadderAssumption names how windows longer than the data were treated (errata 5).
	LadderAssumption     string  `json:"ladder_assumption,omitempty"`
	LadderAssumptionNote string  `json:"ladder_assumption_note,omitempty"`
	BudgetPeriodMinutes  float64 `json:"budget_period_minutes,omitempty"`
	BudgetTotalMinutes   float64 `json:"budget_total_minutes,omitempty"` // period x (1 - objective)
	// BudgetConsumedMinutes / BudgetRemaining*: over the budget period, assuming the rest
	// of the period was clean (only this window's measured burn is charged).
	BudgetConsumedMinutes   float64 `json:"budget_consumed_minutes"`
	BudgetRemainingFraction float64 `json:"budget_remaining_fraction"`
	BudgetRemainingMinutes  float64 `json:"budget_remaining_minutes"`
	NoData                  bool    `json:"no_data,omitempty"`
	// Errata 9: user-affecting signals the exclusions remove from the edge SLI, reported separately.
	CanaryHealth *CanaryHealth `json:"canary_health,omitempty"`
	Shed         *ShedRate     `json:"shed,omitempty"`
}

type Evidence struct {
	ID      string        `json:"id"`
	Kind    string        `json:"kind"`
	Ref     string        `json:"ref"`
	Summary string        `json:"summary"`
	Label   EvidenceLabel `json:"label"`
}

type RuledOut struct {
	Candidate string `json:"candidate"`
	Reason    string `json:"reason"`
}

type InjectionFlag struct {
	Source  string `json:"source"`
	Excerpt string `json:"excerpt"`
}

type Attribution struct {
	ObjectKind       string          `json:"object_kind"`
	ObjectName       string          `json:"object_name"`
	Field            string          `json:"field"`
	PreviousValue    string          `json:"previous_value"`
	CurrentValue     string          `json:"current_value"`
	ChangeEvent      string          `json:"change_event"`
	ChangeSource     string          `json:"change_source"`
	Author           string          `json:"author"`
	ChangedAt        time.Time       `json:"changed_at"`
	Confidence       string          `json:"confidence"`
	Evidence         []Evidence      `json:"evidence"`
	RuledOut         []RuledOut      `json:"ruled_out"`
	Narrative        string          `json:"narrative"`
	AdminSummary     string          `json:"admin_summary,omitempty"` // plain-language impact+cause+action for a non-expert admin
	ReasoningAdapter string          `json:"reasoning_adapter"`
	InjectionFlags   []InjectionFlag `json:"injection_flags"`
	Status           string          `json:"status"`
	// R10 additive fields (all optional): who did what, what else was ranked,
	// what separates the winner, and where we looked.
	MergedBy           string            `json:"merged_by,omitempty"`
	AuthorKind         string            `json:"author_kind,omitempty"` // human|bot|service_account|unverified|unknown
	MergerKind         string            `json:"merger_kind,omitempty"`
	RankedCandidates   []RankedCandidate `json:"ranked_candidates,omitempty"`
	Discriminator      string            `json:"discriminator,omitempty"`
	SourcesSearched    []SourceSearched  `json:"sources_searched,omitempty"`
	ErrorClasses       []ErrorClass      `json:"error_classes,omitempty"`
	UpstreamDependency string            `json:"upstream_dependency,omitempty"`
	MeshExonerated     bool              `json:"mesh_exonerated,omitempty"`
	Exonerated         []RuledOut        `json:"exonerated,omitempty"`
	// R14: a prior operator correction applied to this proposal (confidence only; never evidence or safety).
	AppliedCorrection *AppliedCorrection `json:"applied_correction,omitempty"`
	// Scenario P: history rewritten / missing evidence; never a confident attribution.
	HistoryRewritten bool          `json:"history_rewritten,omitempty"`
	MissingEvidence  []EvidenceGap `json:"missing_evidence,omitempty"`
}

// RankedCandidate is one scored (or explicitly ruled-out) cause.
type RankedCandidate struct {
	Rank         int       `json:"rank"`
	Candidate    string    `json:"candidate"`
	ChangeEvent  string    `json:"change_event"`
	ChangeSource string    `json:"change_source"`
	Mechanism    string    `json:"mechanism,omitempty"`
	Score        int       `json:"score"`
	Verdict      string    `json:"verdict"` // candidate | ruled_out
	Reason       string    `json:"reason,omitempty"`
	Author       string    `json:"author,omitempty"`
	AuthorKind   string    `json:"author_kind,omitempty"`
	MergedBy     string    `json:"merged_by,omitempty"`
	MergerKind   string    `json:"merger_kind,omitempty"`
	ChangedAt    time.Time `json:"changed_at"`
}

// SourceSearched records one change source consulted and what it held.
type SourceSearched struct {
	Source   string `json:"source"`
	Searched bool   `json:"searched"`
	Found    int    `json:"found"`
	Summary  string `json:"summary"`
}

// ErrorClass is a 5xx/429 population classified by response flags x reporter.
type ErrorClass struct {
	Service     string   `json:"service"`
	Reporter    string   `json:"reporter"`
	Flags       string   `json:"response_flags"`
	Code        string   `json:"response_code"`
	Count       float64  `json:"count"`
	Class       string   `json:"class"`
	EvidenceIDs []string `json:"evidence_ids"`
}

type BlastRadius struct {
	AffectedServices     []string `json:"affected_services"`
	UserVisible          bool     `json:"user_visible"`
	InternalErrorRate    float64  `json:"internal_error_rate"`
	UserVisibleErrorRate float64  `json:"user_visible_error_rate"`
	RetryAmplification   float64  `json:"retry_amplification"`
	AffectedPods         []string `json:"affected_pods,omitempty"`
	// AffectedRoutes: routes with user-visible failures; UserVisibleRequests/Errors the counts behind the rate.
	AffectedRoutes      []string       `json:"affected_routes,omitempty"`
	UserVisibleRequests int64          `json:"user_visible_requests"`
	UserVisibleErrors   int64          `json:"user_visible_errors"`
	RetryCounters       *RetryCounters `json:"retry_counters,omitempty"`
}

// RetryCounters are the upstream counters retry amplification derives from.
type RetryCounters struct {
	Attempts         int64   `json:"attempts"` // upstream_rq_total (all attempts)
	Retries          int64   `json:"retries"`  // upstream_rq_retry
	Requests         int64   `json:"requests"` // attempts - retries (first attempts)
	Amplification    float64 `json:"amplification"`
	FailedAttemptPct float64 `json:"failed_attempt_rate,omitempty"`
}

type ActionKind string

const (
	ActRetryBackoff ActionKind = "retry_backoff"
	ActRefresh      ActionKind = "refresh"
	ActCircuitBreak ActionKind = "circuit_break"
	ActFallBack     ActionKind = "fall_back"
	ActRollBack     ActionKind = "roll_back"
	ActQuarantine   ActionKind = "quarantine"
	ActEscalate     ActionKind = "escalate"
	// ActShedLoad is the held load-shedding step proposed when the cause is removed but the symptom persists (R12).
	ActShedLoad ActionKind = "shed_load"
)

type BlastLevel string

const (
	BlastLow    BlastLevel = "low"
	BlastMedium BlastLevel = "medium"
	BlastHigh   BlastLevel = "high"
)

func (b BlastLevel) rank() int {
	switch b {
	case BlastLow:
		return 1
	case BlastMedium:
		return 2
	case BlastHigh:
		return 3
	}
	return 0
}

type ActionState string

const (
	ActionProposed    ActionState = "proposed"
	ActionApproved    ActionState = "approved"
	ActionRefused     ActionState = "refused"
	ActionExecuted    ActionState = "executed"
	ActionFailed      ActionState = "failed"
	ActionCompensated ActionState = "compensated"
	ActionQueued      ActionState = "queued" // accepted, waiting for the outbox worker to execute
)

type Refusal struct {
	Guard    string `json:"guard"`
	Reason   string `json:"reason"`
	Escalate bool   `json:"escalate,omitempty"`
}

type Action struct {
	ID               string      `json:"id"`
	Kind             ActionKind  `json:"kind"`
	Target           string      `json:"target"`
	Idempotent       bool        `json:"idempotent"`
	Reversible       bool        `json:"reversible"`
	BlastRadius      BlastLevel  `json:"blast_radius"`
	RequiresApproval bool        `json:"requires_approval"`
	HoldMinutes      int         `json:"hold_minutes,omitempty"`
	State            ActionState `json:"state"`
	Refusal          *Refusal    `json:"refusal,omitempty"`
}

type PlanStatus string

const (
	PlanDraft            PlanStatus = "draft"
	PlanAwaitingApproval PlanStatus = "awaiting_approval"
	PlanApproved         PlanStatus = "approved"
	PlanRejected         PlanStatus = "rejected"
	PlanExecuted         PlanStatus = "executed"
	PlanEscalated        PlanStatus = "escalated"
)

type Plan struct {
	ID         string     `json:"id"`
	IncidentID string     `json:"incident_id"`
	Actions    []Action   `json:"actions"`
	Status     PlanStatus `json:"status"`
	CreatedBy  string     `json:"created_by"`
	// Hold marks a plan proposed during VERIFYING (held load-shedding); the incident stays VERIFYING while it runs.
	Hold bool `json:"hold,omitempty"`
}

type HistoryEvent struct {
	ID         string         `json:"id"`
	EntityID   string         `json:"entity_id"`
	Type       string         `json:"type"`
	At         time.Time      `json:"at"`
	Actor      string         `json:"actor"`
	InstanceID string         `json:"instance_id"`
	Payload    map[string]any `json:"payload"`
}

// VerificationMeasure is what the platform measured over the verification window (R12).
type VerificationMeasure struct {
	Evaluator       string    `json:"evaluator"` // observations | counters
	WindowStart     time.Time `json:"window_start"`
	WindowEnd       time.Time `json:"window_end"`
	Window          string    `json:"window"`
	Requests        int64     `json:"requests"`
	Errors          int64     `json:"errors"`
	ErrorRate       float64   `json:"user_visible_error_rate"`
	Objective       float64   `json:"objective"`
	AllowedRate     float64   `json:"allowed_error_rate"`
	BurnRate        float64   `json:"burn_rate"`
	NoData          bool      `json:"no_data"`
	UpstreamErrors  int64     `json:"upstream_errors"`
	BreachedSLIs    []string  `json:"breached_slis,omitempty"`
	CauseEvidence   string    `json:"cause_evidence"`
	SymptomEvidence string    `json:"symptom_evidence"`
}

type Verification struct {
	CauseRemoved    bool      `json:"cause_removed"`
	SymptomResolved bool      `json:"symptom_resolved"`
	At              time.Time `json:"at"`
	// Additive (R12): where the values came from. source=measured unless an operator overrode a field.
	Source     string               `json:"source,omitempty"`
	Overrides  []string             `json:"overrides,omitempty"`
	Measured   *VerificationMeasure `json:"measured,omitempty"`
	Metastable bool                 `json:"metastable,omitempty"`
	HeldPlanID string               `json:"held_plan_id,omitempty"`
}

// VerificationPolicy is the verification configuration (slo.yaml verification:).
type VerificationPolicy struct {
	Window            time.Duration // post-action window the edge indicator is re-measured over
	Hold              time.Duration // how long the held load-shedding step is held
	UpstreamErrorMax  int64         // dependency 5xx tolerated in the window before the symptom counts as persisting
	BaselineErrorRate float64       // simulator: background error rate restored when the cause is removed
}

type Incident struct {
	ID              string        `json:"id"`
	Scenario        string        `json:"scenario"`
	Service         string        `json:"service"`
	Summary         string        `json:"summary"`
	Status          Status        `json:"status"`
	ProcessingState string        `json:"processing_state"`
	Severity        Severity      `json:"severity"`
	Autonomy        Autonomy      `json:"autonomy"`
	Indicator       Indicator     `json:"indicator"`
	Attribution     *Attribution  `json:"attribution"`
	BlastRadius     *BlastRadius  `json:"blast_radius"`
	Plans           []Plan        `json:"plans"`
	Verification    *Verification `json:"verification"`
	SLOEval         *SLOEval      `json:"slo_eval,omitempty"`
	BudgetConsumed  float64       `json:"budget_consumed_fraction"`
	SeverityReason  string        `json:"severity_reason,omitempty"`
	Closure         *Closure      `json:"closure,omitempty"`
	Reopens         []Reopening   `json:"reopens,omitempty"`
	RecurrenceOf    string        `json:"recurrence_of,omitempty"`
	// Observation dedup (§8), computed on read; never persisted.
	ObservationsTotal int       `json:"observations_total"`
	Deduplicated      int       `json:"deduplicated"`
	Symptoms          []Symptom `json:"symptoms"`
	// ReviewQuestion is the one specific question a NEEDS_REVIEW incident asks the operator.
	ReviewQuestion string    `json:"review_question,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// Closure is recorded when an incident is closed and preserved across reopens.
type Closure struct {
	Summary                 string    `json:"summary"`
	ClosedBy                string    `json:"closed_by"`
	ClosedAt                time.Time `json:"closed_at"`
	DurationMinutes         float64   `json:"duration_minutes"`
	BudgetConsumedFraction  float64   `json:"budget_consumed_fraction"`
	BudgetConsumedMinutes   float64   `json:"budget_consumed_minutes"`
	BudgetRemainingFraction float64   `json:"budget_remaining_fraction"`
	BudgetRemainingMinutes  float64   `json:"budget_remaining_minutes"`
}

// Reopening records one reopen; the original closure stays on the incident.
type Reopening struct {
	At     time.Time `json:"at"`
	By     string    `json:"by"`
	Reason string    `json:"reason"`
	From   Status    `json:"from"`
}

// History event types (statement section 9) plus the lifecycle extras the API needs.
const (
	EvIncidentDetected  = "incident_detected"
	EvIndicatorComputed = "indicator_computed"
	EvCauseAttributed   = "cause_attributed"
	EvCauseDeclined     = "cause_declined"
	EvSeverityChanged   = "severity_changed"
	EvPlanProposed      = "plan_proposed"
	EvApprovalRequested = "approval_requested"
	EvActionExecuted    = "action_executed"
	EvActionReplayed    = "action_replayed"
	EvActionRefused     = "action_refused"
	EvRecoveryVerified  = "recovery_verified"
	EvIncidentResolved  = "incident_resolved"
	EvIncidentReopened  = "incident_reopened"
	EvRecurrenceLinked  = "recurrence_linked"
	EvIncidentEscalated = "incident_escalated"
)

// HistoryEventTypes lists every permitted event type.
var HistoryEventTypes = []string{
	EvIncidentDetected, EvIndicatorComputed, EvCauseAttributed, EvCauseDeclined, EvSeverityChanged,
	EvPlanProposed, EvApprovalRequested, EvActionExecuted, EvActionReplayed, EvActionRefused,
	EvRecoveryVerified, EvIncidentResolved, EvIncidentEscalated,
}

// Observation is one request row at the measurement point.
type Observation struct {
	OffsetSec    int32
	Route        string
	Service      string
	Error        bool
	Attempt      int32
	Canary       bool
	MeshRejected bool
	LatencyMs    int32
}

// Policy types (loaded from config by an outer layer).

type ServiceSLO struct {
	Name            string
	EdgePath        bool
	MeasuredAt      string
	Objective       float64
	WindowDays      int
	BudgetingMethod string
}

type ExclusionMatch struct {
	IsCanary        *bool
	MeshRejected    *bool
	AttemptNumberGT *int32
}

type ExclusionRule struct {
	ID      string
	Enabled bool
	Match   ExclusionMatch
}

type LadderTier struct {
	Tier   int
	Long   time.Duration
	Short  time.Duration
	Factor float64
	Action string
}

type Controller struct {
	Name     string
	Path     string
	SelfHeal bool
}

type SafetyPolicy struct {
	HumanChangeHold  time.Duration
	EmergencyPattern string
	Controllers      []Controller
	ObsBucket        time.Duration // observation dedup time bucket (§8)
	ContenderWindow  time.Duration // changes this close to onset are ranked or explicitly ruled out
}
