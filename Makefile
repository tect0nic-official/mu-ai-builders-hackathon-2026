# CHA-BAGAN OPS AI — developer entrypoints. Run `make help`.
# Policy: no local image builds (CI builds images). Lint/typecheck/test only.

SHELL := /bin/bash
.DEFAULT_GOAL := help

CORE      := services/core
COMPOSE   := docker compose -f docker-compose.yml
OBS       := docker compose -f infra/observability/docker-compose.yml
CONFIG    ?= $(CORE)/config
SCENARIO  ?= A
# Paths are relative to services/core (commands run there); overrides the repo-root values in .env.
RUNENV    := CONFIG_DIR=config FIXTURES_DIR=../../fixtures/corrected
-include .env
export

.PHONY: help
help: ## List targets
	@grep -hE '^[a-zA-Z0-9_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*?## "}{printf "  \033[36m%-18s\033[0m %s\n",$$1,$$2}'

## ---------- setup ----------
.PHONY: setup env install
setup: env install ## First-time setup (.env + deps)
env: ## Create .env from example if missing
	@test -f .env || (cp .env.example .env && echo "created .env")
install: ## Install Node + Go deps
	pnpm install
	cd $(CORE) && go mod download

## ---------- infra ----------
.PHONY: obs-demo collector-outage replay-live
.PHONY: up down reset obs-up obs-down lb-up kill-api1 migrate ps logs
up: ## Start Postgres/Redis/etc (official images only)
	$(COMPOSE) up -d
down: ## Stop infra
	$(COMPOSE) down
reset: ## Stop infra and wipe volumes (destroys local data)
	$(COMPOSE) down -v
obs-up: ## Start OTel Collector, Prometheus, Loki, Tempo, Grafana
	$(COMPOSE) --profile obs up -d otel-collector prometheus loki tempo grafana
obs-down: ## Stop observability stack
	$(COMPOSE) --profile obs stop otel-collector prometheus loki tempo grafana
obs-demo: obs-up ## Obs stack + replay scenario I shifted to now (R7/R13 demo)
	@sleep 5
	python3 -I tools/replay_otlp.py I --shift-to-now
collector-outage: ## R7 fault 3: stop the Collector 90s, then restart
	bash infra/observability/faults/collector_outage.sh 90
lb-up: ## nginx LB :8080 -> API :8001/:8002 (infra/nginx/nginx.conf)
	$(COMPOSE) up -d lb
kill-api1: ## R17 demo: kill API instance 1 (:8001)
	fuser -k 8001/tcp || true
migrate: ## Apply db/postgres/migrations via the versioned runner (owner role)
	@cd services/core && DATABASE_MIGRATE_URL="$${DATABASE_MIGRATE_URL:-$${DATABASE_ADMIN_URL:-postgres://postgres:postgres@localhost:5432/mu}}" MIGRATIONS_DIR=../../db/postgres/migrations go run ./cmd/migrate
ps: ## Show running containers
	$(COMPOSE) ps
logs: ## Tail infra logs
	$(COMPOSE) logs -f --tail=100

## ---------- run (native) ----------
.PHONY: api1 api2 worker web dev demo-offline record-llm
api1: ## API instance 1 on :8001
	cd $(CORE) && $(RUNENV) PORT=8001 INSTANCE_ID=api-1 go run ./cmd/api
api2: ## API instance 2 on :8002
	cd $(CORE) && $(RUNENV) PORT=8002 INSTANCE_ID=api-2 go run ./cmd/api
demo-offline: ## API :8001 fully offline: recorded AI output replay (no Gemini/network)
	cd $(CORE) && $(RUNENV) REASONING_ADAPTER=replay PORT=8001 INSTANCE_ID=api-1 go run ./cmd/api
record-llm: ## Record live LLM output for scenarios A-R into fixtures/llm-recordings (needs keys in .env)
	cd $(CORE) && $(RUNENV) go run ./cmd/record-llm
worker: ## Background worker (outbox, analysis)
	cd $(CORE) && $(RUNENV) go run ./cmd/worker
web: ## Next.js operator UI on :3000
	pnpm --filter @mu/web dev
dev: ## Run api1, api2, worker, web together (Ctrl-C stops all)
	@trap 'kill 0' INT TERM; $(MAKE) api1 & $(MAKE) api2 & $(MAKE) worker & $(MAKE) web & wait

## ---------- data ----------
.PHONY: seed replay fixtures-check
seed: ## Load scenario fixture into store (SCENARIO=A)
	cd $(CORE) && $(RUNENV) go run ./cmd/seed --scenario $(SCENARIO) --fixtures ../../fixtures/corrected
replay-live: ## Replay SCENARIO (A..H) into the local Collector, then run it with TELEMETRY_ADAPTER=live
	python3 -I tools/replay_otlp.py $(SCENARIO) --scrape-wait $${SCRAPE_WAIT:-20}
	cd $(CORE) && $(RUNENV) STORE=memory TELEMETRY_ADAPTER=live go run ./cmd/seed --scenario $(SCENARIO) --fixtures ../../fixtures/corrected
replay: ## Send scenario traces/logs to OTel Collector (SCENARIO=I)
	python3 -I tools/replay_otlp.py $(SCENARIO) --shift-to-now
fixtures-check: ## Verify fixtures + acceptance cases
	python3 -I tools/check_fixtures.py
	python3 -I tools/check_cases.py

## ---------- quality ----------
.PHONY: chaos chaos-k8s
chaos: ## Chaos test (needs TEST_DATABASE_URL, migrated Postgres)
	cd $(CORE) && go test -count=1 -v ./internal/chaos
chaos-k8s: ## Chaos test against k3s prod (deletes pods; ssh mu-vps)
	scripts/chaos-k8s.sh

.PHONY: test test-go test-node lint lint-go lint-node typecheck fmt check
test: test-go test-node ## All tests
test-go: ## Go tests (race detector)
	cd $(CORE) && go test -race ./...
test-node: ## Node tests
	pnpm -r test
lint: lint-go lint-node ## All linters
lint-go:
	cd $(CORE) && go vet ./...
lint-node:
	pnpm -r lint
typecheck: ## TS typecheck
	pnpm -r typecheck
fmt: ## Format Go + TS
	cd $(CORE) && gofmt -w .
	pnpm -r format
check: lint typecheck test ## Everything CI runs

## ---------- VPS (ssh alias mu-vps) ----------
.PHONY: vps-bootstrap vps-deploy vps-logs vps-ps
vps-bootstrap: ## Install Docker + firewall on the VPS (one-time)
	ssh mu-vps 'bash -s' < scripts/vps-bootstrap.sh
vps-deploy: ## Sync files and pull/up on the VPS
	scripts/vps-deploy.sh
vps-logs: ## Tail VPS logs
	ssh mu-vps 'cd /opt/mu && docker compose -f docker-compose.prod.yml logs -f --tail=100'
vps-ps: ## VPS container status
	ssh mu-vps 'cd /opt/mu && docker compose -f docker-compose.prod.yml ps'

## ---------- k3s (primary deploy) ----------
.PHONY: k3s-bootstrap k8s-render k8s-status k8s-logs
k3s-bootstrap: ## Install k3s + swap + firewall on the VPS (one-time)
	ssh mu-vps 'bash -s' < scripts/k3s-bootstrap.sh
k8s-render: ## Render overlays/vps to /tmp/rendered.yaml
	kustomize build --load-restrictor LoadRestrictionsNone infra/k8s/overlays/vps > /tmp/rendered.yaml
k8s-status: ## Pods and services on the VPS
	ssh mu-vps 'k3s kubectl -n mu get pods,svc'
k8s-logs: ## Tail api logs on the VPS
	ssh mu-vps 'k3s kubectl -n mu logs -l app=api --tail=100 -f --max-log-requests=4'
