-- 0009_live_scenarios: latest live-ingested scenario document (raw posted telemetry), shared by every API and worker pod.
CREATE TABLE IF NOT EXISTS live_scenarios (
  id         text PRIMARY KEY,
  doc        jsonb NOT NULL,
  updated_at timestamptz NOT NULL DEFAULT now()
);
GRANT SELECT, INSERT, UPDATE ON live_scenarios TO app_user;
