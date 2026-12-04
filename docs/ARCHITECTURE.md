# Architecture

```mermaid
flowchart LR
  U[Browser] --> W[web :3000 Next.js]
  W --> A[api :4000 Express]
  W --> C[core :8080 Go]
  A --> M[(MongoDB)]
  A --> R[(Redis)]
  A -->|events| K{{Kafka}}
  C --> P[(Postgres + RLS)]
  C --> R
  C -->|outbox relay| K
  K --> E[engine :9000 Rust]
  E --> P
  W & A & C & E -->|OTLP| O[OTel Collector]
  O --> PR[(Prometheus)]
  O --> T[(Tempo)]
  O --> L[(Loki)]
  PR & T & L --> G[Grafana]
  W & A & C & E --> S[Sentry]
```

All services expose `/healthz` and `/readyz`.

## Auth
Argon2id password hashes. Short-lived access JWT (<=15 min, EdDSA/RS256) in memory; refresh token in `HttpOnly; Secure; SameSite=Strict` cookie.
```mermaid
sequenceDiagram
  Client->>API: POST /auth/refresh (cookie rt1)
  API->>DB: lookup hash(rt1)
  alt valid, not revoked
    API->>DB: revoke rt1, insert rt2 (same family_id)
    API-->>Client: new access JWT + Set-Cookie rt2
  else revoked / reused
    API->>DB: revoke entire family
    API-->>Client: 401 (re-login)
  end
```
Auth endpoints are rate-limited in Redis; cookie flows are CSRF-protected.

## Idempotency
Mutating requests carry `Idempotency-Key`. Look up `(user, key)` in Redis (24h TTL) then Postgres `idempotency_keys`.
- Miss: store `request_hash`, execute, store response.
- Hit, same hash: replay stored response.
- Hit, different hash: `422`.

Kafka producers use the outbox table; consumers dedupe by event id.

## RLS
User-data tables `ENABLE` + `FORCE ROW LEVEL SECURITY`. App role `app_user` is non-owner, NOBYPASSRLS. Each transaction runs `SET LOCAL app.user_id = '<uuid>'`; policies compare against `current_app_user()`.

## Observability
OpenTelemetry SDKs in every service export traces/metrics/logs via OTLP to the OTel Collector, which fans out to Prometheus (metrics), Tempo (traces), Loki (logs); Grafana visualizes. Sentry receives errors (`SENTRY_DSN`). W3C `traceparent` propagates over HTTP and Kafka headers. No PII/secrets in telemetry. Tracked in #2.

## CI/CD
```mermaid
flowchart LR
  PR[PR] --> CI[ci.yml: lint/typecheck/test per changed area]
  CI --> M[merge to main]
  M --> IMG[images.yml: buildx -> GHCR]
  IMG --> K8S[kustomize overlays -> k8s]
  IMG --> VPS[deploy.yml: ssh -> docker compose pull/up]
```
