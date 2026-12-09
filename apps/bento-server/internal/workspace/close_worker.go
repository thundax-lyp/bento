package workspace

import (
	"context"
	"log"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

// RunCloseOperations advances the durable queue independently of HTTP callers.
func (s Service) RunCloseOperations(ctx context.Context) {
	provider, ok := s.Provider.(environment.StopProvider)
	if ok {
		runOperationWorker(ctx, func(ctx context.Context) error {
			return s.advanceClose(ctx, provider, 20*time.Second)
		})
	}
}

func runOperationWorker(ctx context.Context, advance func(context.Context) error) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		attempt, cancel := context.WithTimeout(ctx, 25*time.Second)
		err := advance(attempt)
		cancel()
		if err != nil && ctx.Err() == nil {
			log.Print("could not persist Workspace lifecycle progress")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// The operation row lock excludes overlapping attempts, including across replicas.
// The Workspace row is only updated after confirming that the binding still matches.
func (s Service) advanceClose(ctx context.Context, provider environment.StopProvider, timeout time.Duration) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var target environment.StopTarget
	var bound bool
	err = tx.QueryRowContext(ctx, `SELECT o.operation_id, o.workspace_id,
 COALESCE(o.member_id, ''), COALESCE(o.allocation_key, ''), COALESCE(o.template, ''),
 COALESCE(o.instance, ''), COALESCE(o.binding_version, ''), COALESCE(o.volume, ''),
 COALESCE((w.member_id, w.allocation_key, w.template, w.instance, w.version, w.volume)
 = (o.member_id, o.allocation_key, o.template, o.instance, o.binding_version, o.volume), false)
 FROM workspace_close_operation o JOIN default_workspace w USING (workspace_id)
 WHERE o.status IN ('accepted', 'pending_confirmation') AND o.next_attempt_at <= now()
   AND w.closing AND NOT w.released
 ORDER BY o.next_attempt_at, o.operation_id LIMIT 1 FOR NO KEY UPDATE OF o SKIP LOCKED`).
		Scan(&target.OperationID, &target.WorkspaceID, &target.MemberID, &target.Key, &target.Template,
			&target.Instance, &target.BindingVersion, &target.Volume, &bound)
	if missing(err) {
		return nil
	}
	if err != nil {
		return err
	}
	status := "pending_confirmation"
	if bound && target.Instance != "" && target.BindingVersion != "" && target.Volume != "" {
		if s.CloseWorkspace != nil {
			s.CloseWorkspace(target.WorkspaceID)
		}
		probe, cancel := context.WithTimeout(ctx, timeout)
		state, err := provider.Stop(probe, target)
		confirmed := state == environment.StopReleased && err == nil && probe.Err() == nil
		cancel()
		if confirmed {
			result, err := tx.ExecContext(ctx, `UPDATE default_workspace
 SET closing = false, released = true WHERE workspace_id = $1 AND closing AND NOT released
 AND (member_id, allocation_key, template, instance, version, volume) = ($2, $3, $4, $5, $6, $7)`,
				target.WorkspaceID, target.MemberID, target.Key, target.Template, target.Instance, target.BindingVersion, target.Volume)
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
	}
	_, err = tx.ExecContext(ctx, `UPDATE workspace_close_operation
 SET status = $2, next_attempt_at = clock_timestamp() + interval '5 seconds' WHERE operation_id = $1`, target.OperationID, status)
	if err != nil {
		return err
	}
	return tx.Commit()
}
