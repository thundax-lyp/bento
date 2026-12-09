CREATE TABLE IF NOT EXISTS bento_login_sessions (
    session_id text PRIMARY KEY,
    member_id text NOT NULL,
    expires_at timestamptz NOT NULL
);
