package config

import (
	"errors"
	"os"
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
}

func Load() (Env, error) {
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
	}
	var errs []error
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

func split(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
