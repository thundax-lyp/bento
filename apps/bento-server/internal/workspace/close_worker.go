package workspace

import (
	"context"
	"database/sql"
	"log"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

// RunCloseOperations advances the durable queue independently of HTTP callers.
func (s Service) RunCloseOperations(ctx context.Context) {
	provider, ok := s.Provider.(environment.StopProvider)
	if ok {
		s.runOperationWorker(ctx, func(ctx context.Context) error {
			return s.advanceClose(ctx, provider, s.Timeouts.Get(config.Close))
		})
	}
}

func (s Service) runOperationWorker(ctx context.Context, advance func(context.Context) error) {
	ticker := time.NewTicker(s.Timeouts.Get(config.OperationInterval))
	defer ticker.Stop()
	for ctx.Err() == nil {
		attempt, cancel := context.WithTimeout(ctx, s.Timeouts.Get(config.OperationCycle))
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
	var bound, unbound, noRoute bool
	var mismatchAt, exitAt *time.Time
	err = tx.QueryRowContext(ctx, `SELECT o.operation_id, o.workspace_id,
 COALESCE(o.member_id, ''), COALESCE(o.allocation_key, ''), COALESCE(o.template, ''),
 COALESCE(o.instance, ''), COALESCE(o.binding_version, ''), COALESCE(o.volume, ''),
 COALESCE((w.member_id, w.allocation_key, w.template, w.instance, w.version, w.volume)
 = (o.member_id, o.allocation_key, o.template, o.instance, o.binding_version, o.volume), false),
 (w.instance IS NULL AND o.instance IS NULL), w.binding_mismatch_at,
 (SELECT min(e.effective_at) FROM workspace_member_exit e
  WHERE e.close_operation_id = o.operation_id AND e.workspace_id = w.workspace_id),
 COALESCE(w.target, '') = ''
 FROM workspace_close_operation o JOIN default_workspace w USING (workspace_id)
 WHERE o.status IN ('accepted', 'pending_confirmation') AND o.next_attempt_at <= now()
   AND w.closing AND NOT w.released
 ORDER BY o.next_attempt_at, o.operation_id LIMIT 1 FOR NO KEY UPDATE OF o SKIP LOCKED`).
		Scan(&target.OperationID, &target.WorkspaceID, &target.MemberID, &target.Key, &target.Template,
			&target.Instance, &target.BindingVersion, &target.Volume, &bound, &unbound, &mismatchAt, &exitAt, &noRoute)
	if missing(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if unbound && exitAt != nil {
		probe, cancel := context.WithTimeout(ctx, timeout/2)
		observed, err := bindExitingAllocation(probe, tx, target, s.Provider)
		cancel()
		if err != nil {
			return err
		}
		if observed {
			return tx.Commit()
		}
	}
	status := "pending_confirmation"
	if bound && mismatchAt != nil {
		// An already accepted close (including member exit) may proceed only
		// after the Provider confirms the same potential writer again.
		probe, cancel := context.WithTimeout(ctx, timeout/2)
		o, err := inspectCloseBinding(probe, s.Provider, target.Allocation)
		cancel()
		if err == nil && o.Instance == target.Instance && o.Version == target.BindingVersion && o.Volume == target.Volume {
			result, err := tx.ExecContext(ctx, `UPDATE default_workspace SET binding_mismatch_at = NULL, mismatch_since = NULL
 WHERE workspace_id = $1 AND closing AND NOT released AND binding_mismatch_at = $2
 AND (member_id, allocation_key, template, instance, version, volume) = ($3, $4, $5, $6, $7, $8)`,
				target.WorkspaceID, mismatchAt, target.MemberID, target.Key, target.Template,
				target.Instance, target.BindingVersion, target.Volume)
			if err != nil {
				return err
			}
			rows, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if rows == 1 {
				// A later attempt can verify a stop checkpoint even if suspension
				// succeeds but its operation progress fails to commit.
				return tx.Commit()
			}
		}
		bound = false
	}
	if bound && target.Instance != "" && target.BindingVersion != "" && target.Volume != "" {
		if s.CloseWorkspace != nil {
			s.CloseWorkspace(target.WorkspaceID)
		}
		probe, cancel := context.WithTimeout(ctx, timeout)
		// InspectStopBinding records a late writer without publishing a route.
		// Reuse the durable exit time across retries and replica changes.
		if exitAt != nil && noRoute {
			probe = environment.WithExitMountDeadline(probe, exitAt.Add(s.Timeouts.Get(config.ExitMountWait)))
		}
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
 SET status = $2,
 write_release_confirmed_at = CASE WHEN $2 = 'succeeded' THEN clock_timestamp() END,
 next_attempt_at = clock_timestamp() + $3 * interval '1 millisecond' WHERE operation_id = $1`, target.OperationID, status, s.Timeouts.Get(config.OperationRetry).Milliseconds())
	if err != nil {
		return err
	}
	return tx.Commit()
}

func inspectCloseBinding(ctx context.Context, provider environment.Provider, allocation environment.Allocation) (environment.Observation, error) {
	inspect, confirms := provider.Inspect, environment.Observation.Confirms
	if stopInspector, ok := provider.(environment.StopBindingInspector); ok {
		inspect = stopInspector.InspectStopBinding
		confirms = environment.Observation.ConfirmsWriteBinding
	}
	o, err := inspect(ctx, allocation)
	if err == nil && !confirms(o, allocation) {
		err = environment.ErrBindingMismatch
	}
	return o, err
}

// Observe a late initial allocation without publishing it for access or creating another writer.
func bindExitingAllocation(ctx context.Context, tx *sql.Tx, target environment.StopTarget, provider environment.Provider) (bool, error) {
	o, err := inspectCloseBinding(ctx, provider, target.Allocation)
	if err != nil {
		return false, nil
	}
	result, err := tx.ExecContext(ctx, `UPDATE default_workspace SET volume = $1, instance = $2, version = $3, target = $4, binding_mismatch_at = NULL, mismatch_since = NULL
 WHERE workspace_id = $5 AND (member_id, allocation_key, template) = ($6, $7, $8)
 AND instance IS NULL AND closing AND NOT released`, o.Volume, o.Instance, o.Version, o.Target,
		target.WorkspaceID, target.MemberID, target.Key, target.Template)
	if err != nil {
		return false, err
	}
	rows, err := result.RowsAffected()
	if err != nil || rows != 1 {
		return false, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE workspace_close_operation SET volume = $2, instance = $3, binding_version = $4
 WHERE operation_id = $1`, target.OperationID, o.Volume, o.Instance, o.Version)
	return err == nil, err
}
