package workspace

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

const Schema = `CREATE TABLE IF NOT EXISTS default_workspace (
 member_id text PRIMARY KEY, workspace_id text UNIQUE NOT NULL,
 operation_id text UNIQUE NOT NULL, allocation_key text UNIQUE NOT NULL,
 template text NOT NULL, volume text, instance text, version text, target text
);
ALTER TABLE default_workspace ADD COLUMN IF NOT EXISTS closing boolean NOT NULL DEFAULT false,
 ADD COLUMN IF NOT EXISTS released boolean NOT NULL DEFAULT false,
 ADD COLUMN IF NOT EXISTS archived boolean NOT NULL DEFAULT false,
 ADD COLUMN IF NOT EXISTS binding_mismatch_at timestamptz,
 ADD COLUMN IF NOT EXISTS mismatch_since timestamptz,
 ADD COLUMN IF NOT EXISTS initial_create_rejected boolean NOT NULL DEFAULT false;
ALTER TABLE default_workspace DROP CONSTRAINT IF EXISTS default_workspace_pkey;
CREATE UNIQUE INDEX IF NOT EXISTS default_workspace_current_member ON default_workspace(member_id) WHERE NOT archived;
CREATE TABLE IF NOT EXISTS workspace_close_operation (
 operation_id text PRIMARY KEY DEFAULT gen_random_uuid()::text,
 workspace_id text NOT NULL REFERENCES default_workspace(workspace_id),
 idempotency_key text NOT NULL, kind text NOT NULL CHECK (kind IN ('stop', 'release')),
 status text NOT NULL DEFAULT 'accepted', created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE (workspace_id, idempotency_key)
);
ALTER TABLE workspace_close_operation
 ADD COLUMN IF NOT EXISTS member_id text, ADD COLUMN IF NOT EXISTS allocation_key text,
 ADD COLUMN IF NOT EXISTS template text, ADD COLUMN IF NOT EXISTS instance text,
 ADD COLUMN IF NOT EXISTS binding_version text, ADD COLUMN IF NOT EXISTS volume text,
 ADD COLUMN IF NOT EXISTS write_release_confirmed_at timestamptz,
 ADD COLUMN IF NOT EXISTS next_attempt_at timestamptz NOT NULL DEFAULT now();
UPDATE workspace_close_operation o
 SET member_id = w.member_id, allocation_key = w.allocation_key, template = w.template,
     instance = w.instance, binding_version = w.version, volume = w.volume
 FROM default_workspace w
 WHERE o.workspace_id = w.workspace_id AND o.member_id IS NULL AND w.closing
 AND o.status IN ('accepted', 'pending_confirmation');
CREATE INDEX IF NOT EXISTS workspace_close_due ON workspace_close_operation(next_attempt_at)
 WHERE status IN ('accepted', 'pending_confirmation');
CREATE TABLE IF NOT EXISTS workspace_initial_open_key (
 workspace_id text NOT NULL REFERENCES default_workspace(workspace_id),
 idempotency_key text NOT NULL, PRIMARY KEY (workspace_id, idempotency_key)
);
CREATE TABLE IF NOT EXISTS workspace_reopen_operation (
 operation_id text PRIMARY KEY DEFAULT gen_random_uuid()::text,
 workspace_id text NOT NULL REFERENCES default_workspace(workspace_id),
 close_operation_id text UNIQUE NOT NULL REFERENCES workspace_close_operation(operation_id),
 idempotency_key text NOT NULL, generation text UNIQUE NOT NULL DEFAULT gen_random_uuid()::text,
 status text NOT NULL DEFAULT 'pending_confirmation', next_attempt_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE (workspace_id, idempotency_key)
);
CREATE INDEX IF NOT EXISTS workspace_reopen_due ON workspace_reopen_operation(next_attempt_at)
 WHERE status = 'pending_confirmation';
CREATE TABLE IF NOT EXISTS workspace_member_exit (
 operation_id text PRIMARY KEY DEFAULT gen_random_uuid()::text,
 member_id text UNIQUE NOT NULL REFERENCES bento_member_revocations(member_id),
 actor_id text NOT NULL, reason text NOT NULL, idempotency_key text NOT NULL,
 workspace_id text REFERENCES default_workspace(workspace_id),
 close_operation_id text REFERENCES workspace_close_operation(operation_id),
 retain_until timestamptz, disconnect_requested_at timestamptz
);
ALTER TABLE workspace_member_exit DROP CONSTRAINT IF EXISTS workspace_member_exit_member_id_fkey,
 DROP CONSTRAINT IF EXISTS workspace_member_exit_member_id_key,
 ADD COLUMN IF NOT EXISTS effective_at timestamptz,
 ADD COLUMN IF NOT EXISTS restored_at timestamptz,
 ADD COLUMN IF NOT EXISTS restored_by text,
 ADD COLUMN IF NOT EXISTS restore_reason text,
 ADD COLUMN IF NOT EXISTS resumed_at timestamptz;
UPDATE workspace_member_exit e SET effective_at = m.revoked_at FROM bento_member_revocations m
 WHERE e.member_id = m.member_id AND e.effective_at IS NULL;
ALTER TABLE workspace_member_exit ALTER COLUMN effective_at SET DEFAULT clock_timestamp(),
 ALTER COLUMN effective_at SET NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS workspace_member_exit_replay ON workspace_member_exit(member_id, idempotency_key);
CREATE UNIQUE INDEX IF NOT EXISTS workspace_member_exit_current ON workspace_member_exit(member_id) WHERE restored_at IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS workspace_member_exit_current_workspace
 ON workspace_member_exit(workspace_id) WHERE resumed_at IS NULL;
WITH queued AS (
 INSERT INTO workspace_close_operation (workspace_id, idempotency_key, kind, member_id, allocation_key, template)
 SELECT w.workspace_id, 'exit:' || e.operation_id, 'stop', w.member_id, w.allocation_key, w.template
 FROM workspace_member_exit e JOIN default_workspace w USING (workspace_id)
 WHERE e.resumed_at IS NULL AND e.close_operation_id IS NULL AND w.closing AND NOT w.released AND w.instance IS NULL
 ON CONFLICT (workspace_id, idempotency_key) DO NOTHING RETURNING workspace_id, operation_id
)
UPDATE workspace_member_exit e SET close_operation_id = q.operation_id
 FROM queued q WHERE e.workspace_id = q.workspace_id AND e.close_operation_id IS NULL;
CREATE TABLE IF NOT EXISTS workspace_destruction_request (
 request_id text PRIMARY KEY DEFAULT gen_random_uuid()::text,
 workspace_id text NOT NULL REFERENCES default_workspace(workspace_id),
 applicant_id text NOT NULL, reason text NOT NULL, idempotency_key text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE (workspace_id, applicant_id, idempotency_key)
);` + destructionConfirmationSchema + retrievalSchema + retrievalClaimSchema + retrievalHandoffSchema + destructionSchema + allocationAdmissionSchema + confirmationCaseSchema

type Service struct {
	Timeouts       config.Timing
	DB             *sql.DB
	Destroyer      environment.DestructionProvider
	Provider       environment.Provider
	Template       string
	CloseWorkspace func(string)
	CloseMember    func(string)
	ExitSession    func(*http.Request) (auth.Session, bool)
	KnownMember    func(context.Context, *sql.Tx, string) (bool, error)
	SharedRoles    bool
	TwoOperators   bool
	Operators      map[string]bool
	Retention      time.Duration
	Retrier        retrievalRunner
	ObserveStorage func(context.Context, string, string, bool, time.Time)
	VerifyRetained func(context.Context, environment.StopTarget) error
}

type record struct {
	environment.Allocation
	operationID, closeKind, closeOperationID string
	reopenOperationID                        string
	reopened                                 bool
	initialCreateRejected                    bool
	closing, released, destructionLocked     bool
	volume, instance, version, target        sql.NullString
	bindingMismatchAt                        *time.Time
}

func (s Service) load(ctx context.Context, member string) (r record, err error) {
	r.MemberID = member
	err = s.DB.QueryRowContext(ctx, `SELECT w.workspace_id, w.operation_id, w.allocation_key,
 w.template, w.volume, w.instance, w.version, w.target, w.closing, w.released, w.initial_create_rejected, w.binding_mismatch_at,
 EXISTS (SELECT 1 FROM workspace_destruction_operation d WHERE d.workspace_id = w.workspace_id),
 COALESCE(latest.kind, ''), COALESCE(latest.operation_id, ''),
 COALESCE((SELECT r.operation_id FROM workspace_reopen_operation r
 WHERE r.workspace_id = w.workspace_id AND r.status = 'pending_confirmation'), ''),
 EXISTS (SELECT 1 FROM workspace_reopen_operation r WHERE r.workspace_id=w.workspace_id AND r.status='succeeded')
 FROM default_workspace w
 LEFT JOIN LATERAL (
   SELECT c.kind, c.operation_id FROM workspace_close_operation c WHERE c.workspace_id = w.workspace_id
   AND ((w.closing AND c.status IN ('accepted', 'pending_confirmation')) OR (w.released AND c.status = 'succeeded'))
   ORDER BY c.created_at DESC LIMIT 1
 ) latest ON true
 WHERE member_id = $1 AND NOT archived`, member).
		Scan(&r.WorkspaceID, &r.operationID, &r.Key, &r.Template, &r.volume, &r.instance, &r.version, &r.target, &r.closing, &r.released, &r.initialCreateRejected, &r.bindingMismatchAt, &r.destructionLocked, &r.closeKind, &r.closeOperationID, &r.reopenOperationID, &r.reopened)
	return
}

// Serialize initial provisioning with revocation and close acceptance.
func (s Service) ensureInitial(ctx context.Context, a environment.Allocation) environment.PreparationFailure {
	ctx, cancel := context.WithTimeout(ctx, s.Timeouts.Get(config.InitialProvision))
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return ""
	}
	defer tx.Rollback()
	if auth.RequireActiveMember(ctx, tx, a.MemberID) != nil {
		return ""
	}
	var eligible bool
	err = tx.QueryRowContext(ctx, `SELECT true FROM default_workspace
 WHERE member_id = $1 AND workspace_id = $2 AND allocation_key = $3 AND template = $4
 AND instance IS NULL AND NOT closing AND NOT released AND NOT archived AND binding_mismatch_at IS NULL
 AND NOT EXISTS (SELECT 1 FROM workspace_destruction_operation d WHERE d.workspace_id = default_workspace.workspace_id)
 FOR UPDATE`, a.MemberID, a.WorkspaceID, a.Key, a.Template).Scan(&eligible)
	if err != nil {
		return ""
	}
	stage := environment.PreparationStage(s.Provider.Ensure(ctx, a))
	if _, err := tx.ExecContext(ctx, `UPDATE default_workspace SET initial_create_rejected = $2 WHERE workspace_id = $1`,
		a.WorkspaceID, stage == environment.BackendRejected); err != nil || tx.Commit() != nil {
		return ""
	}
	return stage
}

// Keep the beginning of an incident separate from the latest observation
// used by concurrent binding checks. A healthy interval restarts the timer.
const markMismatch = `mismatch_since = CASE WHEN binding_mismatch_at IS NULL THEN statement_timestamp()
 ELSE COALESCE(mismatch_since, binding_mismatch_at) END, binding_mismatch_at = clock_timestamp()`

// A mismatch belongs to the exact persisted binding that was inspected.
func (r record) mismatches(o environment.Observation, err error) bool {
	return errors.Is(err, environment.ErrBindingMismatch) ||
		(o.Allocation != (environment.Allocation{}) && o.Allocation != r.Allocation) ||
		(o.Volume != "" && o.MountedVolume != "" && o.Volume != o.MountedVolume) ||
		(r.instance.Valid && ((o.Instance != "" && o.Instance != r.instance.String) ||
			(o.Version != "" && o.Version != r.version.String) ||
			(o.Volume != "" && o.Volume != r.volume.String) ||
			(o.Target != "" && o.Target != r.target.String)))
}

func (s Service) inspect(ctx context.Context, r record) (environment.Binding, bool, environment.PreparationFailure, bool, bool) {
	empty := environment.Binding{}
	pending := r.bindingMismatchAt != nil
	if r.closing || r.released || r.destructionLocked {
		return empty, false, "", false, pending
	}
	at := time.Now()
	o, err := s.Provider.Inspect(ctx, r.Allocation)

	if k, ok := s.Provider.(environment.Kubernetes); ok && err == nil && r.instance.Valid && (o.Target != r.target.String || (k.ReplacementNamespace != "" && o.Instance != r.instance.String)) && o.Confirms(r.Allocation) && o.Version == r.version.String && o.Volume == r.volume.String {
		if (o.Instance == r.instance.String || k.ConfirmReplacement(ctx, o, r.instance.String)) && s.refreshRoute(ctx, k, r, o) {
			return o.Binding, true, "", false, false
		}
		if o.Instance == r.instance.String {
			return empty, false, "", false, true
		}
	}
	if r.mismatches(o, err) {
		result, err := s.DB.ExecContext(ctx, `UPDATE default_workspace
 SET `+markMismatch+`
 WHERE workspace_id = $1 AND operation_id = $2 AND NOT archived AND NOT closing AND NOT released
 AND (volume, instance, version, target) IS NOT DISTINCT FROM ($3::text, $4::text, $5::text, $6::text)`,
			r.WorkspaceID, r.operationID, r.volume, r.instance, r.version, r.target)
		if err == nil && s.CloseWorkspace != nil {
			if count, err := result.RowsAffected(); err == nil && count == 1 {
				s.CloseWorkspace(r.WorkspaceID)
			}
		}
		return empty, false, "", false, true
	}
	if s.ObserveStorage != nil && ((err == nil && o.Confirms(r.Allocation)) || (r.instance.Valid && errors.Is(err, environment.ErrStorageUnavailable)) || environment.PreparationStage(err) == environment.VolumeMountFailed) {
		s.ObserveStorage(ctx, r.WorkspaceID, r.version.String, err != nil, at)
	}
	if err != nil || !o.Confirms(r.Allocation) {
		if !r.instance.Valid && !pending {
			stage := environment.PreparationStage(err)
			if stage == "" && r.initialCreateRejected {
				stage = environment.BackendRejected
			}
			return empty, false, stage, stage == "" && o.ConfirmsWriteBinding(r.Allocation), false
		}
		return empty, false, "", r.instance.Valid && errors.Is(err, environment.ErrBackendUnavailable), pending
	}
	if !r.instance.Valid || pending {
		_, err = s.DB.ExecContext(ctx, `UPDATE default_workspace
 SET volume=$1, instance=$2, version=$3, target=$4, binding_mismatch_at=NULL, mismatch_since=NULL
 WHERE workspace_id=$5 AND operation_id=$6 AND NOT closing AND NOT released AND NOT archived
 AND (instance IS NULL OR (volume, instance, version, target) = ($1, $2, $3, $4))
 AND binding_mismatch_at IS NOT DISTINCT FROM $7::timestamptz`,
			o.Volume, o.Instance, o.Version, o.Target, r.WorkspaceID, r.operationID, r.bindingMismatchAt)
		if err != nil {
			return empty, false, "", false, pending
		}
	}
	// Inspect can overlap close, reopen, or another observation.
	r, err = s.load(ctx, r.MemberID)
	pending = r.bindingMismatchAt != nil
	if err != nil || pending || r.closing || r.released || r.destructionLocked || r.Allocation != o.Allocation ||
		r.volume.String != o.Volume || r.instance.String != o.Instance || r.version.String != o.Version || r.target.String != o.Target {
		return empty, false, "", false, pending
	}
	return o.Binding, true, "", false, false
}

// Ready is called with a member already authenticated by the caller.
func (s Service) Ready(ctx context.Context, member, workspaceID string) (environment.Binding, bool) {
	binding, ready, _ := s.BindingStatus(ctx, member, workspaceID)
	return binding, ready
}

// BindingStatus distinguishes a temporary provider failure for an established
// binding from an absent Workspace or a binding that cannot be authorized.
func (s Service) BindingStatus(ctx context.Context, member, workspaceID string) (environment.Binding, bool, bool) {
	r, err := s.load(ctx, member)
	if err != nil || r.WorkspaceID != workspaceID {
		return environment.Binding{}, false, false
	}
	binding, ready, _, checkingRuntime, pending := s.inspect(ctx, r)
	return binding, ready, r.instance.Valid && checkingRuntime && !pending
}

func missing(err error) bool { return errors.Is(err, sql.ErrNoRows) }

// Serialize route changes with revocation and lifecycle operations. A stale
// reader cannot overwrite another replica's route or newer mismatch evidence.
func (s Service) refreshRoute(ctx context.Context, k environment.Kubernetes, r record, o environment.Observation) bool {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false
	}
	defer tx.Rollback()
	if auth.RequireActiveMember(ctx, tx, r.MemberID) != nil {
		return false
	}
	var eligible bool
	err = tx.QueryRowContext(ctx, `SELECT true FROM default_workspace w
 WHERE workspace_id=$1 AND operation_id=$2 AND member_id=$3 AND allocation_key=$4 AND template=$5
 AND (volume,instance,version,target)=($6,$7,$8,$9)
 AND binding_mismatch_at IS NOT DISTINCT FROM $10::timestamptz
 AND NOT closing AND NOT released AND NOT archived
 AND NOT EXISTS (SELECT 1 FROM workspace_destruction_operation d WHERE d.workspace_id=w.workspace_id)
 FOR UPDATE`, r.WorkspaceID, r.operationID, r.MemberID, r.Key, r.Template, r.volume, r.instance, r.version, r.target, r.bindingMismatchAt).Scan(&eligible)
	if err != nil {
		return false
	}
	current, err := k.ConfirmRoute(ctx, r.Allocation)
	if err != nil || current != o {
		if r.mismatches(current, err) {
			if _, err = tx.ExecContext(ctx, `UPDATE default_workspace SET `+markMismatch+` WHERE workspace_id=$1`, r.WorkspaceID); err == nil && tx.Commit() == nil && s.CloseWorkspace != nil {
				s.CloseWorkspace(r.WorkspaceID)
			}
		}
		return false
	}
	if o.Instance != r.instance.String {
		if !k.ConfirmReplacement(ctx, current, r.instance.String) {
			return false
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM gateway_grant WHERE workspace_id=$1`, r.WorkspaceID); err != nil {
			return false
		}
	}
	result, err := tx.ExecContext(ctx, `UPDATE default_workspace SET target=$2, instance=$3,binding_mismatch_at=NULL, mismatch_since=NULL WHERE workspace_id=$1`, r.WorkspaceID, o.Target, o.Instance)
	if err != nil {
		return false
	}
	n, err := result.RowsAffected()
	if err != nil || n != 1 || tx.Commit() != nil {
		return false
	}
	if s.CloseWorkspace != nil {
		s.CloseWorkspace(r.WorkspaceID)
	}
	return true
}
