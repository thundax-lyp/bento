package auth

import (
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"errors"
	"net/http"

	"github.com/lib/pq"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
)

//go:embed schema.sql
var Schema string

func sessionID(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}

func cookieSessionID(r *http.Request) string {
	if cookie, err := r.Cookie(sessionCookie); err == nil && cookie.Value != "" {
		return sessionID(cookie.Value)
	}
	return ""
}

func (a *Auth) FromRequest(r *http.Request) (Session, bool) {
	session, err := a.ReadSession(r)
	return session, err == nil
}

// ReadSession distinguishes a missing session from an unavailable session store.
func (a *Auth) ReadSession(r *http.Request) (Session, error) {
	return a.readSession(r.Context(), cookieSessionID(r))
}

const activeSessions = `FROM bento_login_sessions WHERE expires_at > now()
 AND NOT EXISTS (SELECT 1 FROM bento_member_revocations
 WHERE member_id = bento_login_sessions.member_id)`

func (a *Auth) LookupSession(ctx context.Context, id string) (Session, bool) {
	session, err := a.readSession(ctx, id)
	return session, err == nil
}

func (a *Auth) readSession(ctx context.Context, id string) (Session, error) {
	if id == "" {
		return Session{}, sql.ErrNoRows
	}
	ctx, cancel := context.WithTimeout(ctx, a.Timeouts.Get(config.AuthQuery))
	defer cancel()
	var member string
	err := a.db.QueryRowContext(ctx, "SELECT member_id "+activeSessions+" AND session_id = $1", id).Scan(&member)
	if err != nil {
		return Session{}, err
	}
	return Session{member, id}, nil
}

// ActiveSessions reads one snapshot of the sessions currently used by a Gateway.
func ActiveSessions(ctx context.Context, db *sql.DB, ids []string) (map[string]string, error) {
	rows, err := db.QueryContext(ctx, "SELECT session_id, member_id "+activeSessions+" AND session_id = ANY($1)", pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	active := make(map[string]string, len(ids))
	for rows.Next() {
		var id, member string
		if err := rows.Scan(&id, &member); err != nil {
			return nil, err
		}
		active[id] = member
	}
	return active, rows.Err()
}

// replaceSession revokes the browser's previous session and optionally issues
// a new one in the same transaction. An empty next session is logout.
func (a *Auth) replaceSession(ctx context.Context, previous string, next Session) error {
	ctx, cancel := context.WithTimeout(ctx, a.Timeouts.Get(config.AuthQuery))
	defer cancel()
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if next.SessionID != "" {
		if err := RequireActiveMember(ctx, tx, next.MemberID); err != nil {
			return err
		}
	}
	var member string
	if previous != "" {
		err = tx.QueryRowContext(ctx, `DELETE FROM bento_login_sessions
			WHERE session_id = $1 RETURNING member_id`, previous).Scan(&member)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	if next.SessionID != "" {
		_, err = tx.ExecContext(ctx, `INSERT INTO bento_login_sessions (session_id, member_id, expires_at)
			VALUES ($1, $2, now() + $3 * interval '1 second')`, next.SessionID, next.MemberID, int64(a.Timeouts.Get(config.PortalSession).Seconds()))
		if err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if member != "" && a.onRevoked != nil {
		a.onRevoked(Session{member, previous})
	}
	return nil
}
