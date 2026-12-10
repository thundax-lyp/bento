package auth

import (
	"context"
	"database/sql"
	"errors"
)

var ErrMemberRevoked = errors.New("member access revoked")

const memberLockSalt = 78533291

// LockMember serializes member exit with session issuance and allocation admission.
func LockMember(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, $2))", id, memberLockSalt)
	return err
}

// TryLockMember avoids waiting when the caller already holds a Workspace lock.
func TryLockMember(ctx context.Context, tx *sql.Tx, id string) (bool, error) {
	var locked bool
	err := tx.QueryRowContext(ctx, "SELECT pg_try_advisory_xact_lock(hashtextextended($1, $2))", id, memberLockSalt).Scan(&locked)
	return locked, err
}

func RequireActiveMember(ctx context.Context, tx *sql.Tx, id string) error {
	if err := LockMember(ctx, tx, id); err != nil {
		return err
	}
	return CheckActiveMember(ctx, tx, id)
}

// CheckActiveMember reads revocation without holding the member lock across I/O.
// Callers that commit an authorized result must also check under the member lock.
func CheckActiveMember(ctx context.Context, tx *sql.Tx, id string) error {
	var revoked bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (
 SELECT 1 FROM bento_member_revocations WHERE member_id = $1)`, id).Scan(&revoked)
	if err == nil && revoked {
		return ErrMemberRevoked
	}
	return err
}

type memberQuery interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (a *Auth) memberID(ctx context.Context, db memberQuery, identity Identity) (string, error) {
	var member string
	// A persisted binding wins. A file entry cannot sign in as an ID
	// already bound to a different identity in the database.
	err := db.QueryRowContext(ctx, `SELECT COALESCE(
 (SELECT member_id FROM bento_member_admissions WHERE issuer = $1 AND subject = $2),
 CASE WHEN NOT EXISTS (SELECT 1 FROM bento_member_admissions WHERE member_id = $3)
 THEN $3 ELSE '' END)`, identity.Issuer, identity.Subject, a.members[identity]).Scan(&member)
	return member, err
}

func (a *Auth) KnowsMember(ctx context.Context, tx *sql.Tx, id string) (bool, error) {
	for _, member := range a.members {
		if member == id {
			return true, nil
		}
	}
	var known bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (
 SELECT 1 FROM bento_member_admissions WHERE member_id = $1)`, id).Scan(&known)
	return known, err
}
