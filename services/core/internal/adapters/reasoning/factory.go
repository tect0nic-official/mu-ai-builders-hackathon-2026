// Package reasoning wires the Reasoning adapter chosen by REASONING_ADAPTER.
package reasoning

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/fault"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/guard"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/llm"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/replay"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/reasoning/rules"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/ports"
)

// Adapter is a Reasoning port that also reports health for metrics.
type Adapter interface {
	ports.Reasoning
	Status() guard.Status
}

type Config struct {
	Adapter    string   // llm | replay | rules | fault
	Fallback   []string // after llm fails: replay, rules (REASONING_FALLBACK)
	ReplayDir  string   // fixtures/llm-recordings
	Provider   rules.ContextProvider
	LLM        llm.Config
	FaultsPath string // fixtures/agentic/llm-faults.json
	Policy     guard.Policy
}

// ConfigFromEnv overlays REASONING_ADAPTER and LLM_* onto base. Keys are read
// here and never logged.
func ConfigFromEnv(base Config) Config {
	if v := os.Getenv("REASONING_ADAPTER"); v != "" {
		base.Adapter = v
	}
	if v := os.Getenv("REASONING_FALLBACK"); v != "" {
		base.Fallback = nil
		for _, n := range strings.Split(v, ",") {
			if n = strings.ToLower(strings.TrimSpace(n)); n != "" {
				base.Fallback = append(base.Fallback, n)
			}
		}
	}
	if v := os.Getenv("REPLAY_DIR"); v != "" {
		base.ReplayDir = v
	}
	l := &base.LLM
	if v := os.Getenv("LLM_PROVIDERS"); v != "" {
		l.Providers = nil
		for _, n := range strings.Split(v, ",") {
			n = strings.TrimSpace(n)
			if n == "" {
				continue
			}
			u := strings.ToUpper(strings.NewReplacer("-", "_", ".", "_").Replace(n))
			l.Providers = append(l.Providers, llm.Provider{Name: n,
				BaseURL: os.Getenv("LLM_" + u + "_BASE_URL"), APIKey: os.Getenv("LLM_" + u + "_API_KEY"), APIKeys: strings.Split(os.Getenv("LLM_"+u+"_API_KEYS"), ","), Model: os.Getenv("LLM_" + u + "_MODEL")})
		}
	}
	if v := os.Getenv("LLM_TIMEOUT"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			l.Timeout = d
		} else if n, err := strconv.Atoi(v); err == nil && n > 0 {
			l.Timeout = time.Duration(n) * time.Second
		}
	}
	if v := os.Getenv("LLM_MAX_CONCURRENCY"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			l.MaxConcurrent = n
		}
	}
	return base
}

func New(cfg Config) (Adapter, error) {
	r := rules.New(cfg.Provider)
	switch strings.ToLower(cfg.Adapter) {
	case "", "rules":
		return r, nil
	case "llm":
		n := 0
		for _, p := range cfg.LLM.Providers {
			if p.BaseURL != "" && p.Model != "" {
				n++
			}
		}
		if n == 0 {
			return nil, fmt.Errorf("reasoning adapter llm needs LLM_PROVIDERS with LLM_<NAME>_BASE_URL and LLM_<NAME>_MODEL")
		}
		cfg.LLM.Policy = cfg.Policy
		l := llm.New(r, cfg.LLM)
		fb := cfg.Fallback
		if fb == nil {
			fb = []string{"replay", "rules"}
		}
		for _, f := range fb {
			if f != "replay" && f != "rules" {
				return nil, fmt.Errorf("unknown REASONING_FALLBACK step %q (want replay,rules)", f)
			}
		}
		return &chain{llm: l, rules: r, replay: replay.New(r, cfg.ReplayDir, cfg.Policy), order: fb}, nil
	case "replay":
		return replay.New(r, cfg.ReplayDir, cfg.Policy), nil
	case "fault":
		f, err := fault.Load(cfg.FaultsPath)
		if err != nil {
			return nil, fmt.Errorf("reasoning adapter fault: %w", err)
		}
		return fault.New(r, f, cfg.Policy), nil
	}
	return nil, fmt.Errorf("unknown REASONING_ADAPTER %q (want llm|replay|rules|fault)", cfg.Adapter)
}
