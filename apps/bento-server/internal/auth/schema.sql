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
