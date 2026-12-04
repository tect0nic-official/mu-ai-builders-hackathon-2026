# @mu/mobile — CHA-BAGAN OPS AI operator console

React Native (Expo) app for on-call incident response. Dark theme, phone-first, built for 2 a.m. use.

## Stack

- Expo SDK 58 / React Native 0.88 / React 19.3
- TypeScript
- Zustand (settings + navigation)
- Axios (API client)
- AsyncStorage (persisted settings)
- lucide-react-native icons
- react-native-safe-area-context / react-native-screens / expo-status-bar

## Run with Expo Go

From the repository root:

```bash
pnpm install
pnpm --filter @mu/mobile start
```

Then scan the QR code with Expo Go (Android) or the Camera app (iOS). To target an emulator directly:

```bash
pnpm --filter @mu/mobile android
pnpm --filter @mu/mobile ios
```

No native build, EAS build, or Gradle/Xcode step is needed. Expo Go loads the JavaScript bundle.

## Set the API URL

Open the **Settings** tab in the app.

| Target | API base URL |
|---|---|
| Android emulator | `http://10.0.2.2:8080` (default) |
| iOS simulator | `http://localhost:8080` |
| Physical phone (Expo Go) | `http://<your-machine-LAN-IP>:8080` |

Keep the phone and the machine on the same network. `10.0.2.2` and `localhost` only work on
emulators/simulators. The URL must point at nginx (`:8080`), not directly at api-1/api-2.

Settings also hold:

- **Actor name** — sent as `X-Actor`.
- **Role** — `viewer` / `operator` / `approver` / `admin`, sent as `X-Role`.

Settings are stored on the device with AsyncStorage. Use **Test /readyz** to verify connectivity
before saving. Changing roles is intentional in this demo build: approval and kill-switch checks are
enforced by the API, not the client.

## Screens

### Dashboard
- `/readyz` dependency badges (postgres, llm, collector) and the serving instance id.
- `DEGRADED` banner when a dependency is down or the API is unreachable. Last successful data is kept.
- Kill switch, admin only. Requires a reason; engaging drops all incidents to L0.
- Scenario buttons A–Q. A–H are Part I, I–Q are Part II (72h SLO evaluation).
- Incident list with status, severity, service, autonomy, burn rate and budget.
- Polling every 3 seconds, plus pull-to-refresh.

### Incident detail
- Status and lifecycle stepper, including off-path `NEEDS_REVIEW` / `ESCALATED`.
- Indicator: raw vs user-visible error rate, exclusions table, burn-rate ladder.
- Attribution: object/field/old→new/commit/author, confidence, evidence labels, ruled-out
  candidates, narrative and prompt-injection flags in red. Confirm/decline/correct actions.
- Plans and actions: build plan, approve/reject/edit/escalate, execute.
- Verification with separate `cause_removed` and `symptom_resolved` checks, closure and human takeover.
- Blast radius and, for Part II incidents, compact `slo_eval` alerts, SLIs and data-quality gaps.
- History timeline with actor and API instance id.

### Links
Hosts are derived from the configured API base URL:

- Grafana `:3000`
- Loki via Grafana Explore
- Tempo `:3200`
- Prometheus `:9090`
- API through nginx (the configured base URL)
- api-1 `/metrics` `:8001`
- api-2 `/metrics` `:8002`
- worker `/metrics` `:8003`
- GitHub repository

Links open with `Linking.openURL` in the system browser.

## Idempotency and error handling

Every mutation sends an `Idempotency-Key` header. The key is generated on the first tap and reused
if the same operation is retried after a failure. A successful call resets the key, so the next tap
is a new operation.

409 responses are shown distinctly with the server's remedy text:

| Code | Meaning |
|---|---|
| `APPROVAL_MISSING` | An approver must approve the plan/action first. |
| `INVALID_TRANSITION` | The lifecycle state does not allow this step. |
| `RECENT_HUMAN_CHANGE` | Automation refused to overwrite a recent human change. |
| `VERIFICATION_MISSING` | Record cause removal and symptom resolution before closure. |

Other codes (`FORBIDDEN`, `VALIDATION_FAILED`, `NOT_FOUND`, `DEPENDENCY_UNAVAILABLE`,
`IDEMPOTENCY_MISMATCH`) also render with their remedy.

## Scripts

```bash
pnpm --filter @mu/mobile start       # Expo dev server
pnpm --filter @mu/mobile android     # open on Android emulator
pnpm --filter @mu/mobile ios         # open on iOS simulator
pnpm --filter @mu/mobile web         # Expo web
pnpm --filter @mu/mobile typecheck   # tsc --noEmit
pnpm --filter @mu/mobile lint        # eslint
```

## Project layout

```
App.tsx
index.ts
app.json
src/
  api/          axios client, polling and idempotent mutation hooks
  components/   UI primitives, stepper, indicator, attribution, plans, lifecycle
  navigation/   header, tabs, screen switching
  screens/      dashboard, incident detail, links, settings
  store/        zustand settings + navigation store
  theme/        dark palette, spacing, typography
  types/        shared API contract types
  utils/        config, formatting, links, idempotency keys
```

The client follows `docs/API_CONTRACT.md`. It never hard-codes incident ids or outcomes; judges can
regenerate fixtures and rename ids.

## Android APK (CI)

Every merge to `main` that touches `apps/mobile/**` builds a release APK in GitHub Actions
(`.github/workflows/android-release.yml`: expo prebuild → gradle assembleRelease, arm64) and publishes it as a
**GitHub Release** tagged `mobile-v<version>-<sha>`. Download the `.apk` from the Releases page and install it
(allow "unknown sources"). The default API is the production VPS (`vars.PUBLIC_API_URL`, else `http://160.25.5.64:8080`);
change it in Settings. The APK is signed with the Expo debug key — fine for direct install, not for the Play Store.
Cleartext HTTP is allowed (`expo-build-properties`) because the demo API has no TLS.
