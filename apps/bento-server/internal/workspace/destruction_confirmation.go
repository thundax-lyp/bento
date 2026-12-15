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

const destructionConfirmationsPath = "/api/v1/ops/workspaces/{workspaceId}/destruction-confirmations"

const destructionConfirmationSchema = `
CREATE TABLE IF NOT EXISTS workspace_destruction_confirmation (
 confirmation_id text PRIMARY KEY DEFAULT gen_random_uuid()::text,
 request_id text NOT NULL REFERENCES workspace_destruction_request(request_id),
 workspace_id text NOT NULL REFERENCES default_workspace(workspace_id),
 member_id text NOT NULL, actor_id text NOT NULL,
 allocation_key text NOT NULL, template text NOT NULL,
 instance text NOT NULL, binding_version text NOT NULL, volume text NOT NULL,
 scope text NOT NULL, backup_policy text NOT NULL,
 created_at timestamptz NOT NULL, expires_at timestamptz NOT NULL
);`

const (
	destructionOnlineScope  = "workspace_and_dsh"
	destructionBackupPolicy = "retain_separately"
)

var errDestructionBinding = errors.New("workspace has no trusted storage binding")

type destructionConfirmationInput struct {
	RequestID    string `json:"requestId"`
	MemberID     string `json:"memberId"`
	Scope        string `json:"scope"`
	BackupPolicy string `json:"backupPolicy"`
}

type destructionConfirmation struct {
	ID        string    `json:"confirmationId"`
	ExpiresAt time.Time `json:"expiresAt"`
}

func lockOperatorSession(ctx context.Context, tx *sql.Tx, actor auth.Session) error {
	if err := auth.LockMember(ctx, tx, actor.MemberID); err != nil {
		return err
	}
	var authorized bool
	err := tx.QueryRowContext(ctx, `SELECT true FROM bento_login_sessions s
 WHERE s.session_id = $1 AND s.member_id = $2 AND s.expires_at > clock_timestamp()
 AND NOT EXISTS (SELECT 1 FROM bento_member_revocations WHERE member_id = s.member_id)
 FOR SHARE`, actor.SessionID, actor.MemberID).Scan(&authorized)
	if missing(err) {
		return auth.ErrMemberRevoked
	}
	return err
}

func (s Service) confirmDestruction(ctx context.Context, actor auth.Session, workspace string, input destructionConfirmationInput) (destructionConfirmation, error) {
	var result destructionConfirmation
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	if err := lockOperatorSession(ctx, tx, actor); err != nil {
		return result, err
	}

	if err := s.RequireOperator(ctx, tx, actor.MemberID); err != nil {
		return result, err
	}

	if s.TwoOperators && actor.MemberID == input.MemberID {
		return result, auth.ErrRoleForbidden
	}
	var binding record
	err = tx.QueryRowContext(ctx, `SELECT w.allocation_key, w.template, w.instance, w.version, w.volume, w.binding_mismatch_at
 FROM workspace_destruction_request r JOIN default_workspace w USING (workspace_id)
 WHERE r.request_id = $1 AND w.workspace_id = $2 AND w.member_id = $3 AND r.applicant_id = w.member_id
 FOR SHARE OF w`, input.RequestID, workspace, input.MemberID).
		Scan(&binding.Key, &binding.Template, &binding.instance, &binding.version, &binding.volume, &binding.bindingMismatchAt)
	if err != nil {
		return result, err
	}
	if binding.bindingMismatchAt != nil || binding.instance.String == "" || binding.version.String == "" || binding.volume.String == "" {
		return result, errDestructionBinding
	}
	// Capture the binding under the row lock and leave the Workspace lifecycle untouched.
	err = tx.QueryRowContext(ctx, `WITH timestamp AS (SELECT clock_timestamp() AS confirmed_at)
 INSERT INTO workspace_destruction_confirmation
 (request_id, workspace_id, member_id, actor_id, allocation_key, template, instance, binding_version, volume,
  scope, backup_policy, created_at, expires_at)
 SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, confirmed_at, confirmed_at + $12 * interval '1 millisecond'
 FROM timestamp RETURNING confirmation_id, expires_at`,
		input.RequestID, workspace, input.MemberID, actor.MemberID, binding.Key, binding.Template,
		binding.instance.String, binding.version.String, binding.volume.String, input.Scope, input.BackupPolicy, s.Timeouts.Get(config.DestructionConfirmTTL).Milliseconds()).
		Scan(&result.ID, &result.ExpiresAt)
	if err != nil {
		return result, err
	}
	return result, tx.Commit()
}

func (s Service) destructionConfirmationHandler(w http.ResponseWriter, r *http.Request) {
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

	var input destructionConfirmationInput
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	workspace := r.PathValue("workspaceId")
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF ||
		strings.TrimSpace(input.RequestID) == "" || strings.TrimSpace(input.MemberID) == "" ||
		strings.ContainsRune(workspace+input.RequestID+input.MemberID, 0) ||
		input.Scope != destructionOnlineScope || input.BackupPolicy != destructionBackupPolicy {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), s.Timeouts.Get(config.DestructionRequest))
	defer cancel()
	result, err := s.confirmDestruction(ctx, actor, workspace, input)
	switch {
	case errors.Is(err, auth.ErrRoleForbidden):
		w.WriteHeader(http.StatusForbidden)
	case errors.Is(err, auth.ErrMemberRevoked):
		w.WriteHeader(http.StatusUnauthorized)
	case errors.Is(err, errDestructionBinding):
		w.WriteHeader(http.StatusConflict)
	case errors.Is(err, sql.ErrNoRows):
		http.NotFound(w, r)
	case err != nil:
		w.WriteHeader(http.StatusServiceUnavailable)
	default:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(result)
	}
}
