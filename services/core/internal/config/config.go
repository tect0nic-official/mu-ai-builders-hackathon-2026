package config

import (
	"errors"
	"os"
	"strconv"
	"strings"
)

// Env is the process environment (secrets and wiring only; policy lives in YAML).
type Env struct {
	Port       string
	WorkerPort string
	InstanceID string
	Store      string // postgres | memory
	// ExecutionMode: outbox (worker executes remediation) | inline (request executes). Default: outbox for postgres, inline for memory.
	ExecutionMode string
	DatabaseURL   string
	ConfigDir     string
	FixturesDir   string
	CORSOrigins   []string
	AppEnv        string
	OTLPEndpoint  string
	// TelemetryAdapter selects the telemetry query path: fixture | live.
	TelemetryAdapter string
	PrometheusURL    string
	LokiURL          string
	TempoURL         string
	// RemediationAdapter selects how actions land: sim | gitpr (local bare git repo at GitOpsRepoDir).
	RemediationAdapter string
	GitOpsRepoDir      string
	// NotifyAdapter selects the Notification adapter: log | none. NotifyWebhookURL optionally also posts there.
	NotifyAdapter    string
	NotifyWebhookURL string
	// GithubIssueRepo (owner/name) and PATToken back the github Notification adapter.
	GithubIssueRepo string
	PATToken        string
	// GithubWebhookSecret (GITHUB_WEBHOOK_SECRET) verifies inbound POST /webhooks/github; empty disables the endpoint.
	GithubWebhookSecret string
	// BulkheadMax bounds concurrent calls per outbound adapter; RetryBudgetPercent caps retries as a percentage of requests.
	BulkheadMax        int
	RetryBudgetPercent int
	// Per-port overrides (fixture|live); each defaults to TelemetryAdapter.
	MetricsAdapter, LogsAdapter, TracesAdapter string
	WorkerURL                                  string // worker health base URL for GET /health
	GrafanaURL                                 string // base URL for Explore deep links on live evidence
	LiveWindow                                 string // now (replayed data lands now, default) | scenario (use the fixture window)
}

func Load() (Env, error) {
	var errs0 []error
	e := Env{
		Port:         getenv("PORT", "8001"),
		WorkerPort:   getenv("WORKER_PORT", "8003"),
		InstanceID:   getenv("INSTANCE_ID", "api-1"),
		Store:        getenv("STORE", "postgres"),
		DatabaseURL:  os.Getenv("DATABASE_URL"),
		ConfigDir:    getenv("CONFIG_DIR", "config"),
		FixturesDir:  getenv("FIXTURES_DIR", "../../fixtures/corrected"),
		CORSOrigins:  split(os.Getenv("CORS_ORIGINS")),
		AppEnv:       getenv("APP_ENV", "development"),
		OTLPEndpoint: os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"),

		TelemetryAdapter:    getenv("TELEMETRY_ADAPTER", "fixture"),
		PrometheusURL:       getenv("PROMETHEUS_URL", "http://localhost:9090"),
		LokiURL:             getenv("LOKI_URL", "http://localhost:3100"),
		TempoURL:            getenv("TEMPO_URL", "http://localhost:3200"),
		GrafanaURL:          getenv("GRAFANA_URL", "http://localhost:3000"),
		WorkerURL:           getenv("WORKER_URL", "http://worker:"+getenv("WORKER_PORT", "8003")),
		LiveWindow:          getenv("TELEMETRY_LIVE_WINDOW", "now"),
		NotifyAdapter:       getenv("NOTIFY_ADAPTER", "log"),
		NotifyWebhookURL:    os.Getenv("NOTIFY_WEBHOOK_URL"),
		GithubIssueRepo:     os.Getenv("GITHUB_ISSUE_REPO"),
		PATToken:            os.Getenv("PAT_TOKEN"),
		GithubWebhookSecret: os.Getenv("GITHUB_WEBHOOK_SECRET"),
		RemediationAdapter:  getenv("REMEDIATION_ADAPTER", "sim"),
		GitOpsRepoDir:       getenv("GITOPS_REPO_DIR", "data/gitops.git"),
		BulkheadMax:         atoi(getenv("BULKHEAD_MAX", "16"), 16),
		RetryBudgetPercent:  atoi(getenv("RETRY_BUDGET_PERCENT", "10"), 10),
	}
	e.MetricsAdapter = getenv("METRICS_ADAPTER", e.TelemetryAdapter)
	e.LogsAdapter = getenv("LOGS_ADAPTER", e.TelemetryAdapter)
	e.TracesAdapter = getenv("TRACES_ADAPTER", e.TelemetryAdapter)
	for k, v := range map[string]string{"METRICS_ADAPTER": e.MetricsAdapter, "LOGS_ADAPTER": e.LogsAdapter, "TRACES_ADAPTER": e.TracesAdapter} {
		if v != "fixture" && v != "live" {
			errs0 = append(errs0, errors.New(k+" must be fixture or live"))
		}
	}
	if e.LiveWindow != "now" && e.LiveWindow != "scenario" {
		errs0 = append(errs0, errors.New("TELEMETRY_LIVE_WINDOW must be now or scenario"))
	}
	switch e.NotifyAdapter {
	case "log", "none", "github":
	default:
		errs0 = append(errs0, errors.New("NOTIFY_ADAPTER must be log, none or github"))
	}
	switch e.RemediationAdapter {
	case "sim", "gitpr":
	default:
		errs0 = append(errs0, errors.New("REMEDIATION_ADAPTER must be sim or gitpr"))
	}
	switch e.TelemetryAdapter {
	case "fixture", "live":
	default:
		errs0 = append(errs0, errors.New("TELEMETRY_ADAPTER must be fixture or live"))
	}
	e.ExecutionMode = getenv("EXECUTION_MODE", map[bool]string{true: "inline", false: "outbox"}[e.Store == "memory"])
	if e.ExecutionMode != "outbox" && e.ExecutionMode != "inline" {
		errs0 = append(errs0, errors.New("EXECUTION_MODE must be outbox or inline"))
	}
	errs := errs0
	switch e.Store {
	case "memory":
	case "postgres":
		if e.DatabaseURL == "" {
			errs = append(errs, errors.New("DATABASE_URL is required when STORE=postgres"))
		}
	default:
		errs = append(errs, errors.New("STORE must be postgres or memory"))
	}
	return e, errors.Join(errs...)
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func atoi(s string, def int) int {
	if n, err := strconv.Atoi(s); err == nil && n > 0 {
		return n
	}
	return def
}

func split(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
