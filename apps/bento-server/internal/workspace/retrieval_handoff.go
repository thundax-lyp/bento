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
	"unicode"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

const retrievalHandoffSchema = `
CREATE TABLE IF NOT EXISTS workspace_retrieval_handoff (
 claim_id text PRIMARY KEY REFERENCES workspace_retrieval_claim(claim_id),
 actor_id text NOT NULL,
 evidence_ref text NOT NULL,
 outcome text NOT NULL CHECK (outcome IN ('delivered', 'rejected')),
 rejection_reason text NOT NULL,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp()
);`

type retrievalHandoffInput struct {
	TicketID    string `json:"ticketId"`
	EvidenceRef string `json:"evidenceRef"`
	Outcome     string `json:"outcome"`
	Reason      string `json:"reason"`
}

func (s Service) recordRetrievalHandoffHandler(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.claimOperator(w, r)
	if !ok {
		return
	}
	var input retrievalHandoffInput
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	for _, value := range []string{input.TicketID, input.EvidenceRef} {
		if strings.TrimSpace(value) == "" || len(value) > 1024 || strings.ContainsFunc(value, unicode.IsControl) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
	}
	switch input.Outcome {
	case "delivered":
		if input.Reason != "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
	case "rejected":
		switch input.Reason {
		case "identity_mismatch", "retention_expired", "destruction_accepted", "other":
		default:
			w.WriteHeader(http.StatusBadRequest)
			return
		}
	default:
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), s.Timeouts.Get(config.RetrievalRequest))
	defer cancel()
	err := s.recordRetrievalHandoff(ctx, actor, r.PathValue("operationId"), r.PathValue("claimId"), input)
	switch {
	case errors.Is(err, auth.ErrRoleForbidden):
		w.WriteHeader(http.StatusForbidden)
	case errors.Is(err, auth.ErrMemberRevoked):
		w.WriteHeader(http.StatusUnauthorized)
	case missing(err):
		http.NotFound(w, r)
	case errors.Is(err, errRetrievalConflict):
		w.WriteHeader(http.StatusConflict)
	case err != nil:
		w.WriteHeader(http.StatusServiceUnavailable)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s Service) recordRetrievalHandoff(ctx context.Context, actor auth.Session, operation, claim string, input retrievalHandoffInput) error {
	tx, err := s.DB.BeginTx(ctx, nil)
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

	var workspace, ticket string
	err = tx.QueryRowContext(ctx, `SELECT w.workspace_id, r.ticket_id
 FROM workspace_retrieval_claim c JOIN workspace_retrieval_operation r USING (operation_id)
 JOIN default_workspace w USING (workspace_id)
 WHERE c.operation_id = $1 AND c.claim_id = $2 FOR UPDATE OF w`, operation, claim).
		Scan(&workspace, &ticket)
	if err != nil {
		return err
	}
	if input.TicketID != ticket {
		return errRetrievalConflict
	}

	// The Workspace lock serializes reports with claim completion, destruction and reopen.
	var recordedActor, recordedEvidence, recordedOutcome, recordedReason string
	err = tx.QueryRowContext(ctx, `SELECT actor_id, evidence_ref, outcome, rejection_reason
 FROM workspace_retrieval_handoff WHERE claim_id = $1`, claim).
		Scan(&recordedActor, &recordedEvidence, &recordedOutcome, &recordedReason)
	if err == nil {
		if recordedActor == actor.MemberID && recordedEvidence == input.EvidenceRef &&
			recordedOutcome == input.Outcome && recordedReason == input.Reason {
			return nil
		}
		return errRetrievalConflict
	}
	if !missing(err) {
		return err
	}

	var retainUntil *time.Time
	if input.Outcome == "delivered" {
		var claimOutcome string
		if err := tx.QueryRowContext(ctx, "SELECT outcome FROM workspace_retrieval_claim WHERE claim_id = $1", claim).
			Scan(&claimOutcome); err != nil {
			return err
		}
		if claimOutcome != "server_write_completed" {
			return errRetrievalConflict
		}
		until, err := s.verifyHandoffEligibility(ctx, tx, workspace, operation, sessionUntil)
		if err != nil {
			return err
		}
		retainUntil = &until
	}
	result, err := tx.ExecContext(ctx, `WITH stamp AS (SELECT clock_timestamp() AS at)
 INSERT INTO workspace_retrieval_handoff (claim_id, actor_id, evidence_ref, outcome, rejection_reason, recorded_at)
 SELECT $1, $2, $3, $4, $5, stamp.at FROM stamp
 WHERE stamp.at < $6 AND ($7::timestamptz IS NULL OR stamp.at < $7)`,
		claim, actor.MemberID, input.EvidenceRef, input.Outcome, input.Reason, sessionUntil, retainUntil)
	if err != nil {
		return err
	}
	inserted, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if inserted == 0 {
		if !time.Now().Before(sessionUntil) {
			return auth.ErrMemberRevoked
		}
		return errRetrievalConflict
	}
	return tx.Commit()
}

func (s Service) verifyHandoffEligibility(ctx context.Context, tx *sql.Tx, workspace, operation string, sessionUntil time.Time) (time.Time, error) {
	var target environment.RetrievalTarget
	target.Released.WorkspaceID = workspace
	err := tx.QueryRowContext(ctx, `SELECT e.retain_until, c.member_id, c.operation_id, c.allocation_key,
 c.template, c.instance, c.binding_version, c.volume
 FROM workspace_retrieval_operation r
 JOIN workspace_member_exit e ON e.operation_id = r.exit_operation_id
 JOIN workspace_close_operation c ON c.operation_id = r.close_operation_id
 WHERE r.operation_id = $1 AND r.execution_status = 'extracted'
 AND r.cleanup_status = 'confirmed' AND r.staging_bytes IS NOT NULL AND r.staging_sha256 IS NOT NULL`, operation).
		Scan(&target.RetainUntil, &target.Released.MemberID, &target.Released.OperationID, &target.Released.Key,
			&target.Released.Template, &target.Released.Instance, &target.Released.BindingVersion, &target.Released.Volume)
	if missing(err) {
		return time.Time{}, errRetrievalConflict
	}
	if err != nil {
		return time.Time{}, err
	}
	ok, err := retrievalStillEligible(ctx, tx, queuedRetrieval{id: operation, workspace: workspace}, target)
	if err != nil {
		return time.Time{}, err
	}
	if !ok {
		return time.Time{}, errRetrievalConflict
	}
	if s.VerifyRetained == nil {
		return time.Time{}, errors.New("retrieval handoff verification unavailable")
	}
	verifyCtx, cancel := context.WithDeadline(ctx, earlier(target.RetainUntil, sessionUntil))
	defer cancel()
	if err := s.VerifyRetained(verifyCtx, target.Released); err != nil {
		if errors.Is(err, environment.ErrRetainedVolumeUnverified) {
			return time.Time{}, errRetrievalConflict
		}
		if !time.Now().Before(sessionUntil) {
			return time.Time{}, auth.ErrMemberRevoked
		}
		if !time.Now().Before(target.RetainUntil) {
			return time.Time{}, errRetrievalConflict
		}
		return time.Time{}, err
	}
	return target.RetainUntil, nil
}
