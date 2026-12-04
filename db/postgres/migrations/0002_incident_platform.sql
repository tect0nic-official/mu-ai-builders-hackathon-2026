-- 0002_incident_platform: CHA-BAGAN incident platform tables (shared by api-1, api-2, worker).
-- RLS note: these are platform/ops tables, not per-user data (no tenant/user column exists),
-- so no RLS policy applies. Access is limited by role grants only; app_user is non-owner.

-- Human-readable ids: INC-001, PLAN-001, ACT-001 via next_id('INC').
CREATE TABLE id_counters (
  prefix text PRIMARY KEY,
  n      bigint NOT NULL DEFAULT 0
);
CREATE OR REPLACE FUNCTION next_id(p_prefix text) RETURNS text
LANGUAGE plpgsql AS $$
DECLARE v bigint;
BEGIN
  INSERT INTO id_counters AS c (prefix, n) VALUES (p_prefix, 1)
  ON CONFLICT (prefix) DO UPDATE SET n = c.n + 1
  RETURNING c.n INTO v;
  RETURN p_prefix || '-' || lpad(v::text, 3, '0');
END $$;

CREATE TABLE incidents (
  id                       text PRIMARY KEY,
  scenario                 text,
  service                  text NOT NULL,
  status                   text NOT NULL,
  processing_state         text NOT NULL DEFAULT 'pending',
  severity                 text,
  autonomy                 text,
  summary                  text,
  indicator                jsonb,
  attribution              jsonb,
  blast_radius             jsonb,
  verification             jsonb,
  budget_consumed_fraction numeric,
  version                  int NOT NULL DEFAULT 1, -- optimistic locking: UPDATE ... WHERE version = $n
  created_at               timestamptz NOT NULL DEFAULT now(),
  updated_at               timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX incidents_status_idx ON incidents (status, updated_at DESC);

CREATE TABLE plans (
  id          text PRIMARY KEY,
  incident_id text NOT NULL REFERENCES incidents(id) ON DELETE CASCADE,
  status      text NOT NULL,
  created_by  text NOT NULL,
  actions     jsonb NOT NULL DEFAULT '[]',
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX plans_incident_idx ON plans (incident_id);

-- Append-only audit/history: app_user may INSERT and SELECT only.
CREATE TABLE history_events (
  id          bigserial PRIMARY KEY,
  entity_id   text NOT NULL,
  incident_id text,
  type        text NOT NULL,
  actor       text NOT NULL,
  instance_id text,
  payload     jsonb NOT NULL DEFAULT '{}',
  at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX history_events_entity_at_idx ON history_events (entity_id, at);
CREATE INDEX history_events_incident_idx ON history_events (incident_id, at);

CREATE TABLE action_executions (
  idempotency_key text NOT NULL,
  incident_id     text NOT NULL REFERENCES incidents(id) ON DELETE CASCADE,
  action_id       text NOT NULL,
  request_hash    text NOT NULL,
  status          text NOT NULL,
  response        jsonb,
  created_at      timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (incident_id, idempotency_key)
);

-- Extend 0001 outbox for retries/leasing by the worker.
ALTER TABLE outbox
  ADD COLUMN attempts     int NOT NULL DEFAULT 0,
  ADD COLUMN locked_until timestamptz,
  ADD COLUMN last_error   text;
CREATE INDEX outbox_pending_idx ON outbox (created_at) WHERE published_at IS NULL;

CREATE TABLE control (
  singleton        boolean PRIMARY KEY DEFAULT true CHECK (singleton),
  kill_switch      boolean NOT NULL DEFAULT false,
  default_autonomy text NOT NULL DEFAULT 'propose',
  updated_by       text NOT NULL DEFAULT 'system',
  updated_at       timestamptz NOT NULL DEFAULT now()
);
INSERT INTO control (singleton) VALUES (true);

-- Worker leader election: holder renews expires_at; others take over when expired.
CREATE TABLE leases (
  name       text PRIMARY KEY,
  holder     text NOT NULL,
  expires_at timestamptz NOT NULL
);

-- Operator corrections feed R14 learning.
CREATE TABLE corrections (
  id          bigserial PRIMARY KEY,
  incident_id text NOT NULL REFERENCES incidents(id) ON DELETE CASCADE,
  field       text NOT NULL,
  "from"      jsonb,
  "to"        jsonb,
  actor       text NOT NULL,
  reason      text,
  at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX corrections_incident_idx ON corrections (incident_id, at);

GRANT SELECT, INSERT, UPDATE, DELETE ON incidents, plans, action_executions, control, leases, id_counters TO app_user;
GRANT SELECT, INSERT ON history_events, corrections TO app_user;
REVOKE UPDATE, DELETE, TRUNCATE ON history_events FROM app_user;
GRANT USAGE, SELECT ON SEQUENCE history_events_id_seq, corrections_id_seq TO app_user;
GRANT EXECUTE ON FUNCTION next_id(text) TO app_user;
