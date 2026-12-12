-- The isolation rehearsal admits new authentication only for explicitly
-- verified members. A restored exit or a privileged role cannot lift the
-- recovery quarantine through an ordinary application operation.
CREATE SCHEMA bento_recovery_gate;
CREATE TABLE bento_recovery_gate.allowed_member (member_id text PRIMARY KEY);
CREATE FUNCTION bento_recovery_gate.require_verified_member() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM bento_recovery_gate.allowed_member WHERE member_id = NEW.member_id) THEN
    RAISE EXCEPTION 'member authentication is quarantined after recovery';
  END IF;
  RETURN NEW;
END;
$$;
CREATE TRIGGER recovery_login_guard BEFORE INSERT OR UPDATE ON bento_login_sessions
  FOR EACH ROW EXECUTE FUNCTION bento_recovery_gate.require_verified_member();
