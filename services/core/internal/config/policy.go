package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/domain"
)

// Duration parses "5m", "1h", "1d", "3d" (time.ParseDuration plus d).
type Duration time.Duration

func (d *Duration) UnmarshalYAML(n *yaml.Node) error {
	v, err := ParseDuration(n.Value)
	if err != nil {
		return err
	}
	*d = Duration(v)
	return nil
}

func ParseDuration(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if strings.HasSuffix(s, "d") {
		n, err := strconv.ParseFloat(strings.TrimSuffix(s, "d"), 64)
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("invalid duration %q", s)
		}
		return time.Duration(n * float64(24*time.Hour)), nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("invalid duration %q", s)
	}
	return d, nil
}

type SLO struct {
	ServiceSLIs ServiceSLIs `yaml:"service_slis"`
	Services    map[string]struct {
		EdgePath        bool    `yaml:"edge_path"`
		MeasuredAt      string  `yaml:"measured_at"`
		Objective       float64 `yaml:"objective"`
		WindowDays      int     `yaml:"window_days"`
		BudgetingMethod string  `yaml:"budgeting_method"`
	} `yaml:"services"`
	Exclusions []struct {
		ID      string         `yaml:"id"`
		Enabled bool           `yaml:"enabled"`
		Match   map[string]any `yaml:"match"`
	} `yaml:"exclusions"`
	Ladder []struct {
		Tier   int      `yaml:"tier"`
		Long   Duration `yaml:"long"`
		Short  Duration `yaml:"short"`
		Factor float64  `yaml:"factor"`
		Action string   `yaml:"action"`
	} `yaml:"burn_rate_ladder"`
	// Ladder governs windows longer than the data (errata 5); Incidents governs recurrence linking.
	LadderCfg struct {
		LongWindowAssumption string `yaml:"long_window_assumption"` // strict|sustained|clean_prior
	} `yaml:"ladder"`
	IncidentsCfg struct {
		RecurrenceWindow Duration `yaml:"recurrence_window"`
	} `yaml:"incidents"`
	Counters struct {
		Step                 Duration `yaml:"step"`
		MinCoverage          float64  `yaml:"min_coverage"`
		LowTrafficMinEvents  int64    `yaml:"low_traffic_min_events"`
		RequestsMetric       string   `yaml:"requests_metric"`
		MerchantSLIEnabled   bool     `yaml:"merchant_sli_enabled"`
		MerchantMetric       string   `yaml:"merchant_metric"`
		MerchantLabel        string   `yaml:"merchant_label"`
		MerchantErrorOutcome string   `yaml:"merchant_error_outcome"`
		Latency              struct {
			Enabled     bool    `yaml:"enabled"`
			Metric      string  `yaml:"metric"`
			ThresholdMs float64 `yaml:"threshold_ms"`
			Objective   float64 `yaml:"objective"`
			Ladder      []struct {
				Tier   int      `yaml:"tier"`
				Long   Duration `yaml:"long"`
				Short  Duration `yaml:"short"`
				Factor float64  `yaml:"factor"`
				Action string   `yaml:"action"`
			} `yaml:"ladder"`
		} `yaml:"latency"`
	} `yaml:"counter_slo"`
	Safety struct {
		HumanChangeHoldMinutes int    `yaml:"human_change_hold_minutes"`
		ContenderWindowMinutes int    `yaml:"contender_window_minutes"`
		ObsBucketSeconds       int    `yaml:"observation_bucket_seconds"`
		EmergencyPattern       string `yaml:"emergency_pattern"`
		SelfHealControllers    []struct {
			Name     string `yaml:"name"`
			Path     string `yaml:"path"`
			SelfHeal bool   `yaml:"self_heal"`
		} `yaml:"self_heal_controllers"`
	} `yaml:"safety"`
	Verification struct {
		Window            Duration `yaml:"window"`
		HoldMinutes       int      `yaml:"hold_minutes"`
		UpstreamErrorMax  int64    `yaml:"upstream_error_max_events"`
		BaselineErrorRate float64  `yaml:"sim_baseline_error_rate"`
	} `yaml:"verification"`
	Timezone struct {
		Store   string `yaml:"store"`
		Display string `yaml:"display"`
	} `yaml:"timezone"`
}

type Agent struct {
	Reasoning struct {
		Adapter string `yaml:"adapter"`
		LLM     struct {
			TimeoutSeconds int `yaml:"timeout_seconds"`
		} `yaml:"llm"`
	} `yaml:"reasoning"`
	Autonomy struct {
		Default    string            `yaml:"default"`
		Max        string            `yaml:"max"`
		PerAction  map[string]string `yaml:"per_action"`
		KillSwitch bool              `yaml:"kill_switch"`
	} `yaml:"autonomy"`
	Budgets struct {
		MaxAgentSteps       int `yaml:"max_agent_steps"`
		MaxToolCalls        int `yaml:"max_tool_calls"`
		MaxTokens           int `yaml:"max_tokens"`
		MaxWallClockSeconds int `yaml:"max_wall_clock_seconds"`
		MaxIdenticalPlans   int `yaml:"max_identical_plans"`
		MaxActionsPerHour   int `yaml:"max_actions_per_hour"`
	} `yaml:"budgets"`
	Learning struct {
		// ConfidenceProbability is the nominal probability behind each confidence label (Brier scoring only).
		ConfidenceProbability map[string]float64 `yaml:"confidence_probability"`
	} `yaml:"learning"`
	Approvals struct {
		TimeoutMinutes int    `yaml:"timeout_minutes"`
		OnTimeout      string `yaml:"on_timeout"`
	} `yaml:"approvals"`
}

// ParseSLO parses and validates slo.yaml content.
func ParseSLO(b []byte) (*SLO, error) {
	var s SLO
	if err := yaml.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("slo: %w", err)
	}
	if len(s.Services) == 0 {
		return nil, fmt.Errorf("slo: no services")
	}
	for n, sv := range s.Services {
		if !(sv.Objective > 0 && sv.Objective < 1) {
			return nil, fmt.Errorf("slo: service %s objective %v not in (0,1)", n, sv.Objective)
		}
		if sv.WindowDays <= 0 {
			return nil, fmt.Errorf("slo: service %s window_days must be > 0", n)
		}
	}
	for _, t := range s.Ladder {
		if t.Long <= 0 || t.Short <= 0 || t.Short > t.Long || t.Factor <= 0 {
			return nil, fmt.Errorf("slo: bad ladder tier %d", t.Tier)
		}
	}
	if s.Safety.HumanChangeHoldMinutes < 0 {
		return nil, fmt.Errorf("slo: human_change_hold_minutes < 0")
	}
	if s.Verification.HoldMinutes < 0 || s.Verification.BaselineErrorRate < 0 || s.Verification.BaselineErrorRate >= 1 {
		return nil, fmt.Errorf("slo: bad verification settings")
	}
	if _, err := s.ExclusionRules(); err != nil {
		return nil, err
	}
	return &s, nil
}

func LoadSLO(path string) (*SLO, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseSLO(b)
}

func ParseAgent(b []byte) (*Agent, error) {
	var a Agent
	if err := yaml.Unmarshal(b, &a); err != nil {
		return nil, fmt.Errorf("agent: %w", err)
	}
	if !domain.Autonomy(a.Autonomy.Default).Valid() {
		return nil, fmt.Errorf("agent: autonomy.default %q invalid", a.Autonomy.Default)
	}
	for k, v := range a.Autonomy.PerAction {
		if !domain.Autonomy(v).Valid() {
			return nil, fmt.Errorf("agent: autonomy.per_action.%s %q invalid", k, v)
		}
	}
	if a.Autonomy.Max != "" && !domain.Autonomy(a.Autonomy.Max).Valid() {
		return nil, fmt.Errorf("agent: autonomy.max %q invalid", a.Autonomy.Max)
	}
	if a.Approvals.OnTimeout != "" && a.Approvals.OnTimeout != "escalate" {
		return nil, fmt.Errorf("agent: approvals.on_timeout must be escalate (never auto-approve)")
	}
	return &a, nil
}

func LoadAgent(path string) (*Agent, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseAgent(b)
}

// ExclusionRules converts config to domain rules; unknown match keys are errors.
func (s *SLO) ExclusionRules() ([]domain.ExclusionRule, error) {
	out := make([]domain.ExclusionRule, 0, len(s.Exclusions))
	for _, e := range s.Exclusions {
		r := domain.ExclusionRule{ID: e.ID, Enabled: e.Enabled}
		for k, v := range e.Match {
			switch k {
			case "is_canary":
				b, ok := v.(bool)
				if !ok {
					return nil, fmt.Errorf("slo: exclusion %s: is_canary must be bool", e.ID)
				}
				r.Match.IsCanary = &b
			case "mesh_rejected":
				b, ok := v.(bool)
				if !ok {
					return nil, fmt.Errorf("slo: exclusion %s: mesh_rejected must be bool", e.ID)
				}
				r.Match.MeshRejected = &b
			case "attempt_number_gt":
				n, ok := v.(int)
				if !ok {
					return nil, fmt.Errorf("slo: exclusion %s: attempt_number_gt must be int", e.ID)
				}
				x := int32(n)
				r.Match.AttemptNumberGT = &x
			default:
				return nil, fmt.Errorf("slo: exclusion %s: unknown match key %q", e.ID, k)
			}
		}
		if e.ID == "" || len(e.Match) == 0 {
			return nil, fmt.Errorf("slo: exclusion needs id and match")
		}
		out = append(out, r)
	}
	return out, nil
}

func (s *SLO) Tiers() []domain.LadderTier {
	out := make([]domain.LadderTier, len(s.Ladder))
	for i, t := range s.Ladder {
		out[i] = domain.LadderTier{Tier: t.Tier, Long: time.Duration(t.Long), Short: time.Duration(t.Short), Factor: t.Factor, Action: t.Action}
	}
	return out
}

func (s *SLO) Service(name string) (domain.ServiceSLO, bool) {
	sv, ok := s.Services[name]
	if !ok {
		return domain.ServiceSLO{}, false
	}
	return domain.ServiceSLO{Name: name, EdgePath: sv.EdgePath, MeasuredAt: sv.MeasuredAt, Objective: sv.Objective, WindowDays: sv.WindowDays, BudgetingMethod: sv.BudgetingMethod}, true
}

// VerificationPolicy is the R12 verification window, hold time and simulator baseline.
func (s *SLO) VerificationPolicy() domain.VerificationPolicy {
	return domain.VerificationPolicy{Window: time.Duration(s.Verification.Window), Hold: time.Duration(s.Verification.HoldMinutes) * time.Minute,
		UpstreamErrorMax: s.Verification.UpstreamErrorMax, BaselineErrorRate: s.Verification.BaselineErrorRate}
}

func (s *SLO) SafetyPolicy() domain.SafetyPolicy {
	p := domain.SafetyPolicy{HumanChangeHold: time.Duration(s.Safety.HumanChangeHoldMinutes) * time.Minute, EmergencyPattern: s.Safety.EmergencyPattern, ContenderWindow: time.Duration(s.Safety.ContenderWindowMinutes) * time.Minute, ObsBucket: time.Duration(s.Safety.ObsBucketSeconds) * time.Second}
	for _, c := range s.Safety.SelfHealControllers {
		p.Controllers = append(p.Controllers, domain.Controller{Name: c.Name, Path: c.Path, SelfHeal: c.SelfHeal})
	}
	return p
}

func (a *Agent) RecoveryPolicy() domain.RecoveryPolicy {
	// agent.yaml names differ from ladder kinds for two actions.
	alias := map[string]domain.ActionKind{
		"retry_with_backoff":         domain.ActRetryBackoff,
		"refresh":                    domain.ActRefresh,
		"circuit_break_single_route": domain.ActCircuitBreak,
		"roll_back":                  domain.ActRollBack,
		"quarantine":                 domain.ActQuarantine,
		"fall_back":                  domain.ActFallBack,
		"shed_load":                  domain.ActShedLoad,
	}
	p := domain.RecoveryPolicy{PerAction: map[domain.ActionKind]domain.Autonomy{}}
	for k, v := range a.Autonomy.PerAction {
		if kind, ok := alias[k]; ok {
			p.PerAction[kind] = domain.Autonomy(v)
		}
	}
	return p
}

// MaxAutonomy is the ceiling an operator may set per incident (autonomy.max; default L3).
func (a *Agent) MaxAutonomy() domain.Autonomy {
	if m := domain.Autonomy(a.Autonomy.Max); m.Valid() {
		return m
	}
	return domain.L3
}

// AgentBudgets converts the loop budgets.
func (a *Agent) AgentBudgets() domain.AgentBudgets {
	b := a.Budgets
	return domain.AgentBudgets{MaxSteps: b.MaxAgentSteps, MaxToolCalls: b.MaxToolCalls, MaxTokens: b.MaxTokens,
		MaxWallClock: time.Duration(b.MaxWallClockSeconds) * time.Second, MaxActionsPerHour: b.MaxActionsPerHour, MaxIdentical: b.MaxIdenticalPlans}
}

func (a *Agent) ApprovalTimeout() time.Duration {
	return time.Duration(a.Approvals.TimeoutMinutes) * time.Minute
}

// CounterSLO builds the counter-evaluator configuration for one service.
// Everything not set in slo.yaml falls back to the domain defaults.
func (s *SLO) CounterSLO(service string) (domain.CounterSLOConfig, bool) {
	sv, ok := s.Service(service)
	if !ok {
		return domain.CounterSLOConfig{}, false
	}
	c := s.Counters
	cfg := domain.CounterSLOConfig{Service: service, Objective: sv.Objective, Step: time.Duration(c.Step), Tiers: s.Tiers(), Method: sv.BudgetingMethod,
		MinCoverage: c.MinCoverage, MinEvents: c.LowTrafficMinEvents, RequestsName: c.RequestsMetric, MerchantName: c.MerchantMetric,
		MerchantKey: c.MerchantLabel, MerchantErr: c.MerchantErrorOutcome, MerchantEnabled: c.MerchantSLIEnabled, LatencyEnabled: c.Latency.Enabled,
		LatencyName: c.Latency.Metric, LatencyThresholdMs: c.Latency.ThresholdMs, LatencyObjective: c.Latency.Objective}
	if cfg.MinCoverage <= 0 {
		cfg.MinCoverage = 0.95
	}
	for _, t := range c.Latency.Ladder {
		cfg.LatencyTiers = append(cfg.LatencyTiers, domain.LadderTier{Tier: t.Tier, Long: time.Duration(t.Long), Short: time.Duration(t.Short), Factor: t.Factor, Action: t.Action})
	}
	return cfg, true
}

// LadderAssumption returns the configured long-window assumption (default sustained).
func (s *SLO) LadderAssumption() string {
	if m := s.LadderCfg.LongWindowAssumption; domain.ValidAssumption(m) {
		return m
	}
	return domain.AssumeSustained
}

// RecurrenceWindow is how long after an incident's creation a same object+field incident links as a recurrence.
func (s *SLO) RecurrenceWindow() time.Duration {
	if d := time.Duration(s.IncidentsCfg.RecurrenceWindow); d > 0 {
		return d
	}
	return 24 * time.Hour
}
