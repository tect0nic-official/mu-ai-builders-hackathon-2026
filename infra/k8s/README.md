# Kubernetes (kustomize, k3s single node)

```
base/           namespace `mu`: postgres StatefulSet, api x2, worker, web, edge (nginx, NodePort 30080/30808)
overlays/vps    pinned images (CI sets SHA tag) + edge hostPort 80/8080
overlays/obs    collector, prometheus (9090), loki, tempo, grafana (3001)
overlays/vps-full  vps + obs (default deploy)
```

Render: `kustomize build --load-restrictor LoadRestrictionsNone infra/k8s/overlays/vps` (ConfigMaps are generated from `db/postgres/migrations` and `infra/nginx/nginx.k8s.conf`).
Secrets `mu-env` (from `.env`) and `ghcr` (pull secret) are created at deploy time, never committed. See docs/DEPLOY.md.
