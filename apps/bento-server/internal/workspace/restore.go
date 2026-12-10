package workspace

import (
	"context"
	"database/sql"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
)

// RestoreMember grants login eligibility under the identity service's member lock.
// The original Workspace remains governed by its own release and destruction records.
func (s Service) RestoreMember(ctx context.Context, tx *sql.Tx, actor auth.Session, member, exitID, reason string) error {
	var priorActor, priorReason sql.NullString
	var revoked bool
	err := tx.QueryRowContext(ctx, `SELECT restored_by, restore_reason,
 EXISTS (SELECT 1 FROM bento_member_revocations WHERE member_id = $1)
 FROM workspace_member_exit WHERE operation_id = $2 AND member_id = $1`, member, exitID).
		Scan(&priorActor, &priorReason, &revoked)
	if missing(err) {
		return auth.ErrRestoreConflict
	}
	if err != nil {
		return err
	}
	if priorActor.Valid && !revoked && priorActor.String == actor.MemberID && priorReason.String == reason {
		return nil
	}
	if priorActor.Valid || !revoked {
		return auth.ErrRestoreConflict
	}
	if _, err := tx.ExecContext(ctx, `UPDATE workspace_member_exit
 SET restored_at = clock_timestamp(), restored_by = $2, restore_reason = $3
 WHERE operation_id = $1`, exitID, actor.MemberID, reason); err != nil {
		return err
	}
	// Cancel any surviving requests on this replica while session issuance
	// and exit replay are still serialized by the member lock.
	if s.CloseMember != nil {
		s.CloseMember(member)
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM bento_member_revocations WHERE member_id = $1", member)
	return err
}
