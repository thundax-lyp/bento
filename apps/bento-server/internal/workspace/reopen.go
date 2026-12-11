package workspace

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

var errReopenConflict = errors.New("workspace has no matching release or already has a write reservation")

const replaceDestroyedWorkspace = `EXISTS (
 SELECT 1 FROM workspace_destruction_operation d JOIN workspace_member_exit e USING (workspace_id)
 WHERE d.workspace_id = w.workspace_id AND d.online_deleted_at IS NOT NULL
 AND e.resumed_at IS NULL AND e.restored_at IS NOT NULL)`

func (s Service) acceptOpen(ctx context.Context, member, key string, sessions ...string) (operation, error) {
	op := operation{Kind: "open", Status: "pending_confirmation"}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return op, err
	}
	defer tx.Rollback()
	if err := auth.RequireActiveMember(ctx, tx, member); err != nil {
		return op, err
	}

	if len(sessions) != 0 {
		var active bool
		err := tx.QueryRowContext(ctx, `SELECT true FROM bento_login_sessions
 WHERE session_id = $1 AND member_id = $2 AND expires_at > clock_timestamp() FOR SHARE`, sessions[0], member).Scan(&active)
		if missing(err) {
			return op, auth.ErrMemberRevoked
		}
		if err != nil {
			return op, err
		}
	}

	// Preserve the original owner and every foreign-keyed operation on the retired row.
	if _, err := tx.ExecContext(ctx, `UPDATE default_workspace w SET archived = true
 WHERE member_id = $1 AND NOT archived AND `+replaceDestroyedWorkspace, member); err != nil {
		return op, err
	}
	a := environment.Allocation{MemberID: member, Template: s.Template}
	_, err = tx.ExecContext(ctx, `INSERT INTO default_workspace
 (member_id, workspace_id, operation_id, allocation_key, template)
 VALUES ($1, gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), $2)
 ON CONFLICT (member_id) WHERE NOT archived DO NOTHING`, member, s.Template)
	if err != nil {
		return op, err
	}
	var initialID string
	var released, closing, initialReady, bindingPending bool
	if err := tx.QueryRowContext(ctx, `SELECT workspace_id, allocation_key, template, operation_id,
 released, closing, instance IS NOT NULL, binding_mismatch_at IS NOT NULL FROM default_workspace WHERE member_id = $1 AND NOT archived FOR UPDATE`, member).
		Scan(&a.WorkspaceID, &a.Key, &a.Template, &initialID, &released, &closing, &initialReady, &bindingPending); err != nil {
		return op, err
	}
	destructionLocked, err := workspaceDestructionLocked(ctx, tx, a.WorkspaceID)
	if err != nil {
		return op, err
	}
	if destructionLocked {
		return op, errReopenConflict
	}
	var exitID sql.NullString
	var retained bool
	err = tx.QueryRowContext(ctx, `SELECT e.operation_id, COALESCE(e.restored_at IS NOT NULL
 AND e.retain_until > clock_timestamp() AND w.released AND NOT w.closing
 AND c.status = 'succeeded' AND c.workspace_id = w.workspace_id
 AND (w.member_id, w.allocation_key, w.template, w.instance, w.version, w.volume)
   = (c.member_id, c.allocation_key, c.template, c.instance, c.binding_version, c.volume), false)
 FROM workspace_member_exit e JOIN default_workspace w USING (workspace_id)
 LEFT JOIN workspace_close_operation c ON c.operation_id = e.close_operation_id
 WHERE e.workspace_id = $1 AND e.resumed_at IS NULL`, a.WorkspaceID).Scan(&exitID, &retained)
	if err != nil && !missing(err) {
		return op, err
	}
	if exitID.Valid {
		if !retained {
			return op, errReopenConflict
		}
		// A successful reservation ends the old retrieval window. The update rolls
		// back with the reservation if a Job still lacks cleanup evidence.
		if _, err := tx.ExecContext(ctx, `UPDATE workspace_retrieval_operation SET staging_bytes = NULL
 WHERE workspace_id = $1 AND staging_bytes IS NOT NULL`, a.WorkspaceID); err != nil {
			return op, err
		}
		drained, err := retrievalsDrained(ctx, tx, a.WorkspaceID)
		if err != nil {
			return op, err
		}
		if !drained {
			return op, errReopenConflict
		}
	}
	err = tx.QueryRowContext(ctx, `SELECT operation_id, status FROM workspace_reopen_operation
 WHERE workspace_id = $1 AND idempotency_key = $2`, a.WorkspaceID, key).Scan(&op.ID, &op.Status)
	if !missing(err) {
		return op, err
	}
	var initialReplay, keyUsedForClose bool
	err = tx.QueryRowContext(ctx, `SELECT
 EXISTS (SELECT 1 FROM workspace_initial_open_key WHERE workspace_id = $1 AND idempotency_key = $2),
 EXISTS (SELECT 1 FROM workspace_close_operation WHERE workspace_id = $1 AND idempotency_key = $2)`, a.WorkspaceID, key).
		Scan(&initialReplay, &keyUsedForClose)
	if err != nil {
		return op, err
	}
	initial := operation{ID: initialID, Kind: "open", Status: "pending_confirmation"}
	if initialReady && !bindingPending {
		initial.Status = "succeeded"
	}
	switch {
	case initialReplay:
		op = initial
	case closing || keyUsedForClose:
		return op, errReopenConflict
	case released:
		// Exactly one reservation can consume a successfully released binding.
		err = tx.QueryRowContext(ctx, `INSERT INTO workspace_reopen_operation (workspace_id, close_operation_id, idempotency_key)
 SELECT w.workspace_id, c.operation_id, $2 FROM default_workspace w
 JOIN workspace_close_operation c USING (workspace_id)
 WHERE w.workspace_id = $1 AND c.status = 'succeeded'
 AND ($3::text IS NULL OR c.operation_id = (SELECT close_operation_id FROM workspace_member_exit WHERE operation_id = $3))
 AND (w.member_id, w.allocation_key, w.template, w.instance, w.version, w.volume)
   = (c.member_id, c.allocation_key, c.template, c.instance, c.binding_version, c.volume)
 ORDER BY c.created_at DESC LIMIT 1
 ON CONFLICT (close_operation_id) DO NOTHING RETURNING operation_id, status`, a.WorkspaceID, key, exitID).Scan(&op.ID, &op.Status)
		if missing(err) {
			return op, errReopenConflict
		}
	default:
		op = initial
		_, err = tx.ExecContext(ctx, `INSERT INTO workspace_initial_open_key (workspace_id, idempotency_key)
 VALUES ($1, $2)`, a.WorkspaceID, key)
	}
	if err != nil {
		return op, err
	}
	if exitID.Valid && !initialReplay {
		if _, err := tx.ExecContext(ctx, `UPDATE workspace_member_exit SET resumed_at = clock_timestamp()
 WHERE operation_id = $1`, exitID); err != nil {
			return op, err
		}
	}
	if err := tx.Commit(); err != nil {
		return op, err
	}
	if op.ID == initialID && !initialReady && !closing && !released {
		// Operation polling can confirm or retry the same allocation after loss of the reply.
		s.ensureInitial(ctx, a)
	}
	return op, nil
}

func (s Service) RunReopenOperations(ctx context.Context) {
	provider, ok := s.Provider.(environment.ReopenProvider)
	if ok {
		s.runOperationWorker(ctx, func(ctx context.Context) error {
			return s.advanceReopen(ctx, provider, s.Timeouts.Get(config.Reopen))
		})
	}
}

func (s Service) advanceReopen(ctx context.Context, provider environment.ReopenProvider, timeout time.Duration) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var target environment.ReopenTarget
	previous := &target.Released
	err = tx.QueryRowContext(ctx, `SELECT r.operation_id, r.generation, c.operation_id, c.workspace_id,
 c.member_id, c.allocation_key, c.template, c.instance, c.binding_version, c.volume
 FROM workspace_reopen_operation r JOIN workspace_close_operation c ON c.operation_id = r.close_operation_id
 JOIN default_workspace w ON w.workspace_id = r.workspace_id
 WHERE r.status = 'pending_confirmation' AND r.next_attempt_at <= now() AND c.status = 'succeeded'
 AND w.released AND NOT w.closing AND NOT w.archived
 AND NOT EXISTS (SELECT 1 FROM workspace_destruction_operation d WHERE d.workspace_id = w.workspace_id)
 AND NOT EXISTS (SELECT 1 FROM bento_member_revocations WHERE member_id = w.member_id)
 AND (w.member_id, w.allocation_key, w.template, w.instance, w.version, w.volume)
   = (c.member_id, c.allocation_key, c.template, c.instance, c.binding_version, c.volume)
 ORDER BY r.next_attempt_at, r.operation_id LIMIT 1 FOR UPDATE OF r SKIP LOCKED`).
		Scan(&target.OperationID, &target.Generation, &previous.OperationID, &previous.WorkspaceID,
			&previous.MemberID, &previous.Key, &previous.Template, &previous.Instance, &previous.BindingVersion, &previous.Volume)
	if missing(err) {
		return nil
	}
	if err != nil {
		return err
	}
	attempt, cancel := context.WithTimeout(ctx, timeout)
	observed, err := provider.Reopen(attempt, target)
	confirmed := err == nil && attempt.Err() == nil && observed.Confirms(previous.Allocation) &&
		observed.Volume == previous.Volume && observed.Instance != previous.Instance &&
		observed.Version != previous.BindingVersion && observed.LaunchToken != ""
	cancel()

	status := "pending_confirmation"
	if confirmed {
		result, err := tx.ExecContext(ctx, `UPDATE default_workspace w
 SET released = false, instance = $3, version = $4, target = $5
 FROM workspace_close_operation c WHERE w.workspace_id = $1 AND c.operation_id = $2
 AND c.workspace_id = w.workspace_id AND c.status = 'succeeded' AND w.released AND NOT w.closing
 AND (w.member_id, w.allocation_key, w.template, w.instance, w.version, w.volume) = ($6, $7, $8, $9, $10, $11)
 AND (c.member_id, c.allocation_key, c.template, c.instance, c.binding_version, c.volume) = ($6, $7, $8, $9, $10, $11)`,
			previous.WorkspaceID, previous.OperationID, observed.Instance, observed.Version, observed.Target,
			previous.MemberID, previous.Key, previous.Template, previous.Instance, previous.BindingVersion, previous.Volume)
		if err != nil {
			return err
		}
		rows, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if rows == 1 {
			status = "succeeded"
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE workspace_reopen_operation
 SET status = $2, next_attempt_at = clock_timestamp() + $3 * interval '1 millisecond' WHERE operation_id = $1`, target.OperationID, status, s.Timeouts.Get(config.OperationRetry).Milliseconds())
	if err != nil {
		return err
	}
	return tx.Commit()
}
