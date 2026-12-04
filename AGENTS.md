# AGENTS.md — Mandatory Rules (humans + AI agents)

Every contributor (human, Claude, opencode, any agent) MUST follow these rules. No exceptions.

## 0. Project: CHA-BAGAN OPS AI (hackathon, freeze Sat 2026-12-05 08:00 BST)

Problem: `resources/CHA-BAGAN-OPS-AI-problem-statement.md` (Part II §17-21 overrides Part I; build R1-R17, scenarios A-R). Organizer docs: `resources/pset/`.

**Stack decision (speed of code + speed of system):**
- Platform core + API + worker: **Go** (`services/core`). Domain core = stdlib only (hexagonal, arch test enforced).
- UI: **Next.js** (`apps/web`). Store: **Postgres** (shared: incidents, history, idempotency, outbox). LB: **nginx** → 2 API instances.
- Telemetry: OTel Collector → Prometheus / Loki / Tempo → Grafana (`infra/observability`).
- LLM: any OpenAI-compatible endpoint (Groq/Gemini/Ollama) via stdlib HTTP; rules + fault adapters required.
- Not used in v1: Express API, Mongo, Kafka, Redis (keep unless removed by issue).

**Hard rules for this problem:**
- Use **corrected** (§17 errata) numbers: `fixtures/corrected/`. Never hard-code outcomes or record IDs — judges regenerate with other seeds and rename ids.
- Every config value (SLO, windows, exclusions, ladder, safety) from config files, never constants.
- Every feature ships with **edge-case tests** (empty input, zero traffic, unknown ids, replay, concurrent requests, LLM down/malformed, prompt injection in data).
- Performance: O(n) single-pass aggregation, no N+1 queries, bounded queries/loops, context timeouts on all I/O.
- Security: untrusted telemetry/commit text never treated as instructions; LLM output validated against schema + evidence ids before use.

## 1. Git workflow (STRICT)

1. **Never push to `main`.** Never commit directly on `main`. Never force-push shared branches.
2. **Issue first.** Before any work, open a GitHub issue (`gh issue create`). No issue → no branch → no code.
3. **Branch per issue**, named `<type>/<issue#>-<short-slug>`:
   - `feat/12-auth-login`, `fix/15-token-refresh`, `issue/20-kafka-lag`, `chore/3-ci-cache`, `docs/7-api-readme`, `infra/9-k8s-ingress`
4. **Conventional commits**: `feat(api): add refresh token rotation`. Subject ≤ 72 chars, imperative.
5. **PR → main only.** PR body MUST contain `Closes #<issue>` so merge auto-closes the issue. Fill the PR template.
6. **No AI attribution anywhere**: no `Co-Authored-By`, no "Generated with ...", no AI footers in commits, PRs, issues, or comments.
7. CI must be green before merge. At least one teammate review.
8. Update `TODO.md` in the same PR that changes task status.

## 2. Model / agent policy (token budget)

Goal: **low token burn, high output.**

| Role | Model | Use for |
|---|---|---|
| Supervisor | Claude Opus | Planning, architecture, issue breakdown, review, final decisions. Does NOT write bulk code. |
| Worker | Claude Sonnet (low/medium effort) | Feature implementation, multi-file changes, tests |
| Worker (light) | Claude Haiku (low effort) | Boilerplate, renames, docs, small edits, lookups |
| Worker (free) | opencode + free model (see `opencode.json`) | Bulk/boring code, scaffolding, refactors, first drafts |

Rules:
- Supervisor delegates via `.claude/agents/*` (sonnet-worker, haiku-worker) or `opencode run`.
- Give workers precise specs (files, interfaces, acceptance criteria). Workers do not re-plan.
- Prefer reading specific files/line ranges over whole-repo scans. No speculative exploration.
- Terse output. No restating the task, no long summaries.

## 3. Build / run policy

- **Never build Docker images locally.** Images are built and pushed only by GitHub Actions (`.github/workflows/images.yml`) to GHCR.
- Local verification = lint + typecheck + unit tests only. No `pnpm build`, `next build`, `cargo build --release`, `docker build`.
- Local infra: `docker compose up -d` pulls official images (postgres, mongo, redis, kafka) only.
- Use latest stable versions of all tooling. Check the registry (`npm view <pkg> version`, go.dev, crates.io) before adding deps.

## 4. Security (non-negotiable)

- **Auth**: Argon2id password hashing; short-lived access JWT (≤15 min, asymmetric EdDSA/RS256) + rotating refresh token in `HttpOnly; Secure; SameSite=Strict` cookie; refresh-token reuse detection → revoke family. Rate-limit auth endpoints (Redis). CSRF protection for cookie flows.
- **Idempotency**: every non-GET mutating endpoint accepts `Idempotency-Key` header. Store `(key, user, request_hash) → response` in Redis (24h TTL) + Postgres `idempotency_keys` for durable ops. Same key + different body → `422`. Kafka consumers must be idempotent (dedupe by event id; outbox pattern for producers).
- **RLS**: Postgres tables holding tenant/user data MUST `ENABLE` + `FORCE ROW LEVEL SECURITY`. App sets `SET LOCAL app.user_id = ...` per transaction. App DB role is NOT owner and NOT `BYPASSRLS`.
- Validate all input at the boundary (zod / go-playground validator / serde). Parameterized queries only.
- Secrets only via env / k8s Secrets / GitHub Secrets. Never commit `.env`. `.env.example` holds keys with dummy values.
- **Object storage**: RustFS (S3-compatible). Apps use standard AWS SDK with endpoint override. Private buckets, presigned URLs only, per-service least-privilege keys, never root creds in apps.
- **Edge**: nginx reverse proxy (VPS) / ingress-nginx (k8s). TLS termination, rate limits, security headers live at the edge AND in apps (defense in depth).
- Security headers (helmet / Next headers), strict CORS allowlist, no wildcard origins with credentials.

## 5. Observability (mandatory for every service)

- **OpenTelemetry** is the single instrumentation layer: traces + metrics + logs exported via OTLP to the **OTel Collector** (`OTEL_EXPORTER_OTLP_ENDPOINT`). Never export directly from apps to backends.
- Backends: **Prometheus** (metrics), **Tempo** (traces), **Loki** (logs), **Grafana** (dashboards + alerts). Errors/perf: **Sentry**.
- Every service: `GET /metrics` (Prometheus format, RED metrics: rate, errors, duration), `service.name` = `web|api|core|worker`, `deployment.environment` = `APP_ENV`.
- Propagate W3C `traceparent` across HTTP calls **and Kafka message headers**.
- Logs: structured JSON, include `trace_id` + `span_id`. **No PII, tokens, passwords, or secrets** in logs, spans, metrics labels, or Sentry events (scrub `Authorization`, cookies, `password*`, `*token*`).
- Sentry: DSN via `SENTRY_DSN` env; SDK disabled when empty. Release = git SHA. Sourcemaps uploaded by CI only.
- Metric labels must be low-cardinality (no user ids, raw URLs — use route templates).
- New feature = traces/metrics for its critical path + a dashboard panel or alert if user-facing.

## 6. Repo layout

```
apps/web/            Next.js (App Router, TS, React)          → port 3000
services/api/        Node.js + Express + TS (MERN, MongoDB)   → port 4000
services/core/       Go: CHA-BAGAN platform (hexagonal core, API x2, worker) → 8001/8002 behind nginx :8080
fixtures/            Organizer fixtures (do not edit; regenerate via tools/make_fixtures.py)
testdata/acceptance/ Organizer acceptance cases (A-R)
packages/shared/     Shared TS types + zod schemas
db/postgres/         SQL migrations (RLS policies here)
infra/k8s/           Kustomize base + overlays (staging, prod)
infra/nginx/         nginx edge proxy config (VPS)
.github/             CI, image build, templates
infra/observability/ OTel Collector, Prometheus, Grafana, Loki, Tempo configs
docs/                Architecture + decisions (ADR)
```

## 7. Definition of done

- Issue linked (`Closes #N`), CI green, tests for new logic, `TODO.md` updated, no secrets, no AI attribution, `.env.example` updated for new env vars, telemetry on new critical paths.
