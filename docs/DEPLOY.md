# VPS deployment (160.25.5.64, Ubuntu 24.04, k3s primary)

## Pipeline
```mermaid
flowchart LR
  A[PR merge to main] --> B[CI tests]
  B --> C[Images: build + push to GHCR, tag sha-xxxxxxx]
  C --> D[Deploy workflow]
  D --> D1[kustomize render with SHA tag]
  D1 --> D2[scp rendered.yaml to /opt/mu]
  D2 --> D3[ssh: apply secrets + kubectl apply]
  D3 --> D4[rollout status, 180s]
  D4 -->|fail| D5[rollout undo + exit 1]
  D4 -->|ok| D6[prune pods + crictl rmi --prune]
  D3 --> V[(VPS k3s, namespace mu)]
```
The VPS never clones the repo; it only holds `/opt/mu/.env` and `/opt/mu/rendered.yaml`.

## One-time setup
1. ssh alias `mu-vps` in `~/.ssh/config`.
2. `make k3s-bootstrap` (swap, k3s without traefik/servicelb/metrics-server, ufw 22/80/8080/3001; 6443 closed).
3. Create `/opt/mu/.env` from `.env.prod.example` (DATABASE_URL host `postgres`, real passwords, LLM keys, `CORS_ORIGINS`).
4. Repo settings: vars `VPS_ENABLED=true`, optional `DEPLOY_TARGET` (`k8s` default | `compose`), `PUBLIC_API_URL` (e.g. `http://160.25.5.64:8080`, baked into web image); secrets `VPS_HOST`, `VPS_USER`, `VPS_SSH_KEY`, optional `GHCR_TOKEN` (falls back to `GITHUB_TOKEN`).
5. Merge to main, or run the Deploy workflow manually. Web: `http://160.25.5.64`, API: `:8080`.

## Manual / ops
- `make k8s-render`, `make k8s-status`, `make k8s-logs`.
- Observability: the deploy renders `overlays/vps-full` (vps + obs) by default; set repo var `K8S_OVERLAY=vps` to skip it. Stack: otel-collector, prometheus (`:9090`, 24h), loki (24h, Loki's minimum), tempo (12h), grafana (`:3001`, anonymous viewer, admin password `GF_ADMIN_PASSWORD` required in `.env`). Storage is emptyDir (ephemeral). Limits total 688Mi. Open the ports: `ufw allow 9090/tcp && ufw allow 13133/tcp` (3001 is already allowed).
- The `app_user` password is applied only on first DB init; on an existing volume run `ALTER ROLE app_user PASSWORD ...`.
- Images use `IfNotPresent`, so cached SHA images survive restarts after the pull token expires.

## Migrations
Postgres only runs `docker-entrypoint-initdb.d` on first init, so schema changes ship through `/migrate` (`services/core/cmd/migrate`, in the core image, reads `/migrations`). It records versions in `schema_migrations`, runs each pending file in its own transaction under an advisory lock (safe to run concurrently), and is a no-op when up to date. On an existing DB with an empty `schema_migrations`, 0001-0003 are baselined as applied. It connects as the owner role via `DATABASE_MIGRATE_URL` (fallback `DATABASE_URL`); k8s runs it as an api/worker initContainer, compose-prod as the one-shot `migrate` service. Grants for `app_user` must live in the migration itself. Locally: `make migrate`. Never edit an applied migration; add a new one.

## Compose fallback
Set `DEPLOY_TARGET=compose`, or manually: `make vps-bootstrap`, create `/opt/mu/.env`, `make vps-deploy`; observability via `docker compose -f docker-compose.prod.yml --profile obs up -d`. Do not run both stacks (ports clash).
