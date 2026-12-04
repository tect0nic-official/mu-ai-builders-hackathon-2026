// Package telemetry wires Prometheus metrics, OpenTelemetry tracing and trace-aware slog.
package telemetry

import (
	"context"
	"log/slog"
	"net"
	"net/url"
	"os"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// Metrics holds every exported series (names are what Prometheus/Grafana expect).
type Metrics struct {
	Registry    *prometheus.Registry
	Instance    string
	HTTPTotal   *prometheus.CounterVec
	HTTPLatency *prometheus.HistogramVec
	StageDur    *prometheus.HistogramVec
	Heartbeat   prometheus.Gauge
	BurnRate    *prometheus.GaugeVec
	Breaker     *prometheus.GaugeVec
	DegradedG   prometheus.Gauge
	Calib       *prometheus.GaugeVec
	Reverts     *prometheus.CounterVec
	QueueAge    prometheus.Gauge
	QueueDepth  prometheus.Gauge
	TelemetryUp prometheus.Gauge
	AgentSteps  *prometheus.CounterVec
	AgentBudget *prometheus.CounterVec
	Events      *prometheus.CounterVec
}

func NewMetrics(instance string) *Metrics {
	m := &Metrics{Registry: prometheus.NewRegistry(), Instance: instance}
	m.HTTPTotal = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "http_server_requests_total", Help: "HTTP requests."}, []string{"instance", "route", "method", "code"})
	m.HTTPLatency = prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "http_server_request_duration_seconds", Help: "HTTP request duration.", Buckets: prometheus.DefBuckets}, []string{"instance", "route", "method", "code"})
	m.StageDur = prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "cha_pipeline_stage_duration_seconds", Help: "Pipeline stage duration.", Buckets: []float64{.001, .005, .01, .05, .1, .5, 1, 5, 30}}, []string{"stage"})
	m.Heartbeat = prometheus.NewGauge(prometheus.GaugeOpts{Name: "cha_pipeline_heartbeat_timestamp", Help: "Unix time of the last worker heartbeat."})
	m.BurnRate = prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "cha_burn_rate", Help: "Burn rate at incident detection."}, []string{"incident", "service"})
	m.Breaker = prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "cha_llm_breaker_state", Help: "LLM circuit breaker per provider: 0 closed, 1 open, 2 half-open."}, []string{"provider"})
	m.DegradedG = prometheus.NewGauge(prometheus.GaugeOpts{Name: "cha_reasoning_degraded", Help: "1 when the last attribution fell back from reasoning."})
	m.Calib = prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "cha_attribution_calibration", Help: "Attribution accuracy per confidence bucket; bucket=brier is the Brier score."}, []string{"bucket"})
	m.Reverts = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "cha_controller_reverts_total", Help: "Platform actions reverted by a controller or compensation."}, []string{"reason"})
	m.QueueAge = prometheus.NewGauge(prometheus.GaugeOpts{Name: "cha_outbox_oldest_age_seconds", Help: "Age of the oldest unprocessed outbox message (0 when empty)."})
	m.QueueDepth = prometheus.NewGauge(prometheus.GaugeOpts{Name: "cha_outbox_depth", Help: "Unprocessed outbox messages."})
	m.TelemetryUp = prometheus.NewGauge(prometheus.GaugeOpts{Name: "cha_telemetry_up", Help: "1 when the telemetry path (collector/backends) is reachable."})
	m.AgentSteps = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "cha_agent_steps_total", Help: "Agent loop steps by typed tool and outcome."}, []string{"tool", "outcome"})
	m.AgentBudget = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "cha_agent_budget_exhausted_total", Help: "Agent loops stopped by an exhausted budget."}, []string{"kind"})
	m.Events = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "cha_domain_events_total", Help: "Domain events published on the in-process bus."}, []string{"event"})
	m.Registry.MustRegister(m.AgentSteps, m.AgentBudget, m.Events, resilienceCollector{})
	m.TelemetryUp.Set(1)
	m.Registry.MustRegister(m.Reverts, m.QueueAge, m.QueueDepth, m.TelemetryUp, collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		m.HTTPTotal, m.HTTPLatency, m.StageDur, m.Heartbeat, m.BurnRate, m.Breaker, m.DegradedG, m.Calib)
	return m
}

// Instr implements app.Instrument with spans + metrics.
type Instr struct {
	M      *Metrics
	Tracer trace.Tracer
}

func NewInstr(m *Metrics) *Instr { return &Instr{M: m, Tracer: otel.Tracer("cha-bagan")} }

func (i *Instr) Stage(ctx context.Context, stage string) (context.Context, func(error)) {
	ctx, span := i.Tracer.Start(ctx, "pipeline."+stage, trace.WithAttributes(attribute.String("stage", stage)))
	start := time.Now()
	return ctx, func(err error) {
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, "stage failed")
		}
		span.End()
		i.M.StageDur.WithLabelValues(stage).Observe(time.Since(start).Seconds())
	}
}

func (i *Instr) Burn(incident, service string, v float64) {
	i.M.BurnRate.WithLabelValues(incident, service).Set(v)
}

func (i *Instr) AgentStep(tool, outcome string) { i.M.AgentSteps.WithLabelValues(tool, outcome).Inc() }
func (i *Instr) AgentExhausted(kind string)     { i.M.AgentBudget.WithLabelValues(kind).Inc() }

// DomainEvent counts a bus event (metrics subscriber, app.EventCounter).
func (i *Instr) DomainEvent(name string) { i.M.Events.WithLabelValues(name).Inc() }

func (i *Instr) Revert(reason string) { i.M.Reverts.WithLabelValues(reason).Inc() }

func (i *Instr) Breaker(provider string, code int) {
	i.M.Breaker.WithLabelValues(provider).Set(float64(code))
}

func (i *Instr) Calibration(bucket string, v float64) { i.M.Calib.WithLabelValues(bucket).Set(v) }

func (i *Instr) Degraded(b bool) {
	if b {
		i.M.DegradedG.Set(1)
	} else {
		i.M.DegradedG.Set(0)
	}
}

// InitTracing installs the OTLP/HTTP exporter when OTEL_EXPORTER_OTLP_ENDPOINT is set; otherwise tracing is a no-op.
func InitTracing(ctx context.Context, service string) (func(context.Context) error, error) {
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))
	if os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") == "" {
		return func(context.Context) error { return nil }, nil
	}
	exp, err := otlptracehttp.New(ctx)
	if err != nil {
		return nil, err
	}
	res := resource.NewSchemaless(attribute.String("service.name", service), attribute.String("deployment.environment", envOr("APP_ENV", "development")))
	tp := sdktrace.NewTracerProvider(sdktrace.WithBatcher(exp), sdktrace.WithResource(res))
	otel.SetTracerProvider(tp)
	return tp.Shutdown, nil
}

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

// NewLogger returns a JSON slog logger that stamps trace_id/span_id from the context.
func NewLogger(service, instance string) *slog.Logger {
	h := &traceHandler{Handler: slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})}
	return slog.New(h).With("service", service, "instance_id", instance)
}

type traceHandler struct{ slog.Handler }

func (h *traceHandler) Handle(ctx context.Context, r slog.Record) error {
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		r.AddAttrs(slog.String("trace_id", sc.TraceID().String()), slog.String("span_id", sc.SpanID().String()))
	}
	return h.Handler.Handle(ctx, r)
}
func (h *traceHandler) WithAttrs(a []slog.Attr) slog.Handler {
	return &traceHandler{h.Handler.WithAttrs(a)}
}
func (h *traceHandler) WithGroup(n string) slog.Handler { return &traceHandler{h.Handler.WithGroup(n)} }

// DialOK reports whether the host of an OTLP endpoint URL accepts TCP (default port 4318).
func DialOK(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" {
		return false
	}
	host := u.Host
	if u.Port() == "" {
		host = net.JoinHostPort(u.Hostname(), "4318")
	}
	c, err := net.DialTimeout("tcp", host, 500*time.Millisecond)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}
