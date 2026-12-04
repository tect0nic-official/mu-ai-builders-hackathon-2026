-- 0003_request_idempotency: durable (scope, key) -> response store for every mutating API call.
-- 0001 idempotency_keys is per-user (FK to users) and unusable for the demo identity.
-- Platform table, no tenant column: no RLS; access limited by role grants (app_user, non-owner).
CREATE TABLE request_idempotency (
  scope           text NOT NULL,
  key             text NOT NULL,
  request_hash    text NOT NULL,
  response_status int,
  response_body   jsonb,
  created_at      timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (scope, key)
);
GRANT SELECT, INSERT, UPDATE, DELETE ON request_idempotency TO app_user;
