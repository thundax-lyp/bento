package workspace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

type retrievalRunner interface {
	Retrieve(context.Context, environment.RetrievalTarget, io.Writer) (environment.RetrievalResult, error)
	CleanRetrieval(context.Context, environment.RetrievalTarget) (string, error)
}

const maxRetrievalBytes = 16 << 20

type retrievalBuffer struct{ buffer bytes.Buffer }

func (b *retrievalBuffer) Write(data []byte) (int, error) {
	if len(data) > maxRetrievalBytes-b.buffer.Len() {
		return 0, errors.New("retrieval staging limit exceeded")
	}
	return b.buffer.Write(data)
}

type queuedRetrieval struct {
	id, workspace, actor string
}

// RunRetrievalOperations advances durable receipts independently of HTTP requests.
func (s Service) RunRetrievalOperations(ctx context.Context) {
	ticker := time.NewTicker(s.Timeouts.Get(config.RetrievalInterval))
	defer ticker.Stop()
	for {
		cycle, cancel := context.WithTimeout(ctx, s.Timeouts.Get(config.RetrievalCycle))
		_ = s.advanceRetrieval(cycle)
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s Service) advanceRetrieval(ctx context.Context) error {
	// Remove private copies when the authorization window closes. Keep the
	// execution and cleanup evidence for auditing and destruction.
	if _, err := s.DB.ExecContext(ctx, `UPDATE workspace_retrieval_operation r SET staging_bytes = NULL
 WHERE staging_bytes IS NOT NULL AND (
 EXISTS (SELECT 1 FROM workspace_member_exit e WHERE e.operation_id = r.exit_operation_id
  AND e.retain_until <= clock_timestamp())
 OR EXISTS (SELECT 1 FROM workspace_destruction_operation d WHERE d.workspace_id = r.workspace_id))`); err != nil {
		return err
	}
	if s.Retrier == nil || s.VerifyRetained == nil {
		return nil
	}
	var item queuedRetrieval
	err := s.DB.QueryRowContext(ctx, `SELECT operation_id, workspace_id, actor_id
 FROM workspace_retrieval_operation WHERE execution_status IN ('accepted', 'running', 'cleanup_pending')
 AND (retry_after IS NULL OR retry_after <= clock_timestamp())
 ORDER BY accepted_at, operation_id LIMIT 1`).Scan(&item.id, &item.workspace, &item.actor)
	if missing(err) {
		return nil
	}
	if err != nil {
		return err
	}

	// Commit the pending-cleanup marker before handing control to Kubernetes.
	// A process failure or lost DB commit can then be recovered by Job name.
	_, err = s.DB.ExecContext(ctx, `UPDATE workspace_retrieval_operation
 SET execution_status = 'running', cleanup_status = 'pending_confirmation'
 WHERE operation_id = $1 AND execution_status = 'accepted'`, item.id)
	if err != nil {
		return err
	}
	return s.executeRetrieval(ctx, item)
}

func (s Service) executeRetrieval(ctx context.Context, item queuedRetrieval) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var member string
	if err := tx.QueryRowContext(ctx, `SELECT member_id FROM default_workspace
 WHERE workspace_id = $1 FOR UPDATE`, item.workspace).Scan(&member); err != nil {
		return err
	}

	var status, jobUID string
	var target environment.RetrievalTarget
	target.OperationID = item.id
	target.Released.Allocation = environment.Allocation{WorkspaceID: item.workspace}
	err = tx.QueryRowContext(ctx, `SELECT r.execution_status, COALESCE(r.job_uid, ''), r.relative_path,
 e.retain_until, c.operation_id, c.member_id, c.allocation_key, c.template, c.instance, c.binding_version, r.volume
 FROM workspace_retrieval_operation r
 JOIN workspace_member_exit e ON e.operation_id = r.exit_operation_id
 JOIN workspace_close_operation c ON c.operation_id = r.close_operation_id
 WHERE r.operation_id = $1 AND r.execution_status IN ('running', 'cleanup_pending')
 AND (r.retry_after IS NULL OR r.retry_after <= clock_timestamp()) FOR UPDATE OF r`, item.id).
		Scan(&status, &jobUID, &target.RelativePath, &target.RetainUntil, &target.Released.OperationID,
			&target.Released.MemberID, &target.Released.Key, &target.Released.Template,
			&target.Released.Instance, &target.Released.BindingVersion, &target.Released.Volume)
	if missing(err) {
		return nil
	}
	if err != nil {
		return err
	}

	uid, cleanupErr := s.Retrier.CleanRetrieval(ctx, target)
	if uid != "" {
		jobUID = uid
	}
	if cleanupErr != nil {
		return s.finishRetrieval(ctx, tx, item.id, "cleanup_pending", "pending_confirmation", jobUID, nil)
	}
	if status == "cleanup_pending" {
		return s.finishRetrieval(ctx, tx, item.id, "failed", "confirmed", jobUID, nil)
	}
	eligible, err := retrievalStillEligible(ctx, tx, item, target)
	if err != nil {
		return err
	}
	activeErr := auth.CheckActiveMember(ctx, tx, item.actor)
	if activeErr != nil && !errors.Is(activeErr, auth.ErrMemberRevoked) {
		return activeErr
	}
	operator := s.Operators[item.actor]
	if s.SharedRoles {
		role, err := auth.ReadRole(ctx, tx, item.actor)
		if err != nil {
			return err
		}
		operator = role == auth.Operator
	}
	if !eligible || activeErr != nil || !operator {
		return s.finishRetrieval(ctx, tx, item.id, "ineligible", "confirmed", jobUID, nil)
	}

	var staged retrievalBuffer
	result, runErr := s.Retrier.Retrieve(ctx, target, &staged)
	if result.JobUID != "" {
		jobUID = result.JobUID
	}
	switch result.Cleanup {
	case "confirmed", "not_started":
	default:
		return s.finishRetrieval(ctx, tx, item.id, "cleanup_pending", "pending_confirmation", jobUID, nil)
	}
	if runErr != nil || result.Cleanup != "confirmed" {
		cleanup := result.Cleanup
		if cleanup == "not_started" && jobUID != "" {
			// Recovery confirmed cleanup for the previous Job.
			cleanup = "confirmed"
		}
		return s.finishRetrieval(ctx, tx, item.id, "failed", cleanup, jobUID, nil)
	}
	eligible, err = retrievalStillEligible(ctx, tx, item, target)
	if err != nil {
		return err
	}
	if eligible {
		err = s.VerifyRetained(ctx, target.Released)
		if err != nil && !errors.Is(err, environment.ErrRetainedVolumeUnverified) {
			return err
		}
	}
	if !eligible || err != nil {
		return s.finishRetrieval(ctx, tx, item.id, "ineligible", result.Cleanup, jobUID, nil)
	}
	// Other lifecycle paths acquire member locks before Workspace locks.
	// Try once so a pending revocation can proceed without a lock cycle.
	locked, err := auth.TryLockMember(ctx, tx, item.actor)
	if err != nil {
		return err
	}
	if !locked {
		return errors.New("retrieval publication deferred by a member operation")
	}
	if err := auth.CheckActiveMember(ctx, tx, item.actor); err != nil {
		if errors.Is(err, auth.ErrMemberRevoked) {
			return s.finishRetrieval(ctx, tx, item.id, "ineligible", result.Cleanup, jobUID, nil)
		}
		return err
	}
	if err := s.RequireOperator(ctx, tx, item.actor); err != nil {
		if errors.Is(err, auth.ErrRoleForbidden) {
			return s.finishRetrieval(ctx, tx, item.id, "ineligible", result.Cleanup, jobUID, nil)
		}
		return err
	}
	return s.finishRetrieval(ctx, tx, item.id, "extracted", result.Cleanup, jobUID, &staged)
}

func retrievalStillEligible(ctx context.Context, tx *sql.Tx, item queuedRetrieval, target environment.RetrievalTarget) (bool, error) {
	locked, err := workspaceDestructionLocked(ctx, tx, item.workspace)
	if err != nil || locked {
		return false, err
	}
	var eligible bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (
 SELECT 1 FROM workspace_retrieval_operation r
 JOIN default_workspace w USING (workspace_id)
 JOIN workspace_member_exit e ON e.operation_id = r.exit_operation_id
 JOIN workspace_close_operation c ON c.operation_id = r.close_operation_id
 WHERE r.operation_id = $1 AND r.volume = $2 AND c.workspace_id = w.workspace_id
 AND e.workspace_id = w.workspace_id AND e.member_id = w.member_id AND e.close_operation_id = c.operation_id
 AND e.resumed_at IS NULL AND e.retain_until = $3 AND e.retain_until > clock_timestamp()
 AND w.released AND NOT w.closing AND c.status = 'succeeded'
 AND (w.member_id, w.allocation_key, w.template, w.instance, w.version, w.volume)
   = (c.member_id, c.allocation_key, c.template, c.instance, c.binding_version, r.volume)
 AND r.volume = c.volume AND NOT EXISTS (SELECT 1 FROM workspace_reopen_operation p
 WHERE p.workspace_id = w.workspace_id AND p.status = 'pending_confirmation'))`,
		item.id, target.Released.Volume, target.RetainUntil).Scan(&eligible)
	return eligible, err
}

func (s Service) finishRetrieval(ctx context.Context, tx *sql.Tx, id, status, cleanup, job string, staged *retrievalBuffer) error {
	var contents []byte
	var digest, size any
	if staged != nil {
		contents = append([]byte{}, staged.buffer.Bytes()...)
		digest = fmt.Sprintf("%x", sha256.Sum256(contents))
		size = len(contents)
	}
	// Use the database clock at the write boundary as well as after the
	// provider verification. An expired copy must never become available.
	_, err := tx.ExecContext(ctx, `WITH stamp AS (SELECT clock_timestamp() AS at)
 UPDATE workspace_retrieval_operation r SET
 execution_status = CASE WHEN $2 = 'extracted' AND stamp.at >= e.retain_until THEN 'ineligible' ELSE $2 END,
 cleanup_status = $3, job_uid = NULLIF($4, ''),
 finished_at = CASE WHEN $2 <> 'cleanup_pending' THEN stamp.at END,
 retry_after = CASE WHEN $2 = 'cleanup_pending' THEN stamp.at + $8 * interval '1 millisecond' END,
 staging_bytes = CASE WHEN stamp.at < e.retain_until THEN $5::bytea END,
 staging_sha256 = CASE WHEN stamp.at < e.retain_until THEN $6::text END,
 staging_size = CASE WHEN stamp.at < e.retain_until THEN $7::integer END
 FROM workspace_member_exit e, stamp WHERE r.operation_id = $1 AND e.operation_id = r.exit_operation_id`,
		id, status, cleanup, job, contents, digest, size, s.Timeouts.Get(config.RetrievalRetry).Milliseconds())
	if err != nil {
		return err
	}
	return tx.Commit()
}
