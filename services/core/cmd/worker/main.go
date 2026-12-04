// Command worker drains the outbox (attribution) and sweeps approval timeouts as the elected leader.
package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/bootstrap"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/config"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/telemetry"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/worker"
)

func main() {
	env, err := config.Load()
	if env.InstanceID == "api-1" {
		env.InstanceID = "worker-" + hostname()
	}
	log := telemetry.NewLogger("worker", env.InstanceID)
	if err != nil || env.Store != "postgres" {
		log.Error("invalid config: worker needs STORE=postgres and DATABASE_URL", "err", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	shutdownTrace, err := telemetry.InitTracing(ctx, "worker")
	if err != nil {
		log.Error("tracing", "err", err)
		os.Exit(1)
	}
	rt, err := bootstrap.Build(ctx, env, "worker", log)
	if err != nil {
		log.Error("bootstrap", "err", err)
		os.Exit(1)
	}
	defer rt.Close()
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.HandlerFor(rt.Metrics.Registry, promhttp.HandlerOpts{}))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"status":"ok"}`)) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if rt.Svc.Ping(r.Context()) != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{"status":"ready"}`))
	})
	srv := &http.Server{Addr: ":" + env.WorkerPort, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			log.Error("worker http failed", "err", err)
			os.Exit(1)
		}
	}()
	log.Info("worker started", "addr", srv.Addr)
	(&worker.Worker{Svc: rt.Svc, Store: rt.Store, Instance: env.InstanceID, Metrics: rt.Metrics, Log: log, Probe: rt.TelemetryProbe}).Run(ctx)
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(sctx)
	_ = shutdownTrace(sctx)
}

func hostname() string {
	h, _ := os.Hostname()
	if h == "" {
		h = "1"
	}
	return h
}
