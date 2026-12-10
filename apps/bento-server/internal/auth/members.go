package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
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

// bindDirectory reserves each configured ID before the server accepts traffic.
// An ID can keep its existing explicit admission, but cannot change owners.
func bindDirectory(ctx context.Context, db *sql.DB, members map[Identity]string) error {
	if len(members) == 0 {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	identities := slices.SortedFunc(maps.Keys(members), func(a, b Identity) int {
		return strings.Compare(members[a], members[b])
	})
	for _, identity := range identities {
		id := members[identity]
		if _, err := tx.ExecContext(ctx, `INSERT INTO bento_member_admissions
   (issuer, subject, member_id, reason, actor_id, directory_only)
   VALUES ($1, $2, $3, 'preapproved member directory', '', true)
   ON CONFLICT DO NOTHING`, identity.Issuer, identity.Subject, id); err != nil {
			return err
		}
		var stored string
		err := tx.QueryRowContext(ctx, `SELECT member_id FROM bento_member_admissions
   WHERE issuer = $1 AND subject = $2`, identity.Issuer, identity.Subject).Scan(&stored)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && stored != id) {
			return fmt.Errorf("preapproved member ID %q conflicts with an existing identity binding", id)
		}
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

type memberQuery interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// lookupMemberBinding returns the durable owner independently of current login eligibility.
func lookupMemberBinding(ctx context.Context, db memberQuery, identity Identity) (member string, directoryOnly bool, err error) {
	err = db.QueryRowContext(ctx, `SELECT member_id, directory_only
 FROM bento_member_admissions WHERE issuer = $1 AND subject = $2`,
		identity.Issuer, identity.Subject).Scan(&member, &directoryOnly)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return member, directoryOnly, err
}

func (a *Auth) KnowsMember(ctx context.Context, tx *sql.Tx, id string) (bool, error) {
	for _, member := range a.members {
		if member == id {
			return true, nil
		}
	}
	var known bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (
 SELECT 1 FROM bento_member_admissions WHERE member_id = $1 AND NOT directory_only)`, id).Scan(&known)
	return known, err
}
