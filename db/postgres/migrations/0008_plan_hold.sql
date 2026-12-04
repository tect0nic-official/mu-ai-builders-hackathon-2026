-- 0008_plan_hold: persist Plan.Hold (a plan proposed during VERIFYING); it was silently dropped.
ALTER TABLE plans ADD COLUMN IF NOT EXISTS hold boolean NOT NULL DEFAULT false;
