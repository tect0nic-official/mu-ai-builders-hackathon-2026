# VPS deployment (160.25.5.64)

1. Add an ssh alias `mu-vps` (root or sudo user) to `~/.ssh/config`.
2. `make vps-bootstrap` installs Docker + compose, opens ufw (22, 80, 8080, 3001), creates `/opt/mu`.
3. On the VPS create `/opt/mu/.env` from `.env.prod.example` (real passwords, LLM keys, `CORS_ORIGINS`).
4. Private GHCR images: `docker login ghcr.io` on the VPS with a read:packages token.
5. `make vps-deploy` (rsync + pull + up). Web is at `http://160.25.5.64`, API at `:8080`.
6. Observability: `docker compose -f docker-compose.prod.yml --profile obs up -d`; Grafana at `:3001` (admin / `GF_ADMIN_PASSWORD`).
7. Use `make vps-ps` / `make vps-logs`. The DB role password is applied only on first DB init; for existing volumes run `ALTER ROLE app_user PASSWORD ...`.

## CI deploy
Set repo var `VPS_ENABLED=true`, optional var `PUBLIC_API_URL` (baked into the web image, e.g. `http://160.25.5.64:8080`), and secrets `VPS_HOST`, `VPS_USER`, `VPS_SSH_KEY`, `GHCR_TOKEN`. Deploy runs after a successful Images run on main, or manually via workflow_dispatch.
