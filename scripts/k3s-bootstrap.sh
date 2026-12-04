#!/usr/bin/env bash
# Idempotent k3s bootstrap (Ubuntu 24.04, single node). Run as root: ssh mu-vps 'bash -s' < scripts/k3s-bootstrap.sh
set -euo pipefail
[ "$(id -u)" -eq 0 ] || { echo "run as root" >&2; exit 1; }
if [ -z "$(swapon --show --noheadings)" ]; then
  [ -f /swapfile ] || { fallocate -l 2G /swapfile; chmod 600 /swapfile; mkswap /swapfile; }
  swapon /swapfile
  grep -q '^/swapfile' /etc/fstab || echo '/swapfile none swap sw 0 0' >> /etc/fstab
fi
if ! command -v k3s >/dev/null; then
  curl -sfL https://get.k3s.io | INSTALL_K3S_EXEC="server --disable traefik --disable servicelb --disable metrics-server --write-kubeconfig-mode 600" sh -
fi
command -v ufw >/dev/null || apt-get install -y ufw
for p in 22 80 8080 3001 9090 13133; do ufw allow "$p/tcp" >/dev/null; done
ufw --force enable
mkdir -p /opt/mu
k3s kubectl get nodes
echo "Next: put /opt/mu/.env on the VPS (see .env.prod.example); set repo vars/secrets (docs/DEPLOY.md). 6443 stays closed."
