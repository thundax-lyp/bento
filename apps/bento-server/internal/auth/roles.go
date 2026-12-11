package auth

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"
)

type Role string

const (
	Member     Role = "member"
	Operator   Role = "operator"
	Maintainer Role = "maintainer"
)

var ErrRoleForbidden = errors.New("member role does not permit operation")

// ReadRole works with both the shared database and transactions holding LockMember.
func ReadRole(ctx context.Context, q memberQuery, member string) (Role, error) {
	var role Role
	err := q.QueryRowContext(ctx, `SELECT COALESCE(
 (SELECT role FROM bento_member_roles WHERE member_id = $1), 'member')`, member).Scan(&role)
	return role, err
}

// SeedOperators imports each preapproved legacy operator once. An explicit
// member assignment survives restarts and deployments with the old config.
func SeedOperators(ctx context.Context, db *sql.DB, operators map[string]bool) error {
	if len(operators) == 0 {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, member := range slices.Sorted(maps.Keys(operators)) {
		if !operators[member] {
			continue
		}
		if err := LockMember(ctx, tx, member); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `WITH seeded AS (
 INSERT INTO bento_member_roles (member_id, role) VALUES ($1, 'operator')
 ON CONFLICT DO NOTHING RETURNING member_id
)
 INSERT INTO bento_member_role_audit (actor, member_id, reason, previous_role, requested_role, result)
 SELECT session_user, member_id, 'BENTO_OPERATOR_MEMBER_IDS migration', 'member', 'operator', 'changed'
 FROM seeded`, member)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

type RoleReader func(context.Context, string) (Role, error)

func (read RoleReader) Operator(ctx context.Context, member string) bool {
	if read == nil {
		return false
	}
	role, err := read(ctx, member)
	return err == nil && role == Operator
}
