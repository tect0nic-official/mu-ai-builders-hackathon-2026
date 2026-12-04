-- 0004_agent_trajectory: append-only record of every bounded agent loop step (R15/R16, #51).
-- Args are stored as a hash only; results are short summaries. Platform table, no tenant column.
CREATE TABLE agent_trajectory (
  id             bigserial PRIMARY KEY,
  incident_id    text NOT NULL,
  loop_id        text NOT NULL,
  seq            int  NOT NULL,
  tool           text NOT NULL,
  args_hash      text NOT NULL DEFAULT '',
  result_summary text NOT NULL DEFAULT '',
  tokens         int  NOT NULL DEFAULT 0,
  latency_ms     bigint NOT NULL DEFAULT 0,
  guard          text NOT NULL DEFAULT '',
  status         text NOT NULL,
  at             timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX agent_trajectory_incident_idx ON agent_trajectory (incident_id, id);
CREATE INDEX agent_trajectory_count_idx ON agent_trajectory (tool, status, at);
GRANT SELECT, INSERT ON agent_trajectory TO app_user;
GRANT USAGE, SELECT ON SEQUENCE agent_trajectory_id_seq TO app_user;
