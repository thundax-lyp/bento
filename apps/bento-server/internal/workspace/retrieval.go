package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

const retrievalSchema = `
CREATE TABLE IF NOT EXISTS workspace_retrieval_operation (
 operation_id text PRIMARY KEY DEFAULT gen_random_uuid()::text,
 workspace_id text NOT NULL REFERENCES default_workspace(workspace_id),
 exit_operation_id text NOT NULL REFERENCES workspace_member_exit(operation_id),
 close_operation_id text NOT NULL REFERENCES workspace_close_operation(operation_id),
 volume text NOT NULL, actor_id text NOT NULL, idempotency_key text NOT NULL,
 ticket_id text NOT NULL, claimant_verification_ref text NOT NULL,
 relative_path text NOT NULL, reason text NOT NULL, accepted_at timestamptz NOT NULL,
 UNIQUE (workspace_id, actor_id, idempotency_key)
);
ALTER TABLE workspace_retrieval_operation
 ADD COLUMN IF NOT EXISTS execution_status text NOT NULL DEFAULT 'accepted',
 ADD COLUMN IF NOT EXISTS cleanup_status text NOT NULL DEFAULT 'not_started',
 ADD COLUMN IF NOT EXISTS job_uid text,
 ADD COLUMN IF NOT EXISTS finished_at timestamptz,
 ADD COLUMN IF NOT EXISTS retry_after timestamptz,
 ADD COLUMN IF NOT EXISTS staging_bytes bytea,
 ADD COLUMN IF NOT EXISTS staging_sha256 text,
 ADD COLUMN IF NOT EXISTS staging_size integer;`

var errRetrievalConflict = errors.New("retrieval is ineligible or the key has conflicting authorization")

type retrievalInput struct {
	TicketID                string `json:"ticketId"`
	ClaimantVerificationRef string `json:"claimantVerificationRef"`
	RelativePath            string `json:"relativePath"`
	Reason                  string `json:"reason"`
}

func (i *retrievalInput) validate() bool {
	i.TicketID = strings.TrimSpace(i.TicketID)
	i.ClaimantVerificationRef = strings.TrimSpace(i.ClaimantVerificationRef)
	i.Reason = strings.TrimSpace(i.Reason)
	for _, value := range []string{i.TicketID, i.ClaimantVerificationRef, i.RelativePath, i.Reason} {
		if strings.TrimSpace(value) == "" || len(value) > 1024 || strings.ContainsFunc(value, unicode.IsControl) {
			return false
		}
	}
	return i.RelativePath != "." && fs.ValidPath(i.RelativePath)
}

type retrievalResult struct {
	ID          string     `json:"operationId"`
	Kind        string     `json:"kind"`
	Status      string     `json:"status"`
	WorkspaceID string     `json:"workspaceId"`
	AcceptedAt  time.Time  `json:"acceptedAt"`
	Cleanup     string     `json:"cleanup,omitempty"`
	FinishedAt  *time.Time `json:"finishedAt,omitempty"`
	ClaimURL    string     `json:"claimUrl,omitempty"`
	Staged      *bool      `json:"staged,omitempty"`
}

func (s Service) acceptRetrieval(ctx context.Context, actor auth.Session, workspace, key string, input retrievalInput) (retrievalResult, error) {
	result := retrievalResult{Kind: "retrieval", Status: "accepted", WorkspaceID: workspace}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	if err := auth.RequireActiveMember(ctx, tx, actor.MemberID); err != nil {
		return result, err
	}

	if err := s.RequireOperator(ctx, tx, actor.MemberID); err != nil {
		return result, err
	}
	var sessionExpiresAt time.Time
	err = tx.QueryRowContext(ctx, `SELECT expires_at FROM bento_login_sessions
 WHERE session_id = $1 AND member_id = $2 AND expires_at > clock_timestamp() FOR SHARE`,
		actor.SessionID, actor.MemberID).Scan(&sessionExpiresAt)
	if missing(err) {
		return result, auth.ErrMemberRevoked
	}
	if err != nil {
		return result, err
	}

	// Serialize acceptance with other changes to the original Workspace binding.
	var member string
	if err := tx.QueryRowContext(ctx, `SELECT member_id FROM default_workspace
 WHERE workspace_id = $1 FOR UPDATE`, workspace).Scan(&member); err != nil {
		return result, err
	}
	destroying, err := workspaceDestructionLocked(ctx, tx, workspace)
	if err != nil {
		return result, err
	}
	if destroying {
		return result, errRetrievalConflict
	}
	var exitID string
	var retainUntil time.Time
	target := environment.StopTarget{Allocation: environment.Allocation{WorkspaceID: workspace, MemberID: member}}
	err = tx.QueryRowContext(ctx, `SELECT e.operation_id, e.retain_until, c.operation_id,
 c.allocation_key, c.template, c.instance, c.binding_version, c.volume
 FROM default_workspace w JOIN workspace_member_exit e USING (workspace_id, member_id)
 JOIN workspace_close_operation c ON c.operation_id = e.close_operation_id AND c.workspace_id = w.workspace_id
 WHERE w.workspace_id = $1 AND w.released AND NOT w.closing AND c.status = 'succeeded'
 AND e.resumed_at IS NULL AND e.retain_until > clock_timestamp()
 AND (w.member_id, w.allocation_key, w.template, w.instance, w.version, w.volume)
   = (c.member_id, c.allocation_key, c.template, c.instance, c.binding_version, c.volume)
 AND NOT EXISTS (SELECT 1 FROM workspace_reopen_operation r
                 WHERE r.workspace_id = w.workspace_id AND r.status = 'pending_confirmation')`, workspace).
		Scan(&exitID, &retainUntil, &target.OperationID, &target.Key, &target.Template, &target.Instance, &target.BindingVersion, &target.Volume)
	if missing(err) {
		return result, errRetrievalConflict
	}
	if err != nil {
		return result, err
	}
	if s.VerifyRetained == nil {
		return result, errors.New("retained volume verifier is unavailable")
	}
	verifyCtx, cancel := context.WithDeadline(ctx, retainUntil)
	defer cancel()
	if err := s.VerifyRetained(verifyCtx, target); err != nil {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		if errors.Is(err, environment.ErrRetainedVolumeUnverified) || errors.Is(verifyCtx.Err(), context.DeadlineExceeded) {
			return result, errRetrievalConflict
		}
		return result, err
	}

	// Recheck time after the provider read, including when returning an existing receipt.
	var checkedAt time.Time
	if err := tx.QueryRowContext(ctx, "SELECT clock_timestamp()").Scan(&checkedAt); err != nil {
		return result, err
	}
	if !checkedAt.Before(sessionExpiresAt) {
		return result, auth.ErrMemberRevoked
	}
	if !checkedAt.Before(retainUntil) {
		return result, errRetrievalConflict
	}
	var previous retrievalInput
	var previousExit, previousClose, previousVolume string
	err = tx.QueryRowContext(ctx, `SELECT operation_id, accepted_at, ticket_id, claimant_verification_ref,
 relative_path, reason, exit_operation_id, close_operation_id, volume
 FROM workspace_retrieval_operation WHERE workspace_id = $1 AND actor_id = $2 AND idempotency_key = $3`,
		workspace, actor.MemberID, key).
		Scan(&result.ID, &result.AcceptedAt, &previous.TicketID, &previous.ClaimantVerificationRef, &previous.RelativePath, &previous.Reason,
			&previousExit, &previousClose, &previousVolume)
	if err == nil {
		if previous != input || previousExit != exitID || previousClose != target.OperationID || previousVolume != target.Volume {
			return result, errRetrievalConflict
		}
		return result, tx.Commit()
	}
	if !missing(err) {
		return result, err
	}
	err = tx.QueryRowContext(ctx, `WITH stamp AS (SELECT clock_timestamp() AS accepted_at)
 INSERT INTO workspace_retrieval_operation
 (workspace_id, exit_operation_id, close_operation_id, volume, actor_id, idempotency_key,
 ticket_id, claimant_verification_ref, relative_path, reason, accepted_at)
 SELECT $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,stamp.accepted_at FROM stamp
 WHERE stamp.accepted_at < $11 AND stamp.accepted_at < $12 RETURNING operation_id, accepted_at`,
		workspace, exitID, target.OperationID, target.Volume, actor.MemberID, key,
		input.TicketID, input.ClaimantVerificationRef, input.RelativePath, input.Reason, retainUntil, sessionExpiresAt).
		Scan(&result.ID, &result.AcceptedAt)
	if missing(err) {
		return result, errRetrievalConflict
	}
	if err != nil {
		return result, err
	}
	return result, tx.Commit()
}

// The caller holds the default_workspace row lock shared with destruction acceptance.
func workspaceDestructionLocked(ctx context.Context, tx *sql.Tx, workspace string) (bool, error) {
	var locked bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM workspace_destruction_operation WHERE workspace_id = $1)`,
		workspace).Scan(&locked)
	return locked, err
}

func (s Service) getRetrieval(ctx context.Context, id string) (retrievalResult, error) {
	var cleanup sql.NullString
	result := retrievalResult{ID: id, Kind: "retrieval", Status: "accepted"}
	err := s.DB.QueryRowContext(ctx, `SELECT workspace_id, accepted_at, execution_status,
 NULLIF(cleanup_status, 'not_started'), finished_at,
 CASE WHEN finished_at IS NOT NULL THEN staging_bytes IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM workspace_destruction_operation d WHERE d.workspace_id = r.workspace_id)
  AND EXISTS (SELECT 1 FROM workspace_member_exit e WHERE e.operation_id = r.exit_operation_id
   AND e.resumed_at IS NULL AND e.retain_until > clock_timestamp()) END
 FROM workspace_retrieval_operation r WHERE operation_id = $1`, id).
		Scan(&result.WorkspaceID, &result.AcceptedAt, &result.Status, &cleanup, &result.FinishedAt, &result.Staged)
	result.Cleanup = cleanup.String
	if result.Staged != nil && *result.Staged && result.Status == "extracted" && result.Cleanup == "confirmed" {
		result.ClaimURL = "/api/v1/ops/retrievals/" + result.ID + "/claims"
	}
	return result, err
}

func (s Service) retrievalHandler(w http.ResponseWriter, r *http.Request) {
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
	var input retrievalInput
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	decoder.DisallowUnknownFields()
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || len(key) > 255 || len(r.Header.Values("Idempotency-Key")) != 1 ||
		decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || !input.validate() {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), s.Timeouts.Get(config.RetrievalRequest))
	defer cancel()
	result, err := s.acceptRetrieval(ctx, actor, r.PathValue("workspaceId"), key, input)
	switch {
	case errors.Is(err, auth.ErrRoleForbidden):
		w.WriteHeader(http.StatusForbidden)
	case errors.Is(err, auth.ErrMemberRevoked):
		w.WriteHeader(http.StatusUnauthorized)
	case errors.Is(err, errRetrievalConflict):
		w.WriteHeader(http.StatusConflict)
	case errors.Is(err, sql.ErrNoRows):
		http.NotFound(w, r)
	case err != nil:
		w.WriteHeader(http.StatusServiceUnavailable)
	default:
		w.Header().Set("Location", "/api/v1/operations/"+result.ID)
		writeRetrieval(w, http.StatusAccepted, result)
	}
}

func writeRetrieval(w http.ResponseWriter, status int, result retrievalResult) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(result)
}
