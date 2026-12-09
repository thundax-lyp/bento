package workspace

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

var errReopenConflict = errors.New("workspace has no matching release or already has a write reservation")

func (s Service) reserveReopen(ctx context.Context, member, key string) (operation, error) {
	var op operation
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return op, err
	}
	defer tx.Rollback()

	var id string
	var released, closing bool
	if err := tx.QueryRowContext(ctx, `SELECT workspace_id, released, closing FROM default_workspace
 WHERE member_id = $1 FOR UPDATE`, member).Scan(&id, &released, &closing); err != nil {
		return op, err
	}
	op.Kind = "open"
	err = tx.QueryRowContext(ctx, `SELECT operation_id, status FROM workspace_reopen_operation
 WHERE workspace_id = $1 AND idempotency_key = $2`, id, key).Scan(&op.ID, &op.Status)
	if !missing(err) {
		return op, err
	}
	if !released || closing {
		return op, sql.ErrNoRows
	}

	// Exactly one reservation can consume a successfully released binding.
	err = tx.QueryRowContext(ctx, `INSERT INTO workspace_reopen_operation (workspace_id, close_operation_id, idempotency_key)
 SELECT w.workspace_id, c.operation_id, $2 FROM default_workspace w
 JOIN workspace_close_operation c USING (workspace_id)
 WHERE w.workspace_id = $1 AND c.status = 'succeeded'
 AND (w.member_id, w.allocation_key, w.template, w.instance, w.version, w.volume)
   = (c.member_id, c.allocation_key, c.template, c.instance, c.binding_version, c.volume)
 ORDER BY c.created_at DESC LIMIT 1
 ON CONFLICT (close_operation_id) DO NOTHING RETURNING operation_id, status`, id, key).Scan(&op.ID, &op.Status)
	if missing(err) {
		return op, errReopenConflict
	}
	if err != nil {
		return op, err
	}
	return op, tx.Commit()
}

func (s Service) RunReopenOperations(ctx context.Context) {
	provider, ok := s.Provider.(environment.ReopenProvider)
	if ok {
		runOperationWorker(ctx, func(ctx context.Context) error {
			return s.advanceReopen(ctx, provider, 20*time.Second)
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
 AND w.released AND NOT w.closing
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
 SET status = $2, next_attempt_at = clock_timestamp() + interval '5 seconds' WHERE operation_id = $1`, target.OperationID, status)
	if err != nil {
		return err
	}
	return tx.Commit()
}
