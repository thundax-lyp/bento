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
)

var errExitConflict = errors.New("member already has a different exit operation")

type exitResult struct {
	ID                    string     `json:"operationId"`
	Kind                  string     `json:"kind"`
	Status                string     `json:"status"`
	MemberID              string     `json:"memberId"`
	MemberState           string     `json:"memberState"`
	EffectiveAt           time.Time  `json:"effectiveAt"`
	WorkspaceState        string     `json:"workspaceState"`
	RetainUntil           *time.Time `json:"retainUntil,omitempty"`
	DisconnectRequestedAt *time.Time `json:"disconnectRequestedAt,omitempty"`
	WriteReleased         bool       `json:"writeReleased"`
	RetrievalChannel      string     `json:"retrievalChannel,omitempty"`
	PendingChecks         []string   `json:"pendingChecks,omitempty"`
}

func (s Service) exit(ctx context.Context, actor auth.Session, member, key, reason string) (string, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	first, second := actor.MemberID, member
	if first > second {
		first, second = second, first
	}
	if err := auth.LockMember(ctx, tx, first); err != nil {
		return "", err
	}
	if first != second {
		if err := auth.LockMember(ctx, tx, second); err != nil {
			return "", err
		}
	}

	if err := s.RequireOperator(ctx, tx, actor.MemberID); err != nil {
		return "", err
	}
	var authorized bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM bento_login_sessions s
 WHERE s.session_id = $1 AND s.member_id = $2 AND s.expires_at > now()
 AND NOT EXISTS (SELECT 1 FROM bento_member_revocations WHERE member_id = s.member_id))`,
		actor.SessionID, actor.MemberID).Scan(&authorized)
	if err != nil {
		return "", err
	}
	if !authorized {
		return "", auth.ErrMemberRevoked
	}
	var id, oldKey, oldReason, oldActor string
	err = tx.QueryRowContext(ctx, `SELECT operation_id, idempotency_key, reason, actor_id
 FROM workspace_member_exit WHERE member_id = $1 AND (idempotency_key = $2 OR restored_at IS NULL)
 ORDER BY (idempotency_key = $2) DESC LIMIT 1`, member, key).Scan(&id, &oldKey, &oldReason, &oldActor)
	if err == nil {
		if oldKey != key || oldReason != reason || oldActor != actor.MemberID {
			return "", errExitConflict
		}
		return id, nil
	}
	if !missing(err) {
		return "", err
	}
	if s.KnownMember == nil {
		return "", sql.ErrNoRows
	}
	known, err := s.KnownMember(ctx, tx, member)
	if err != nil {
		return "", err
	}
	if !known {
		return "", sql.ErrNoRows
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO bento_member_revocations (member_id, revoked_at) VALUES ($1, clock_timestamp())`, member); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM bento_login_sessions WHERE member_id = $1`, member); err != nil {
		return "", err
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO workspace_member_exit
  (member_id, actor_id, reason, idempotency_key, effective_at)
 SELECT $1, $2, $3, $4, revoked_at FROM bento_member_revocations WHERE member_id = $1 RETURNING operation_id`,
		member, actor.MemberID, reason, key).Scan(&id)
	if err != nil {
		return "", err
	}
	if err := s.attachExitWorkspace(ctx, tx, member, id); err != nil {
		return "", err
	}
	return id, tx.Commit()
}

func (s Service) attachExitWorkspace(ctx context.Context, tx *sql.Tx, member, id string) error {
	var workspace string
	var closing, released, reopening, bound bool
	err := tx.QueryRowContext(ctx, `SELECT w.workspace_id, w.closing, w.released,
 EXISTS (SELECT 1 FROM workspace_reopen_operation r WHERE r.workspace_id = w.workspace_id
 AND r.status = 'pending_confirmation'), w.instance IS NOT NULL AND w.version IS NOT NULL AND w.volume IS NOT NULL
 FROM default_workspace w WHERE w.member_id = $1 AND NOT w.archived
 AND NOT EXISTS (SELECT 1 FROM workspace_member_exit e WHERE e.workspace_id = w.workspace_id AND e.resumed_at IS NULL)
 FOR UPDATE`, member).Scan(&workspace, &closing, &released, &reopening, &bound)
	if missing(err) {
		return nil
	}
	if err != nil {
		return err
	}

	var closeID sql.NullString
	if !reopening {
		err = tx.QueryRowContext(ctx, `SELECT c.operation_id FROM workspace_close_operation c
 JOIN default_workspace w USING (workspace_id) WHERE w.workspace_id = $1
 AND ((w.released AND c.status = 'succeeded') OR (w.closing AND c.status IN ('accepted', 'pending_confirmation')))
 AND (w.member_id, w.allocation_key, w.template, w.instance, w.version, w.volume)
   = (c.member_id, c.allocation_key, c.template, c.instance, c.binding_version, c.volume)
 ORDER BY c.created_at DESC LIMIT 1`, workspace).Scan(&closeID)
		if missing(err) && !released && (!closing || !bound) {
			err = tx.QueryRowContext(ctx, `INSERT INTO workspace_close_operation
 (workspace_id, idempotency_key, kind, member_id, allocation_key, template, instance, binding_version, volume)
 SELECT workspace_id, $2, 'stop', member_id, allocation_key, template, instance, version, volume
 FROM default_workspace WHERE workspace_id = $1 RETURNING operation_id`, workspace, "exit:"+id).Scan(&closeID)
		}
		if err != nil && !missing(err) {
			return err
		}
	}
	// A pending reopen may already have started a writer. Its old receipt cannot establish retention.
	if !released || reopening || !closeID.Valid {
		if _, err := tx.ExecContext(ctx, "UPDATE default_workspace SET closing = true WHERE workspace_id = $1", workspace); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE workspace_member_exit e SET workspace_id = $2, close_operation_id = $3,
 retain_until = e.effective_at + $4 * interval '1 second' WHERE e.operation_id = $1`,
		id, workspace, closeID, int64(s.Retention.Seconds()))
	return err
}

func (s Service) getExit(ctx context.Context, id string) (exitResult, error) {
	return readExit(ctx, s.DB, id)
}

func readExit(ctx context.Context, db operationReader, id string) (exitResult, error) {
	result := exitResult{Kind: "exit", Status: "pending_confirmation", WorkspaceState: "closing", MemberState: "revoked"}
	var hasWorkspace, bindingConfirmed, closeConfirmed, expired, destructionLocked, destroyed, resumed bool
	err := db.QueryRowContext(ctx, `SELECT e.operation_id, e.member_id, e.effective_at, e.retain_until, e.disconnect_requested_at,
 e.workspace_id IS NOT NULL,
 COALESCE(w.binding_mismatch_at IS NULL
 AND NULLIF(w.instance, '') IS NOT NULL AND NULLIF(w.version, '') IS NOT NULL AND NULLIF(w.volume, '') IS NOT NULL
 AND c.workspace_id = w.workspace_id
 AND (w.member_id, w.allocation_key, w.template, w.instance, w.version, w.volume)
   = (c.member_id, c.allocation_key, c.template, c.instance, c.binding_version, c.volume), false),
 COALESCE(w.released AND NOT w.closing AND c.status = 'succeeded', false),
 COALESCE(e.retain_until <= now(), false), d.operation_id IS NOT NULL, d.online_deleted_at IS NOT NULL, e.resumed_at IS NOT NULL
 FROM workspace_member_exit e
 LEFT JOIN default_workspace w ON w.workspace_id = e.workspace_id
 LEFT JOIN workspace_close_operation c ON c.operation_id = e.close_operation_id
 LEFT JOIN workspace_destruction_operation d ON d.workspace_id = w.workspace_id
 WHERE e.operation_id = $1`, id).Scan(&result.ID, &result.MemberID, &result.EffectiveAt, &result.RetainUntil,
		&result.DisconnectRequestedAt, &hasWorkspace, &bindingConfirmed, &closeConfirmed, &expired, &destructionLocked, &destroyed, &resumed)
	if err != nil {
		return result, err
	}
	retained := resumed || (bindingConfirmed && closeConfirmed)
	switch {
	case !hasWorkspace:
		result.Status, result.WorkspaceState, result.WriteReleased = "succeeded", "absent", true
	case destroyed:
		result.Status, result.WorkspaceState, result.WriteReleased = "succeeded", "destroyed", retained
	case destructionLocked:
		result.WorkspaceState = "destruction_locked"
		result.WriteReleased = retained
		if retained {
			result.Status = "succeeded"
		}
	case resumed:
		result.Status, result.WorkspaceState, result.WriteReleased = "succeeded", "reopen_reserved", true
	case retained:
		result.Status, result.WorkspaceState, result.WriteReleased = "succeeded", "retained", true
		if expired {
			result.WorkspaceState = "retention_expired"
		} else {
			result.RetrievalChannel = "organization_ticket"
		}
	}
	if result.Status == "pending_confirmation" {
		if !bindingConfirmed {
			result.PendingChecks = append(result.PendingChecks, "workspace_binding")
		}
		result.PendingChecks = append(result.PendingChecks, "write_release")
	}
	return result, nil
}

func (s Service) exitHandler(w http.ResponseWriter, r *http.Request) {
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
	member := r.PathValue("memberId")
	var input struct{ Reason string }
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || len(key) > 255 || len(r.Header.Values("Idempotency-Key")) != 1 ||
		decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF ||
		strings.TrimSpace(input.Reason) == "" || len(input.Reason) > 1024 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	id, err := s.exit(r.Context(), actor, member, key, strings.TrimSpace(input.Reason))
	switch {
	case errors.Is(err, auth.ErrRoleForbidden):
		w.WriteHeader(http.StatusForbidden)
	case errors.Is(err, auth.ErrMemberRevoked):
		w.WriteHeader(http.StatusUnauthorized)
	case errors.Is(err, errExitConflict):
		w.WriteHeader(http.StatusConflict)
	case missing(err):
		http.NotFound(w, r)
	case err != nil:
		w.WriteHeader(http.StatusServiceUnavailable)
	default:
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), s.Timeouts.Get(config.ExitDisconnect))
		defer cancel()
		if s.CloseMember != nil {
			if err := s.disconnectExit(ctx, member, id); err != nil {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
		}
		result, err := s.getExit(ctx, id)
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Location", "/api/v1/operations/"+id)
		writeExit(w, http.StatusAccepted, result)
	}
}

func writeExit(w http.ResponseWriter, status int, result exitResult) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(result)
}

func (s Service) disconnectExit(ctx context.Context, member, id string) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := auth.LockMember(ctx, tx, member); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE workspace_member_exit SET disconnect_requested_at = COALESCE(disconnect_requested_at, clock_timestamp())
 WHERE operation_id = $1 AND restored_at IS NULL`, id)
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 1 {
		s.CloseMember(member)
	}
	return tx.Commit()
}
