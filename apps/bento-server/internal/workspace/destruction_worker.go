package workspace

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

func (s Service) RunDestructionOperations(ctx context.Context) {
	if s.Destroyer != nil {
		s.runOperationWorker(ctx, s.advanceDestruction)
	}
}

func (s Service) advanceDestruction(ctx context.Context) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var id string
	var stopped environment.StopTarget
	var pinned []byte
	var eligible bool
	err = tx.QueryRowContext(ctx, `SELECT o.operation_id, o.target, c.operation_id,
 w.workspace_id, d.member_id, d.allocation_key, d.template, d.instance, d.binding_version, d.volume,
 COALESCE(`+destructionWriteReleased+`, false)
 FROM workspace_destruction_operation o JOIN default_workspace w USING (workspace_id)
 JOIN workspace_destruction_confirmation d ON d.confirmation_id = o.confirmation_id AND d.workspace_id = w.workspace_id
 JOIN workspace_member_exit e ON e.workspace_id = w.workspace_id AND e.member_id = w.member_id AND e.resumed_at IS NULL
 JOIN workspace_close_operation c ON c.operation_id = e.close_operation_id AND c.workspace_id = w.workspace_id
 WHERE (o.online_deleted_at IS NULL OR o.storage_receipt IS NULL OR o.capacity_receipt IS NULL) AND o.next_attempt_at <= now()
 ORDER BY o.next_attempt_at, o.operation_id LIMIT 1 FOR NO KEY UPDATE OF o, w SKIP LOCKED`).
		Scan(&id, &pinned, &stopped.OperationID, &stopped.WorkspaceID, &stopped.MemberID,
			&stopped.Key, &stopped.Template, &stopped.Instance, &stopped.BindingVersion, &stopped.Volume, &eligible)
	if missing(err) {
		return nil
	}
	if err != nil {
		return err
	}

	// Read after taking the Workspace lock, so a concurrent admission commit
	// cannot be hidden by the queue selection statement's snapshot.
	drained, err := retrievalsDrained(ctx, tx, stopped.WorkspaceID)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE workspace_destruction_operation
 SET next_attempt_at = clock_timestamp() + $2 * interval '1 millisecond' WHERE operation_id = $1`, id, s.Timeouts.Get(config.OperationRetry).Milliseconds()); err != nil {
		return err
	}
	if !eligible || !drained {
		return tx.Commit()
	}

	attempt, cancel := context.WithTimeout(ctx, s.Timeouts.Get(config.DestructionExecute))
	defer cancel()
	if len(pinned) == 0 {
		binding, err := s.Destroyer.PrepareDestruction(attempt, stopped, id)
		if err != nil {
			return tx.Commit()
		}
		data, err := json.Marshal(binding)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE workspace_destruction_operation
 SET target = $2::jsonb WHERE operation_id = $1`, id, string(data)); err != nil {
			return err
		}
		// Commit the exact original binding before attempting external deletion.
		return tx.Commit()
	}

	var target environment.DestructionTarget
	if err := json.Unmarshal(pinned, &target); err != nil {
		return err
	}
	if target.OperationID != id || target.Released != stopped {
		return tx.Commit()
	}
	result, err := s.Destroyer.Destroy(attempt, target)
	if err != nil || attempt.Err() != nil {
		return tx.Commit()
	}
	var receipt any
	if result.StorageReclamation == environment.DestructionConfirmed {
		data, err := json.Marshal(result.StorageReceipt)
		if err != nil {
			return err
		}
		receipt = string(data)
	}
	var capacity any
	if result.OnlineDeletion == environment.DestructionConfirmed && receipt != nil &&
		result.CapacityRecovery == environment.DestructionConfirmed && result.CapacityRecoveryKey != "" {
		data, err := json.Marshal(struct {
			Key string
			environment.CapacityRecoveryReceipt
			CSI environment.CSIReclamationReceipt
		}{result.CapacityRecoveryKey, result.CapacityReceipt, result.StorageReceipt})
		if err != nil {
			return err
		}
		capacity = string(data)
	}
	_, err = tx.ExecContext(ctx, `UPDATE workspace_destruction_operation
 SET online_deleted_at = CASE WHEN $2 THEN COALESCE(online_deleted_at, clock_timestamp()) ELSE online_deleted_at END,
 storage_receipt = COALESCE(storage_receipt, $3::jsonb),
 capacity_receipt = CASE WHEN storage_receipt IS NULL OR storage_receipt = $3::jsonb
   THEN COALESCE(capacity_receipt, $4::jsonb) ELSE capacity_receipt END
 WHERE operation_id = $1`,
		id, result.OnlineDeletion == environment.DestructionConfirmed, receipt, capacity)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// Call under the Workspace lock shared by retrieval admission and execution.
// A server upgraded from admission-only records has no cleanup evidence.
func retrievalsDrained(ctx context.Context, tx *sql.Tx, workspace string) (bool, error) {
	var exists bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM workspace_retrieval_operation
 WHERE workspace_id = $1)`, workspace).Scan(&exists)
	if err != nil || !exists {
		return !exists, err
	}
	var cleanupSchema bool
	err = tx.QueryRowContext(ctx, `SELECT count(*) = 5 FROM pg_attribute
 WHERE attrelid = 'workspace_retrieval_operation'::regclass AND attnum > 0 AND NOT attisdropped
 AND attname IN ('execution_status', 'cleanup_status', 'finished_at', 'staging_bytes', 'job_uid')`).
		Scan(&cleanupSchema)
	if err != nil || !cleanupSchema {
		return false, err
	}
	var drained bool
	err = tx.QueryRowContext(ctx, `SELECT NOT EXISTS (SELECT 1 FROM workspace_retrieval_operation
 WHERE workspace_id = $1 AND (
 execution_status NOT IN ('extracted', 'failed', 'ineligible') OR execution_status IS NULL
 OR finished_at IS NULL OR staging_bytes IS NOT NULL
 OR (cleanup_status = 'confirmed' OR (cleanup_status = 'not_started' AND execution_status = 'failed'
 AND job_uid IS NULL)) IS NOT TRUE))`, workspace).Scan(&drained)
	return drained, err
}
