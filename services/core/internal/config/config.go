package config

import (
	"errors"
	"os"
	"strconv"
	"strings"
)

// Env is the process environment (secrets and wiring only; policy lives in YAML).
type Env struct {
	Port         string
	WorkerPort   string
	InstanceID   string
	Store        string // postgres | memory
	DatabaseURL  string
	ConfigDir    string
	FixturesDir  string
	CORSOrigins  []string
	AppEnv       string
	OTLPEndpoint string
	// TelemetryAdapter selects the telemetry query path: fixture | live.
	TelemetryAdapter string
	PrometheusURL    string
	LokiURL          string
	TempoURL         string
	// NotifyAdapter selects the Notification adapter: log | none. NotifyWebhookURL optionally also posts there.
	NotifyAdapter    string
	NotifyWebhookURL string
	// BulkheadMax bounds concurrent calls per outbound adapter; RetryBudgetPercent caps retries as a percentage of requests.
	BulkheadMax        int
	RetryBudgetPercent int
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

		TelemetryAdapter: getenv("TELEMETRY_ADAPTER", "fixture"),
		PrometheusURL:    getenv("PROMETHEUS_URL", "http://localhost:9090"),
		LokiURL:          getenv("LOKI_URL", "http://localhost:3100"),
		TempoURL:         getenv("TEMPO_URL", "http://localhost:3200"),

		NotifyAdapter:      getenv("NOTIFY_ADAPTER", "log"),
		NotifyWebhookURL:   os.Getenv("NOTIFY_WEBHOOK_URL"),
		BulkheadMax:        atoi(getenv("BULKHEAD_MAX", "16"), 16),
		RetryBudgetPercent: atoi(getenv("RETRY_BUDGET_PERCENT", "10"), 10),
	}
	switch e.NotifyAdapter {
	case "log", "none":
	default:
		errs0 = append(errs0, errors.New("NOTIFY_ADAPTER must be log or none"))
	}
	switch e.TelemetryAdapter {
	case "fixture", "live":
	default:
		errs0 = append(errs0, errors.New("TELEMETRY_ADAPTER must be fixture or live"))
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
