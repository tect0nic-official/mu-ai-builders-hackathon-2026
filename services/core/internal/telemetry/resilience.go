package telemetry

import (
	"github.com/prometheus/client_golang/prometheus"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/adapters/resilience"
)

var (
	bulkheadDesc = prometheus.NewDesc("cha_bulkhead_rejected_total", "Calls rejected because the adapter bulkhead was full.", []string{"adapter"}, nil)
	retryDesc    = prometheus.NewDesc("cha_retry_budget_exhausted_total", "Retries denied because the adapter retry budget was exhausted.", []string{"adapter"}, nil)
)

// resilienceCollector exports the per-adapter bulkhead and retry-budget counters.
type resilienceCollector struct{}

func (resilienceCollector) Describe(ch chan<- *prometheus.Desc) { ch <- bulkheadDesc; ch <- retryDesc }

func (resilienceCollector) Collect(ch chan<- prometheus.Metric) {
	for _, s := range resilience.Rejected() {
		ch <- prometheus.MustNewConstMetric(bulkheadDesc, prometheus.CounterValue, float64(s.Count), s.Adapter)
	}
	for _, s := range resilience.Exhausted() {
		ch <- prometheus.MustNewConstMetric(retryDesc, prometheus.CounterValue, float64(s.Count), s.Adapter)
	}
}
