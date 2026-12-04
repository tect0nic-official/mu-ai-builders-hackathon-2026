package domain

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"
)

// Agent tool names. The model may only choose among these (R15).
const (
	ToolQueryIndicator  = "query_indicator"
	ToolListChanges     = "list_changes"
	ToolGetEvidence     = "get_evidence"
	ToolProposePlan     = "propose_plan"
	ToolRequestApproval = "request_approval"
	ToolExecuteAction   = "execute_action"
	ToolVerify          = "verify"
)

// AgentTools lists every typed tool in declaration order.
var AgentTools = []string{ToolQueryIndicator, ToolListChanges, ToolGetEvidence, ToolProposePlan, ToolRequestApproval, ToolExecuteAction, ToolVerify}

// Guard names specific to the agent loop (appear in trajectory steps and history).
const (
	GuardUnknownTool = "unknown_tool"
	GuardInvalidArgs = "invalid_args"
	GuardAgentScope  = "l3_scope"
	GuardAgentBudget = "agent_budget"
	GuardTakeover    = "takeover"
	GuardRepeated    = "repeated_output"
	GuardBudget      = "budget_exhausted"
)

// Budget kinds (the `kind` of an agent_budget_exhausted event).
const (
	BudgetToolCalls   = "max_tool_calls"
	BudgetTokens      = "max_tokens"
	BudgetWallClock   = "max_wall_clock_seconds"
	BudgetActionsHour = "max_actions_per_hour"
	BudgetSteps       = "max_agent_steps"
)

// History event types added by the agent loop.
const (
	EvAgentBudgetExhausted = "agent_budget_exhausted"
	EvAgentHalted          = "agent_halted"
	EvAgentRun             = "agent_run"
	EvAutonomyChanged      = "autonomy_changed"
)

// Trajectory step statuses.
const (
	StepOK       = "ok"
	StepError    = "error"
	StepRejected = "rejected" // schema/allowlist/guard refused the call
	StepReserved = "reserved" // an execute_action slot consumed against max_actions_per_hour
)

// AgentBudgets are the loop limits from agent.yaml. Zero means none allowed (fail closed).
type AgentBudgets struct {
	MaxSteps          int
	MaxToolCalls      int
	MaxTokens         int
	MaxWallClock      time.Duration
	MaxActionsPerHour int
	MaxIdentical      int // identical tool+args calls allowed per loop; 0 = unchecked
}

// TrajectoryStep is one recorded agent step. Args are stored only as a hash.
type TrajectoryStep struct {
	ID            int64     `json:"id"`
	IncidentID    string    `json:"incident_id"`
	LoopID        string    `json:"loop_id"`
	Seq           int       `json:"seq"`
	Tool          string    `json:"tool"`
	ArgsHash      string    `json:"args_hash"`
	ResultSummary string    `json:"result_summary"`
	Tokens        int       `json:"tokens"`
	LatencyMs     int64     `json:"latency_ms"`
	Guard         string    `json:"guard"`
	Status        string    `json:"status"`
	At            time.Time `json:"at"`
}

// L3Eligible reports whether an action may be run by the agent without a human approval:
// low blast radius, reversible and idempotent. Everything else waits for approval.
func L3Eligible(a Action) bool {
	return a.Idempotent && a.Reversible && a.BlastRadius == BlastLow
}

// DecodeArgs strictly decodes tool args: unknown fields, trailing data and wrong types are errors.
// Empty args are treated as {}.
func DecodeArgs(raw json.RawMessage, dst any) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = json.RawMessage("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("args: %v", err)
	}
	if dec.More() {
		return fmt.Errorf("args: unexpected data after JSON value")
	}
	return nil
}

// Typed tool arguments.
type (
	QueryIndicatorArgs struct{}
	ListChangesArgs    struct {
		Limit int `json:"limit"`
	}
	GetEvidenceArgs struct {
		ID string `json:"id"`
	}
	ProposePlanArgs     struct{}
	RequestApprovalArgs struct {
		PlanID   string `json:"plan_id"`
		ActionID string `json:"action_id"`
		Reason   string `json:"reason"`
	}
	ExecuteActionArgs struct {
		PlanID   string `json:"plan_id"`
		ActionID string `json:"action_id"`
	}
	VerifyArgs struct {
		CauseRemoved    *bool  `json:"cause_removed"`
		SymptomResolved *bool  `json:"symptom_resolved"`
		Notes           string `json:"notes"`
	}
)
