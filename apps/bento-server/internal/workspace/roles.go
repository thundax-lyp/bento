package workspace

import (
	"context"
	"database/sql"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
)

func (s Service) isOperator(ctx context.Context, member string) bool {
	if !s.SharedRoles {
		return s.Operators[member]
	}
	role, err := auth.ReadRole(ctx, s.DB, member)
	return err == nil && role == auth.Operator
}

// RequireOperator rechecks the grant in transactions after acquiring the member lock.
func (s Service) RequireOperator(ctx context.Context, tx *sql.Tx, member string) error {
	if !s.SharedRoles {
		return nil
	}
	role, err := auth.ReadRole(ctx, tx, member)
	if err != nil {
		return err
	}
	if role != auth.Operator {
		return auth.ErrRoleForbidden
	}
	return nil
}
