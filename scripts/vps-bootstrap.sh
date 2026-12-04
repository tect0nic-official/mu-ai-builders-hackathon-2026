#!/usr/bin/env bash
# Idempotent VPS bootstrap. Run as root: ssh mu-vps 'bash -s' < scripts/vps-bootstrap.sh
set -euo pipefail
[ "$(id -u)" -eq 0 ] || { echo "run as root" >&2; exit 1; }
if ! command -v docker >/dev/null || ! docker compose version >/dev/null 2>&1; then
  . /etc/os-release
  apt-get update -y
  apt-get install -y ca-certificates curl gnupg ufw
  install -m 0755 -d /etc/apt/keyrings
  curl -fsSL "https://download.docker.com/linux/${ID}/gpg" -o /etc/apt/keyrings/docker.asc
  chmod a+r /etc/apt/keyrings/docker.asc
  echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/${ID} ${VERSION_CODENAME} stable" > /etc/apt/sources.list.d/docker.list
  apt-get update -y
  apt-get install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
fi
systemctl enable --now docker
command -v ufw >/dev/null || apt-get install -y ufw
for p in 22 80 8080 3001; do ufw allow "$p/tcp" >/dev/null; done
ufw --force enable
mkdir -p /opt/mu
cat <<'N'
Bootstrap done. Next:
  1. Create /opt/mu/.env from .env.prod.example (real secrets).
  2. make vps-deploy   (or run the Deploy workflow)
  3. Optional observability: docker compose -f docker-compose.prod.yml --profile obs up -d
  4. Private GHCR images: docker login ghcr.io on the VPS.
N
