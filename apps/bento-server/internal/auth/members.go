package auth

import (
	"context"
	"database/sql"
	"errors"
)

var ErrMemberRevoked = errors.New("member access revoked")

// LockMember serializes member exit with session issuance and allocation admission.
func LockMember(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 78533291))", id)
	return err
}

func RequireActiveMember(ctx context.Context, tx *sql.Tx, id string) error {
	if err := LockMember(ctx, tx, id); err != nil {
		return err
	}
	var revoked bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (
 SELECT 1 FROM bento_member_revocations WHERE member_id = $1)`, id).Scan(&revoked)
	if err == nil && revoked {
		return ErrMemberRevoked
	}
	return err
}

func (a *Auth) KnowsMember(id string) bool {
	for _, member := range a.members {
		if member == id {
			return true
		}
	}
	return false
}
