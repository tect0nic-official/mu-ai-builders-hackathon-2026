// Command api serves the CHA-BAGAN HTTP API (run two instances behind nginx).
package main

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"syscall"
	"time"

	"net/http"

	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/bootstrap"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/config"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/httpapi"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/telemetry"
	"github.com/tect0nic-official/mu-ai-builders-hackathon-2026/services/core/internal/worker"
)

func main() {
	env, err := config.Load()
	log := telemetry.NewLogger("api", env.InstanceID)
	if err != nil {
		log.Error("invalid config", "err", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	shutdownTrace, err := telemetry.InitTracing(ctx, "api")
	if err != nil {
		log.Error("tracing", "err", err)
		os.Exit(1)
	}
	rt, err := bootstrap.Build(ctx, env, "api", log)
	if err != nil {
		log.Error("bootstrap", "err", err)
		os.Exit(1)
	}
	defer rt.Close()
	go rt.WatchSLO(ctx, bootstrap.SLOReloadInterval)
	if env.Store == "memory" { // dev mode: no separate worker process
		go (&worker.Worker{Svc: rt.Svc, Store: rt.Store, Instance: env.InstanceID, Metrics: rt.Metrics, Log: log, Probe: rt.TelemetryProbe}).Run(ctx)
	}
	srv := &http.Server{
		Addr: ":" + env.Port, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 60 * time.Second,
		Handler: httpapi.NewRouter(httpapi.Options{Service: rt.Svc, SLO: rt.SLO, Metrics: rt.Metrics, Instance: env.InstanceID, CORSOrigins: env.CORSOrigins, GithubWebhookSecret: env.GithubWebhookSecret,
			CollectorURL:  env.OTLPEndpoint,
			PrometheusURL: env.PrometheusURL, LokiURL: env.LokiURL, TempoURL: env.TempoURL, GrafanaURL: env.GrafanaURL, WorkerURL: env.WorkerURL, TelemetryHealth: liveHealth(rt), Log: log}),
	}
	go func() {
		log.Info("api listening", "addr", srv.Addr, "store", env.Store)
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			log.Error("server failed", "err", err)
			os.Exit(1)
		}
	}()
	<-ctx.Done()
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(sctx); err != nil {
		log.Error("shutdown", "err", err)
	}
	_ = shutdownTrace(sctx)
}

// liveHealth exposes backend health on /readyz only in live mode.
func liveHealth(rt *bootstrap.Runtime) func(context.Context) error {
	if rt.Telemetry.Mode != "live" {
		return nil
	}
	return rt.Telemetry.Health
}
