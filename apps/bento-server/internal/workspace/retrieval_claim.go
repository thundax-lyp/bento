package workspace

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

const retrievalClaimSchema = `
CREATE TABLE IF NOT EXISTS workspace_retrieval_claim (
 claim_id text PRIMARY KEY DEFAULT gen_random_uuid()::text,
 operation_id text NOT NULL REFERENCES workspace_retrieval_operation(operation_id),
 actor_id text NOT NULL, idempotency_key text NOT NULL,
 requested_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 authorized_at timestamptz,
 outcome text NOT NULL DEFAULT 'unconfirmed',
 finished_at timestamptz,
 UNIQUE (operation_id, actor_id, idempotency_key)
);`

const retrievalClaimsPath = "/api/v1/ops/retrievals/{operationId}/claims"

type retrievalClaimInput struct {
	TicketID                string `json:"ticketId"`
	ClaimantVerificationRef string `json:"claimantVerificationRef"`
}

func (s Service) claimOperator(w http.ResponseWriter, r *http.Request) (auth.Session, bool) {
	w.Header().Set("Cache-Control", "no-store")
	var actor auth.Session
	var ok bool
	if s.ExitSession != nil {
		actor, ok = s.ExitSession(r)
	}
	switch {
	case !ok:
		w.WriteHeader(http.StatusUnauthorized)
	case !s.isOperator(r.Context(), actor.MemberID):
		w.WriteHeader(http.StatusForbidden)
	default:
		return actor, true
	}
	return actor, false
}

func (s Service) claimRetrievalHandler(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.claimOperator(w, r)
	if !ok {
		return
	}
	var input retrievalClaimInput
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	key := r.Header.Get("Idempotency-Key")
	if len(r.Header.Values("Idempotency-Key")) != 1 || strings.TrimSpace(key) == "" ||
		len(key) > 255 || decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	for _, value := range []string{input.TicketID, input.ClaimantVerificationRef} {
		if strings.TrimSpace(value) == "" || len(value) > 1024 || strings.ContainsFunc(value, unicode.IsControl) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
	}

	op := r.PathValue("operationId")
	ctx, cancel := context.WithTimeout(r.Context(), s.Timeouts.Get(config.RetrievalRequest))
	defer cancel()
	// Reserve the key durably before any bytes can leave the server. If the
	// process dies, this attempt stays unconfirmed and cannot replay the file.
	claim, replay, err := s.reserveRetrievalClaim(ctx, actor, op, key)
	switch {
	case errors.Is(err, auth.ErrRoleForbidden):
		w.WriteHeader(http.StatusForbidden)
		return
	case missing(err):
		http.NotFound(w, r)
		return
	case err != nil:
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Location", "/api/v1/ops/retrievals/"+op+"/claims/"+claim)
	if replay {
		w.WriteHeader(http.StatusConflict)
		return
	}

	err = s.sendRetrievalClaim(ctx, w, actor, op, claim, input)
	switch {
	case errors.Is(err, auth.ErrRoleForbidden):
		w.WriteHeader(http.StatusForbidden)
	case errors.Is(err, auth.ErrMemberRevoked):
		w.WriteHeader(http.StatusUnauthorized)
	case errors.Is(err, errRetrievalConflict):
		w.WriteHeader(http.StatusConflict)
	case err != nil:
		w.WriteHeader(http.StatusServiceUnavailable)
	}
}

func (s Service) reserveRetrievalClaim(ctx context.Context, actor auth.Session, op, key string) (string, bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", false, err
	}
	defer tx.Rollback()
	if s.SharedRoles {
		// A file write may already hold the member lock. The grant row protects
		// this reservation without delaying a replay behind that write.
		var role auth.Role
		err := tx.QueryRowContext(ctx, `SELECT role FROM bento_member_roles WHERE member_id = $1 FOR SHARE`,
			actor.MemberID).Scan(&role)
		if missing(err) || (err == nil && role != auth.Operator) {
			return "", false, auth.ErrRoleForbidden
		}
		if err != nil {
			return "", false, err
		}
	}
	var claim string
	err = tx.QueryRowContext(ctx, `INSERT INTO workspace_retrieval_claim (operation_id, actor_id, idempotency_key)
 SELECT operation_id, $2, $3 FROM workspace_retrieval_operation WHERE operation_id = $1
 ON CONFLICT DO NOTHING RETURNING claim_id`, op, actor.MemberID, key).Scan(&claim)
	replay := missing(err)
	if replay {
		err = tx.QueryRowContext(ctx, `SELECT claim_id FROM workspace_retrieval_claim
 WHERE operation_id = $1 AND actor_id = $2 AND idempotency_key = $3`, op, actor.MemberID, key).Scan(&claim)
	}
	if err != nil {
		return "", false, err
	}
	return claim, replay, tx.Commit()
}

func (s Service) sendRetrievalClaim(ctx context.Context, w http.ResponseWriter, actor auth.Session, op, claim string, input retrievalClaimInput) error {
	// Keep the Workspace lock until the bounded write returns even if the client disconnects.
	tx, err := s.DB.BeginTx(context.WithoutCancel(ctx), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := auth.RequireActiveMember(ctx, tx, actor.MemberID); err != nil {
		return err
	}

	if err := s.RequireOperator(ctx, tx, actor.MemberID); err != nil {
		return err
	}
	var sessionUntil time.Time
	err = tx.QueryRowContext(ctx, `SELECT expires_at FROM bento_login_sessions
 WHERE session_id = $1 AND member_id = $2 AND expires_at > clock_timestamp() FOR SHARE`,
		actor.SessionID, actor.MemberID).Scan(&sessionUntil)
	if missing(err) {
		return auth.ErrMemberRevoked
	}
	if err != nil {
		return err
	}

	var target environment.StopTarget
	err = tx.QueryRowContext(ctx, `SELECT w.workspace_id, w.member_id FROM default_workspace w
 JOIN workspace_retrieval_operation r USING (workspace_id) WHERE r.operation_id = $1 FOR UPDATE OF w`, op).
		Scan(&target.WorkspaceID, &target.MemberID)
	if err != nil {
		return err
	}
	deny := func() error {
		if err := finishRetrievalClaim(ctx, tx, claim, nil, "eligibility_denied"); err != nil {
			return err
		}
		return errRetrievalConflict
	}
	locked, err := workspaceDestructionLocked(ctx, tx, target.WorkspaceID)
	if err != nil {
		return err
	}
	if locked {
		return deny()
	}
	var retainUntil time.Time
	var relativePath, digest string
	var data []byte
	err = tx.QueryRowContext(ctx, `SELECT e.retain_until, c.operation_id, c.allocation_key, c.template, c.instance,
 c.binding_version, c.volume, r.relative_path, r.staging_sha256, r.staging_bytes
 FROM workspace_retrieval_operation r JOIN default_workspace w USING (workspace_id)
 JOIN workspace_member_exit e ON e.operation_id = r.exit_operation_id AND
 (e.workspace_id, e.member_id, e.close_operation_id) = (w.workspace_id, w.member_id, r.close_operation_id)
 JOIN workspace_close_operation c ON c.operation_id = r.close_operation_id AND c.workspace_id = w.workspace_id
 WHERE r.operation_id = $1 AND r.ticket_id = $2 AND r.claimant_verification_ref = $3
 AND r.execution_status = 'extracted' AND r.cleanup_status = 'confirmed' AND r.finished_at IS NOT NULL
 AND r.staging_sha256 IS NOT NULL AND r.staging_size BETWEEN 0 AND $4
 AND octet_length(r.staging_bytes) = r.staging_size
 AND e.resumed_at IS NULL AND e.retain_until > clock_timestamp() AND w.released AND NOT w.closing AND c.status = 'succeeded'
 AND r.volume = c.volume AND (w.member_id, w.allocation_key, w.template, w.instance, w.version, w.volume)
 = (c.member_id, c.allocation_key, c.template, c.instance, c.binding_version, c.volume)
 AND NOT EXISTS (SELECT 1 FROM workspace_reopen_operation WHERE workspace_id = w.workspace_id
                 AND status = 'pending_confirmation')`, op, input.TicketID, input.ClaimantVerificationRef, maxRetrievalBytes).
		Scan(&retainUntil, &target.OperationID, &target.Key, &target.Template, &target.Instance,
			&target.BindingVersion, &target.Volume, &relativePath, &digest, &data)
	if missing(err) {
		return deny()
	}
	if err != nil {
		return err
	}
	if s.VerifyRetained == nil || fmt.Sprintf("%x", sha256.Sum256(data)) != digest {
		return errors.New("retrieval claim verification unavailable")
	}
	verifyCtx, cancel := context.WithDeadline(ctx, earlier(retainUntil, sessionUntil))
	err = s.VerifyRetained(verifyCtx, target)
	cancel()
	if errors.Is(err, environment.ErrRetainedVolumeUnverified) {
		return deny()
	}
	if err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	var authorized time.Time
	if err := tx.QueryRowContext(ctx, "SELECT clock_timestamp()").Scan(&authorized); err != nil {
		return err
	}
	if !authorized.Before(sessionUntil) {
		return auth.ErrMemberRevoked
	}
	if !authorized.Before(retainUntil) {
		return deny()
	}
	if err != nil {
		return err
	}

	writer := http.NewResponseController(w)
	requestDeadline, _ := ctx.Deadline()
	if err := writer.SetWriteDeadline(earlier(requestDeadline, earlier(retainUntil, sessionUntil))); err != nil {
		return err
	}
	defer writer.SetWriteDeadline(time.Time{})
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(relativePath)}))
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	n, err := w.Write(data)
	outcome := "write_interrupted"
	if err == nil && n == len(data) && writer.Flush() == nil {
		outcome = "server_write_completed"
	}
	// Preserve the initial reservation if the write result cannot be committed.
	auditCtx, cancelAudit := context.WithTimeout(context.WithoutCancel(ctx), s.Timeouts.Get(config.RetrievalAudit))
	defer cancelAudit()
	_ = finishRetrievalClaim(auditCtx, tx, claim, &authorized, outcome)
	return nil
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func finishRetrievalClaim(ctx context.Context, tx *sql.Tx, claim string, authorized *time.Time, outcome string) error {
	if _, err := tx.ExecContext(ctx, `UPDATE workspace_retrieval_claim
 SET authorized_at = $2, outcome = $3, finished_at = clock_timestamp() WHERE claim_id = $1`, claim, authorized, outcome); err != nil {
		return err
	}
	return tx.Commit()
}

func (s Service) getRetrievalClaimHandler(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.claimOperator(w, r); !ok {
		return
	}
	var record struct {
		ID                string     `json:"claimId"`
		OperationID       string     `json:"operationId"`
		ActorID           string     `json:"actorId"`
		RequestedAt       time.Time  `json:"requestedAt"`
		AuthorizedAt      *time.Time `json:"authorizedAt"`
		Outcome           string     `json:"outcome"`
		FinishedAt        *time.Time `json:"finishedAt"`
		ExternalHandoff   string     `json:"externalHandoff"`
		HandoffActorID    *string    `json:"handoffActorId,omitempty"`
		HandoffReason     *string    `json:"handoffReason,omitempty"`
		HandoffRecordedAt *time.Time `json:"handoffRecordedAt,omitempty"`
	}
	err := s.DB.QueryRowContext(r.Context(), `SELECT c.claim_id, c.operation_id, c.actor_id, c.requested_at,
 c.authorized_at, c.outcome, c.finished_at, COALESCE(h.outcome, 'unconfirmed'),
 h.actor_id, NULLIF(h.rejection_reason, ''), h.recorded_at
 FROM workspace_retrieval_claim c LEFT JOIN workspace_retrieval_handoff h USING (claim_id)
 WHERE c.operation_id = $1 AND c.claim_id = $2`,
		r.PathValue("operationId"), r.PathValue("claimId")).
		Scan(&record.ID, &record.OperationID, &record.ActorID, &record.RequestedAt,
			&record.AuthorizedAt, &record.Outcome, &record.FinishedAt, &record.ExternalHandoff,
			&record.HandoffActorID, &record.HandoffReason, &record.HandoffRecordedAt)
	switch {
	case missing(err):
		http.NotFound(w, r)
	case err != nil:
		w.WriteHeader(http.StatusServiceUnavailable)
	default:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(record)
	}
}
