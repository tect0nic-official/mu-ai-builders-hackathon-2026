# CHA-BAGAN OPS AI — developer entrypoints. Run `make help`.
# Policy: no local image builds (CI builds images). Lint/typecheck/test only.

SHELL := /bin/bash
.DEFAULT_GOAL := help

CORE      := services/core
COMPOSE   := docker compose -f docker-compose.yml
OBS       := docker compose -f infra/observability/docker-compose.yml
CONFIG    ?= $(CORE)/config
SCENARIO  ?= A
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
.PHONY: up down reset obs-up obs-down lb-up ps logs
up: ## Start Postgres/Redis/etc (official images only)
	$(COMPOSE) up -d
down: ## Stop infra
	$(COMPOSE) down
reset: ## Stop infra and wipe volumes (destroys local data)
	$(COMPOSE) down -v
obs-up: ## Start OTel Collector, Prometheus, Loki, Tempo, Grafana
	$(OBS) up -d
obs-down: ## Stop observability stack
	$(OBS) down
lb-up: ## nginx LB :8080 -> API :8001/:8002
	docker run --rm -d --name mu-lb -p 8080:8080 -v "$(PWD)/infra/observability/lb/nginx.conf:/etc/nginx/nginx.conf:ro" --add-host=host.docker.internal:host-gateway nginx:alpine
ps: ## Show running containers
	$(COMPOSE) ps
logs: ## Tail infra logs
	$(COMPOSE) logs -f --tail=100

## ---------- run (native) ----------
.PHONY: api1 api2 worker web dev
api1: ## API instance 1 on :8001
	cd $(CORE) && PORT=8001 INSTANCE_ID=api-1 go run ./cmd/api
api2: ## API instance 2 on :8002
	cd $(CORE) && PORT=8002 INSTANCE_ID=api-2 go run ./cmd/api
worker: ## Background worker (outbox, analysis)
	cd $(CORE) && go run ./cmd/worker
web: ## Next.js operator UI on :3000
	pnpm --filter @mu/web dev
dev: ## Run api1, api2, worker, web together (Ctrl-C stops all)
	@trap 'kill 0' INT TERM; $(MAKE) api1 & $(MAKE) api2 & $(MAKE) worker & $(MAKE) web & wait

## ---------- data ----------
.PHONY: seed replay fixtures-check
seed: ## Load scenario fixture into store (SCENARIO=A)
	cd $(CORE) && go run ./cmd/seed --scenario $(SCENARIO) --fixtures ../../fixtures/corrected
replay: ## Send scenario traces/logs to OTel Collector (SCENARIO=I)
	python3 -I tools/replay_otlp.py $(SCENARIO) --shift-to-now
fixtures-check: ## Verify fixtures + acceptance cases
	python3 -I tools/check_fixtures.py
	python3 -I tools/check_cases.py

## ---------- quality ----------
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
