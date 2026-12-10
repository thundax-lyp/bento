package auth

import (
	"context"
	"time"
)

func (a *Auth) saveLoginAttempt(ctx context.Context, state, nonce, verifier string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_, err := a.db.ExecContext(ctx, `
		WITH expired AS (
			DELETE FROM bento_login_attempts WHERE expires_at <= statement_timestamp()
		)
		INSERT INTO bento_login_attempts (state_digest, issuer, client_id, redirect_uri, nonce, verifier, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, statement_timestamp() + $7 * interval '1 second')`,
		sessionID(state), a.issuer, a.oauth.ClientID, a.oauth.RedirectURL, nonce, verifier, int64(loginTTL.Seconds()))
	return err
}

// Delete and return in one statement so overlapping callbacks on different
// replicas cannot both get the PKCE verifier or exchange the code.
func (a *Auth) consumeLoginAttempt(ctx context.Context, state string) (nonce, verifier string, err error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	err = a.db.QueryRowContext(ctx, `
		DELETE FROM bento_login_attempts
		WHERE state_digest = $1 AND issuer = $2 AND client_id = $3 AND redirect_uri = $4
			AND expires_at > clock_timestamp()
		RETURNING nonce, verifier`,
		sessionID(state), a.issuer, a.oauth.ClientID, a.oauth.RedirectURL).Scan(&nonce, &verifier)
	return nonce, verifier, err
}
