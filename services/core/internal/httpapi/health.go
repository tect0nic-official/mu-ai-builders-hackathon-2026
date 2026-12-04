package httpapi

import (
	"context"
	"net/http"
	"sync"
	"time"
)

const (
	healthTTL     = 5 * time.Second
	probeTimeout  = 4 * time.Second
	statusUp      = "up"
	statusDown    = "down"
	statusUnknown = "unknown"
)

type healthCheck struct {
	Status    string `json:"status"`
	LatencyMS int64  `json:"latency_ms"`
	Detail    string `json:"detail"`
}

type healthReport struct {
	Status string                 `json:"status"`
	Time   string                 `json:"time"`
	Checks map[string]healthCheck `json:"checks"`
}

var probeClient = &http.Client{Timeout: probeTimeout}

// httpProbe GETs base+path; empty base is "unknown" (not configured), 2xx is up.
func httpProbe(ctx context.Context, base, path string) healthCheck {
	if base == "" {
		return healthCheck{Status: statusUnknown, Detail: "not configured"}
	}
	pctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	start := time.Now()
	req, err := http.NewRequestWithContext(pctx, http.MethodGet, base+path, nil)
	if err != nil {
		return healthCheck{Status: statusDown, Detail: "bad url"}
	}
	res, err := probeClient.Do(req)
	ms := time.Since(start).Milliseconds()
	if err != nil {
		return healthCheck{Status: statusDown, LatencyMS: ms, Detail: "unreachable"}
	}
	_ = res.Body.Close()
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		return healthCheck{Status: statusUp, LatencyMS: ms, Detail: res.Status}
	}
	return healthCheck{Status: statusDown, LatencyMS: ms, Detail: res.Status}
}

func depCheck(v string, start time.Time) healthCheck {
	st := statusDown
	if v == statusUp {
		st = statusUp
	}
	return healthCheck{Status: st, LatencyMS: time.Since(start).Milliseconds(), Detail: v}
}

func (s *server) llmStatus() string {
	if s.o.ReasoningHealth != nil {
		return s.o.ReasoningHealth()
	}
	if s.o.Service != nil {
		return s.o.Service.ReasoningHealth()
	}
	return statusUp
}

// computeHealth probes every component concurrently, bounded by probeTimeout.
func (s *server) computeHealth(ctx context.Context) healthReport {
	checks := map[string]healthCheck{}
	var cmu sync.Mutex
	var wg sync.WaitGroup
	run := func(name string, f func() healthCheck) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := f()
			cmu.Lock()
			checks[name] = c
			cmu.Unlock()
		}()
	}
	run("postgres", func() healthCheck {
		start := time.Now()
		if s.ping == nil {
			return healthCheck{Status: statusUnknown, Detail: "not configured"}
		}
		pctx, cancel := context.WithTimeout(ctx, probeTimeout)
		defer cancel()
		if err := s.ping(pctx); err != nil {
			return healthCheck{Status: statusDown, LatencyMS: time.Since(start).Milliseconds(), Detail: "ping failed"}
		}
		return healthCheck{Status: statusUp, LatencyMS: time.Since(start).Milliseconds(), Detail: "ok"}
	})
	run("llm", func() healthCheck { return depCheck(s.llmStatus(), time.Now()) })
	run("collector", func() healthCheck {
		if s.o.CollectorURL == "" {
			return healthCheck{Status: statusUnknown, Detail: "not configured"}
		}
		return depCheck(s.collector(), time.Now())
	})
	if s.o.TelemetryHealth != nil {
		run("telemetry", func() healthCheck { return depCheck(s.telemetryDep(ctx), time.Now()) })
	}
	run("prometheus", func() healthCheck { return httpProbe(ctx, s.o.PrometheusURL, "/-/ready") })
	run("loki", func() healthCheck { return httpProbe(ctx, s.o.LokiURL, "/ready") })
	run("tempo", func() healthCheck { return httpProbe(ctx, s.o.TempoURL, "/ready") })
	run("grafana", func() healthCheck { return httpProbe(ctx, s.o.GrafanaURL, "/api/health") })
	run("worker", func() healthCheck { return httpProbe(ctx, s.o.WorkerURL, "/healthz") })
	wg.Wait()

	status := "ok"
	if checks["postgres"].Status == statusDown {
		status = "down"
	} else {
		for _, c := range checks {
			if c.Status == statusDown {
				status = "degraded"
				break
			}
		}
	}
	return healthReport{Status: status, Time: time.Now().UTC().Format(time.RFC3339), Checks: checks}
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	if time.Since(s.hAt) < healthTTL && s.hVal.Checks != nil {
		v := s.hVal
		s.mu.Unlock()
		writeHealth(w, v)
		return
	}
	s.mu.Unlock()
	v := s.computeHealth(r.Context())
	s.mu.Lock()
	s.hAt, s.hVal = time.Now(), v
	s.mu.Unlock()
	writeHealth(w, v)
}

func writeHealth(w http.ResponseWriter, v healthReport) {
	code := 200
	if v.Status == "down" {
		code = 503
	}
	writeJSON(w, code, v)
}
