CREATE TABLE IF NOT EXISTS bento_login_sessions (
    session_id text PRIMARY KEY,
    member_id text NOT NULL,
    expires_at timestamptz NOT NULL
);

CREATE TABLE IF NOT EXISTS bento_member_revocations (
    member_id text PRIMARY KEY,
    revoked_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE TABLE IF NOT EXISTS bento_member_admissions (
    issuer text NOT NULL,
    subject text NOT NULL,
    member_id text NOT NULL UNIQUE,
    reason text NOT NULL,
    actor_id text NOT NULL,
    admitted_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (issuer, subject)
);

ALTER TABLE bento_member_admissions
    ADD COLUMN IF NOT EXISTS directory_only boolean NOT NULL DEFAULT false;

CREATE TABLE IF NOT EXISTS bento_login_attempts (
    state_digest text PRIMARY KEY,
    issuer text NOT NULL,
    client_id text NOT NULL,
    redirect_uri text NOT NULL,
    nonce text NOT NULL,
    verifier text NOT NULL,
    expires_at timestamptz NOT NULL
);

CREATE INDEX IF NOT EXISTS bento_login_attempts_expiry ON bento_login_attempts (expires_at);

CREATE TABLE IF NOT EXISTS bento_member_roles (
    member_id text PRIMARY KEY REFERENCES bento_member_admissions (member_id),
    role text NOT NULL CHECK (role IN ('member', 'operator', 'maintainer'))
);

CREATE TABLE IF NOT EXISTS bento_member_role_audit (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    actor text NOT NULL,
    member_id text NOT NULL,
    reason text NOT NULL,
    previous_role text NOT NULL,
    requested_role text NOT NULL,
    result text NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

CREATE OR REPLACE FUNCTION bento_set_member_role(target text, new_role text, change_reason text)
RETURNS text LANGUAGE plpgsql AS $$
DECLARE
    old_role text;
    outcome text;
BEGIN
    IF target IS NULL OR length(target) NOT BETWEEN 1 AND 255 OR
       new_role IS NULL OR new_role NOT IN ('member', 'operator', 'maintainer') OR
       change_reason IS NULL OR length(btrim(change_reason)) NOT BETWEEN 1 AND 1024 THEN
        RAISE EXCEPTION 'member ID, role and reason are required' USING ERRCODE = '22023';
    END IF;
    -- Same lock as the application uses before committing privileged operations.
    PERFORM pg_advisory_xact_lock(hashtextextended(target, 78533291));
    SELECT COALESCE((SELECT role FROM bento_member_roles WHERE member_id = target), 'member')
    INTO old_role;
    IF NOT EXISTS (SELECT 1 FROM bento_member_admissions WHERE member_id = target) THEN
        outcome := 'unknown_member';
    ELSE
        -- Persist even an initial member assignment so legacy bootstrap cannot undo it.
        INSERT INTO bento_member_roles (member_id, role) VALUES (target, new_role)
        ON CONFLICT (member_id) DO UPDATE SET role = EXCLUDED.role;
        outcome := CASE WHEN old_role = new_role THEN 'unchanged' ELSE 'changed' END;
    END IF;
    INSERT INTO bento_member_role_audit (actor, member_id, reason, previous_role, requested_role, result)
    VALUES (session_user, target, btrim(change_reason), old_role, new_role, outcome);
    RETURN outcome;
END;
$$;

REVOKE EXECUTE ON FUNCTION bento_set_member_role(text, text, text) FROM PUBLIC;
