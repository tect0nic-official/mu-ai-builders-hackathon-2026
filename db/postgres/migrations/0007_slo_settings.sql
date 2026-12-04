-- 0007_slo_settings: append-only versions of the live SLO objective/window/ladder (#84).
-- The highest version is active; no row means "use config/slo.yaml". Platform table, no tenant column.
CREATE TABLE slo_settings (
  version     int PRIMARY KEY,
  objective   double precision NOT NULL CHECK (objective > 0 AND objective < 1),
  window_days int NOT NULL CHECK (window_days > 0),
  ladder      jsonb NOT NULL,
  updated_by  text NOT NULL,
  updated_at  timestamptz NOT NULL DEFAULT now()
);
GRANT SELECT, INSERT ON slo_settings TO app_user;
