-- lpad() truncates strings longer than the target length: lpad('1000',3,'0') = '100', which
-- produced duplicate ids (INC-100) at the 1000th incident. Pad to at least 3 digits, never truncate.
CREATE OR REPLACE FUNCTION next_id(p_prefix text) RETURNS text
LANGUAGE plpgsql AS $$
DECLARE v bigint;
BEGIN
  INSERT INTO id_counters AS c (prefix, n) VALUES (p_prefix, 1)
  ON CONFLICT (prefix) DO UPDATE SET n = c.n + 1
  RETURNING c.n INTO v;
  RETURN p_prefix || '-' || CASE WHEN v < 1000 THEN lpad(v::text, 3, '0') ELSE v::text END;
END $$;

GRANT EXECUTE ON FUNCTION next_id(text) TO app_user;
