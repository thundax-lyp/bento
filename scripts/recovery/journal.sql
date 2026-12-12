-- Installed once in the isolated source and excluded from the backup.
BEGIN;
CREATE SCHEMA bento_recovery;
CREATE TABLE bento_recovery.cursor (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  position bigint NOT NULL DEFAULT 0
);
INSERT INTO bento_recovery.cursor DEFAULT VALUES;
CREATE TABLE bento_recovery.event (
  position bigint PRIMARY KEY,
  relation text NOT NULL,
  prior jsonb,
  current jsonb
);
CREATE FUNCTION bento_recovery.record() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE next_position bigint;
BEGIN
  -- This counter and the event commit or roll back with the application write.
  UPDATE bento_recovery.cursor SET position = position + 1 RETURNING position INTO STRICT next_position;
  INSERT INTO bento_recovery.event VALUES (
    next_position, TG_TABLE_NAME, to_jsonb(OLD), to_jsonb(NEW));
  RETURN NULL;
END;
$$;
CREATE FUNCTION bento_recovery.reject_truncate() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  RAISE EXCEPTION 'truncate would invalidate recovery coverage';
END;
$$;
DO $$
DECLARE relation regclass;
BEGIN
  FOREACH relation IN ARRAY ARRAY[
    'bento_member_revocations', 'bento_member_admissions', 'bento_member_roles',
    'workspace_member_exit', 'workspace_destruction_operation'
  ]::regclass[] LOOP
    EXECUTE format('CREATE TRIGGER recovery_record AFTER INSERT OR UPDATE OR DELETE ON %s
      FOR EACH ROW EXECUTE FUNCTION bento_recovery.record()', relation);
    EXECUTE format('CREATE TRIGGER recovery_no_truncate BEFORE TRUNCATE ON %s
      FOR EACH STATEMENT EXECUTE FUNCTION bento_recovery.reject_truncate()', relation);
    EXECUTE format('ALTER TABLE %s ENABLE ALWAYS TRIGGER recovery_record', relation);
    EXECUTE format('ALTER TABLE %s ENABLE ALWAYS TRIGGER recovery_no_truncate', relation);
  END LOOP;
END;
$$;
COMMIT;
