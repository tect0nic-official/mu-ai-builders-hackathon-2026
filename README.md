# MU AI Builders Hackathon 2026

Monorepo skeleton for the hackathon project (problem TBD).

## Stack
- web: Next.js (TS) :3000
- api: Node/Express (MongoDB, Redis, Kafka) :4000
- core: Go (Postgres, Redis, Kafka) :8080
- engine: Rust Kafka consumer :9000
- Infra: Postgres 18 (RLS), MongoDB 8, Redis 8, Kafka (KRaft); GitHub Actions -> GHCR -> k8s / VPS
- Observability: OpenTelemetry (+ Collector), Prometheus, Grafana, Loki, Tempo, Sentry

## Layout
```
apps/web  services/{api,core,engine}  packages/shared
db/postgres  infra/k8s  docs  .github
```
See [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md).

## Quickstart
```bash
cp .env.example .env
docker compose up -d          # infra only (official images)
pnpm install
pnpm --filter web dev
pnpm --filter api dev
cd services/core && go run ./cmd/core
cd services/engine && cargo run
```
Never build images locally; CI builds and pushes to GHCR.

## Workflow
Issue first, branch `<type>/<issue#>-<slug>`, PR to main with `Closes #N`. Rules in [AGENTS.md](AGENTS.md); work tracking in [TODO.md](TODO.md).
