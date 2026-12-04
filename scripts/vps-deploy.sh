#!/usr/bin/env bash
# Run locally. Needs ssh alias `mu-vps`. Syncs deploy files and restarts the stack.
set -euo pipefail
cd "$(dirname "$0")/.."
rsync -az --relative docker-compose.prod.yml infra/nginx/nginx.prod.conf infra/postgres \
  infra/observability db/postgres/migrations mu-vps:/opt/mu/
ssh mu-vps 'cd /opt/mu && docker compose -f docker-compose.prod.yml pull && docker compose -f docker-compose.prod.yml up -d --remove-orphans'
