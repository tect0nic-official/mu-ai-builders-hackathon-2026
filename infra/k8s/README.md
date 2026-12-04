# Kubernetes (kustomize)

```
base/                 namespace `mu`, Deployments+Services (web, api, core, engine), HPA (api, core),
                      ConfigMap, Ingress (ingress-nginx + cert-manager), NetworkPolicies
overlays/staging      image tag + replicas
overlays/prod         image tag + replicas
```

Render / apply: `kubectl kustomize infra/k8s/overlays/staging` · `kubectl apply -k infra/k8s/overlays/prod`.
Pin prod tags to an immutable `sha-<short>` or semver tag (edit `images:` in the overlay).

## Secrets
`base/secret.example.yaml` is NOT part of the kustomization. Create `mu-secrets` out-of-band
(kubectl, sealed-secrets or external-secrets). Never commit real values.

## Data stores
Not included. Use operators or managed services:
- Postgres: CloudNativePG (or managed). Apply `db/postgres/migrations` and create `app_user` (non-owner, NOBYPASSRLS).
- Kafka: Strimzi (KRaft) or managed.
- MongoDB: MongoDB Community Operator or Atlas.
- Redis: operator or managed.
Update `mu-config` / `mu-secrets` URLs accordingly, and add NetworkPolicy egress rules to the stores' namespace/ports
(default-deny blocks them until you do).

## Prereqs
ingress-nginx, cert-manager (ClusterIssuer `letsencrypt-prod`), metrics-server (HPA). Replace `example.com` in ingress/configmap.
