-- 0004: closure (with budget consumed), reopen history, recurrence link and severity reason.
-- Additive: one nullable jsonb column on the platform incidents table (existing grants cover it).
ALTER TABLE incidents ADD COLUMN IF NOT EXISTS extra jsonb;
