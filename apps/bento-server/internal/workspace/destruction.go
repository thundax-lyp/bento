package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

const destructionPath = "/api/v1/ops/workspaces/{workspaceId}/destroy"

const destructionSchema = `
CREATE TABLE IF NOT EXISTS workspace_destruction_operation (
 operation_id text PRIMARY KEY DEFAULT gen_random_uuid()::text,
 workspace_id text NOT NULL UNIQUE REFERENCES default_workspace(workspace_id),
 confirmation_id text NOT NULL UNIQUE REFERENCES workspace_destruction_confirmation(confirmation_id),
 actor_id text NOT NULL, idempotency_key text NOT NULL, reason text NOT NULL,
 accepted_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
ALTER TABLE workspace_destruction_operation
 ADD COLUMN IF NOT EXISTS target jsonb,
 ADD COLUMN IF NOT EXISTS next_attempt_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 ADD COLUMN IF NOT EXISTS online_deleted_at timestamptz,
 ADD COLUMN IF NOT EXISTS storage_receipt jsonb,
 ADD COLUMN IF NOT EXISTS capacity_receipt jsonb;
CREATE UNIQUE INDEX IF NOT EXISTS workspace_destruction_capacity_credit
 ON workspace_destruction_operation ((capacity_receipt->>'Key')) WHERE capacity_receipt IS NOT NULL;
CREATE INDEX IF NOT EXISTS workspace_destruction_capacity_due ON workspace_destruction_operation(next_attempt_at)
 WHERE online_deleted_at IS NULL OR storage_receipt IS NULL OR capacity_receipt IS NULL;
CREATE TABLE IF NOT EXISTS workspace_destruction_backup (
 operation_id text PRIMARY KEY REFERENCES workspace_destruction_operation(operation_id),
 retain_until timestamptz, next_due timestamptz, disposed_at timestamptz,
 CHECK ((retain_until IS NOT NULL AND next_due IS NOT NULL AND next_due <= retain_until AND disposed_at IS NULL)
     OR (retain_until IS NULL AND next_due IS NULL AND disposed_at IS NOT NULL))
);`

const destructionWriteReleased = `w.released AND NOT w.closing AND w.binding_mismatch_at IS NULL AND c.status = 'succeeded'
 AND (w.member_id, w.allocation_key, w.template, w.instance, w.version, w.volume)
 = (d.member_id, d.allocation_key, d.template, d.instance, d.binding_version, d.volume)
 AND (c.member_id, c.allocation_key, c.template, c.instance, c.binding_version, c.volume)
 = (d.member_id, d.allocation_key, d.template, d.instance, d.binding_version, d.volume)`

var errDestructionConflict = errors.New("workspace or confirmation is ineligible for destruction")

type destructionInput struct {
	ConfirmationID string `json:"confirmationId"`
	Reason         string `json:"reason"`
}

type destructionResult struct {
	operation
	PendingChecks          []string   `json:"pendingChecks,omitempty"`
	WorkspaceState         string     `json:"workspaceState"`
	OnlineDeletion         string     `json:"onlineDeletion"`
	StorageReclamation     string     `json:"storageReclamation"`
	CapacityRecovery       string     `json:"capacityRecovery"`
	CapacityRecoveryBasis  string     `json:"capacityRecoveryBasis,omitempty"`
	CapacityRecoveredBytes *int64     `json:"capacityRecoveredBytes,omitempty"`
	CapacityRecoveredAt    *time.Time `json:"capacityRecoveredAt,omitempty"`
	BackupState            string     `json:"backupState"`
	BackupRetainUntil      *time.Time `json:"backupRetainUntil,omitempty"`
	BackupDisposedAt       *time.Time `json:"backupDisposedAt,omitempty"`
}

func lockedDestruction() destructionResult {
	return destructionResult{
		operation:      operation{Kind: "destroy", Status: "accepted"},
		WorkspaceState: "destruction_locked", OnlineDeletion: "pending_confirmation",
		StorageReclamation: "pending_confirmation", CapacityRecovery: "pending_confirmation", BackupState: "pending_confirmation",
	}
}

func (s Service) getDestruction(ctx context.Context, id string) (destructionResult, error) {
	return readDestruction(ctx, s.DB, id)
}

func readDestruction(ctx context.Context, db operationReader, id string) (destructionResult, error) {
	result := lockedDestruction()
	var deleted, reclaimed, released bool
	var capacityBasis sql.NullString
	var capacityBytes sql.NullInt64
	var capacityObservedAt, backupRetainUntil, backupDisposedAt sql.NullTime
	err := db.QueryRowContext(ctx, `SELECT o.operation_id, o.online_deleted_at IS NOT NULL, o.storage_receipt IS NOT NULL,
 o.capacity_receipt->>'Basis', COALESCE(o.capacity_receipt->>'PhysicalBytes',o.capacity_receipt->>'LogicalBytes')::bigint,
 (o.capacity_receipt->>'ObservedAt')::timestamptz,
 COALESCE(`+destructionWriteReleased+`, false),
 CASE WHEN b.next_due > statement_timestamp() THEN b.retain_until END, b.disposed_at
 FROM workspace_destruction_operation o JOIN default_workspace w USING (workspace_id)
 JOIN workspace_destruction_confirmation d ON d.confirmation_id = o.confirmation_id
 LEFT JOIN workspace_destruction_backup b ON b.operation_id = o.operation_id
 LEFT JOIN workspace_member_exit e ON e.workspace_id = w.workspace_id AND e.member_id = w.member_id AND e.resumed_at IS NULL
 LEFT JOIN workspace_close_operation c ON c.operation_id = e.close_operation_id AND c.workspace_id = w.workspace_id
 WHERE o.operation_id = $1`, id).
		Scan(&result.ID, &deleted, &reclaimed, &capacityBasis, &capacityBytes, &capacityObservedAt, &released, &backupRetainUntil, &backupDisposedAt)
	if deleted {
		result.Status, result.WorkspaceState, result.OnlineDeletion = "succeeded", "destroyed", "confirmed"
		switch {
		case backupDisposedAt.Valid:
			result.BackupState = "expired_disposed"
			result.BackupDisposedAt = &backupDisposedAt.Time
		case backupRetainUntil.Valid:
			result.BackupState = "retained"
			result.BackupRetainUntil = &backupRetainUntil.Time
		}
	}
	if !deleted && !released {
		result.PendingChecks = []string{"write_release"}
	}
	if reclaimed {
		result.StorageReclamation = "confirmed"
	}
	if capacityBasis.Valid && capacityObservedAt.Valid {
		result.CapacityRecovery = "confirmed"
		result.CapacityRecoveryBasis = capacityBasis.String
		result.CapacityRecoveredAt = &capacityObservedAt.Time
		if capacityBytes.Valid && capacityBytes.Int64 > 0 {
			result.CapacityRecoveredBytes = &capacityBytes.Int64
		}
	}
	return result, err
}

func (s Service) acceptDestruction(ctx context.Context, actor auth.Session, workspace, key string, input destructionInput) (destructionResult, error) {
	result := lockedDestruction()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	if err := lockOperatorSession(ctx, tx, actor); err != nil {
		return result, err
	}

	// Open and retrieval admission serialize on this same row. Read related
	// records in a subsequent statement so commits made while waiting are visible.
	if err := s.RequireOperator(ctx, tx, actor.MemberID); err != nil {
		return result, err
	}

	var lockedID string
	err = tx.QueryRowContext(ctx, `SELECT workspace_id FROM default_workspace
 WHERE workspace_id = $1 FOR UPDATE`, workspace).Scan(&lockedID)
	if err != nil {
		return result, err
	}
	var oldActor, oldKey, oldConfirmation, oldReason string
	err = tx.QueryRowContext(ctx, `SELECT operation_id, actor_id, idempotency_key, confirmation_id, reason
 FROM workspace_destruction_operation WHERE workspace_id = $1`, lockedID).
		Scan(&result.ID, &oldActor, &oldKey, &oldConfirmation, &oldReason)
	if err == nil {
		if oldActor != actor.MemberID || oldKey != key || oldConfirmation != input.ConfirmationID || oldReason != input.Reason {
			return result, errDestructionConflict
		}
		return readDestruction(ctx, tx, result.ID)
	}
	if !missing(err) {
		return result, err
	}

	// The unique confirmation reference consumes the confirmation. The unique
	// Workspace reference is the persistent lock used by lifecycle entry points.
	var stopped environment.StopTarget
	err = tx.QueryRowContext(ctx, `WITH eligible AS (
 SELECT w.workspace_id, d.confirmation_id, c.operation_id, w.member_id, w.allocation_key,
 w.template, w.instance, w.version, w.volume
 FROM default_workspace w
 JOIN workspace_destruction_confirmation d USING (workspace_id)
 JOIN workspace_destruction_request r ON r.request_id = d.request_id
 JOIN workspace_member_exit e ON e.workspace_id = w.workspace_id AND e.member_id = w.member_id AND e.resumed_at IS NULL
 JOIN workspace_close_operation c ON c.operation_id = e.close_operation_id AND c.workspace_id = w.workspace_id
 WHERE w.workspace_id = $1 AND d.confirmation_id = $2 AND d.expires_at > clock_timestamp()
 AND r.workspace_id = w.workspace_id AND r.applicant_id = w.member_id
 AND d.scope = $6 AND d.backup_policy = $7
 AND (NOT $8::boolean OR (d.actor_id <> $3 AND d.actor_id <> w.member_id AND $3 <> w.member_id))
 AND w.binding_mismatch_at IS NULL
 AND (w.member_id, w.allocation_key, w.template, w.instance, w.version, w.volume)
   = (d.member_id, d.allocation_key, d.template, d.instance, d.binding_version, d.volume)
 AND (w.member_id, w.allocation_key, w.template, w.instance, w.version, w.volume)
   = (c.member_id, c.allocation_key, c.template, c.instance, c.binding_version, c.volume)
 AND NOT EXISTS (SELECT 1 FROM workspace_reopen_operation p WHERE p.workspace_id = w.workspace_id
 AND p.status = 'pending_confirmation')
 ), accepted AS (
 INSERT INTO workspace_destruction_operation (workspace_id, confirmation_id, actor_id, idempotency_key, reason)
 SELECT workspace_id, confirmation_id, $3, $4, $5 FROM eligible RETURNING operation_id
 )
 SELECT accepted.operation_id, eligible.operation_id, workspace_id, member_id, allocation_key,
 template, instance, version, volume FROM accepted CROSS JOIN eligible`, lockedID, input.ConfirmationID,
		actor.MemberID, key, input.Reason, destructionOnlineScope, destructionBackupPolicy, s.TwoOperators).
		Scan(&result.ID, &stopped.OperationID, &stopped.WorkspaceID, &stopped.MemberID, &stopped.Key,
			&stopped.Template, &stopped.Instance, &stopped.BindingVersion, &stopped.Volume)
	if missing(err) {
		return result, errDestructionConflict
	}
	if err != nil {
		return result, err
	}
	// Roll back the tentative lock if the recorded confirmation no longer matches
	// actual storage. The worker independently resolves and rechecks the original
	// binding because Kubernetes objects may change after admission.
	if s.Destroyer != nil {
		if _, err := s.Destroyer.PrepareDestruction(ctx, stopped, result.ID); err != nil {
			return result, errDestructionConflict
		}
	}
	result, err = readDestruction(ctx, tx, result.ID)
	if err != nil {
		return result, err
	}
	return result, tx.Commit()
}

func (s Service) destructionHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.ExitSession == nil {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	actor, ok := s.ExitSession(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if !s.isOperator(r.Context(), actor.MemberID) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	var input destructionInput
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	workspace := r.PathValue("workspaceId")
	if len(r.Header.Values("Idempotency-Key")) != 1 || key == "" || len(key) > 255 ||
		decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF ||
		strings.TrimSpace(input.ConfirmationID) == "" || strings.TrimSpace(input.Reason) == "" ||
		len(input.Reason) > 1024 || strings.ContainsRune(workspace+input.ConfirmationID+input.Reason, 0) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	input.Reason = strings.TrimSpace(input.Reason)
	ctx, cancel := context.WithTimeout(r.Context(), s.Timeouts.Get(config.DestructionRequest))
	defer cancel()
	result, err := s.acceptDestruction(ctx, actor, workspace, key, input)
	switch {
	case errors.Is(err, auth.ErrRoleForbidden):
		w.WriteHeader(http.StatusForbidden)
	case errors.Is(err, auth.ErrMemberRevoked):
		w.WriteHeader(http.StatusUnauthorized)
	case errors.Is(err, errDestructionConflict):
		w.WriteHeader(http.StatusConflict)
	case missing(err):
		http.NotFound(w, r)
	case err != nil:
		w.WriteHeader(http.StatusServiceUnavailable)
	default:
		w.Header().Set("Location", "/api/v1/operations/"+result.ID)
		writeDestruction(w, http.StatusAccepted, result)
	}
}

func writeDestruction(w http.ResponseWriter, status int, result destructionResult) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(result)
}
