package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
)

const destructionRequestsPath = "/api/v1/workspaces/{workspaceId}/destruction-requests"

var errDestructionRequestConflict = errors.New("destruction request key already used with a different reason")

type destructionRequest struct {
	ID          string                        `json:"requestId"`
	WorkspaceID string                        `json:"workspaceId"`
	Reason      string                        `json:"reason"`
	Status      string                        `json:"status"`
	CreatedAt   time.Time                     `json:"createdAt"`
	Disposition *destructionRequestConclusion `json:"disposition,omitempty"`
}

// Keep the applicant view restricted to the outcome and the independently
// verified deletion states. Operator audit metadata is projected elsewhere.
type destructionRequestConclusion struct {
	OperationID        string     `json:"operationId"`
	Status             string     `json:"status"`
	OnlineDeletion     string     `json:"onlineDeletion"`
	StorageReclamation string     `json:"storageReclamation"`
	CapacityRecovery   string     `json:"capacityRecovery"`
	BackupState        string     `json:"backupState"`
	BackupRetainUntil  *time.Time `json:"backupRetainUntil,omitempty"`
	BackupDisposedAt   *time.Time `json:"backupDisposedAt,omitempty"`
}

func (s Service) submitDestructionRequest(ctx context.Context, member, workspace, key, reason string) (destructionRequest, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return destructionRequest{}, err
	}
	defer tx.Rollback()
	if err := auth.RequireActiveMember(ctx, tx, member); err != nil {
		return destructionRequest{}, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO workspace_destruction_request
 (workspace_id, applicant_id, idempotency_key, reason)
 SELECT workspace_id, member_id, $3, $4 FROM default_workspace
 WHERE workspace_id = $1 AND member_id = $2
 ON CONFLICT (workspace_id, applicant_id, idempotency_key) DO NOTHING`, workspace, member, key, reason)
	if err != nil {
		return destructionRequest{}, err
	}
	result := destructionRequest{WorkspaceID: workspace, Status: "submitted"}
	err = tx.QueryRowContext(ctx, `SELECT r.request_id, r.reason, r.created_at
 FROM workspace_destruction_request r JOIN default_workspace w USING (workspace_id)
 WHERE r.workspace_id = $1 AND r.applicant_id = $2 AND w.member_id = $2 AND r.idempotency_key = $3`,
		workspace, member, key).Scan(&result.ID, &result.Reason, &result.CreatedAt)
	if err != nil {
		return destructionRequest{}, err
	}
	if result.Reason != reason {
		return destructionRequest{}, errDestructionRequestConflict
	}
	return result, tx.Commit()
}

func (s Service) getDestructionRequest(ctx context.Context, member, workspace, id string) (destructionRequest, error) {
	result := destructionRequest{ID: id, WorkspaceID: workspace, Status: "submitted"}
	operator := s.isOperator(ctx, member)
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	var operationID sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT r.reason, r.created_at, o.operation_id
 FROM workspace_destruction_request r
 LEFT JOIN (workspace_destruction_confirmation c JOIN workspace_destruction_operation o USING (confirmation_id))
 ON c.request_id = r.request_id AND o.workspace_id = r.workspace_id
 WHERE r.workspace_id = $1 AND r.request_id = $2 AND (r.applicant_id = $3 OR $4)`,
		workspace, id, member, operator).Scan(&result.Reason, &result.CreatedAt, &operationID)
	if err != nil {
		return result, err
	}
	if operationID.Valid {
		conclusion, err := readDestruction(ctx, tx, operationID.String)
		if err != nil {
			return result, err
		}
		result.Disposition = &destructionRequestConclusion{
			OperationID: conclusion.ID, Status: conclusion.Status, OnlineDeletion: conclusion.OnlineDeletion,
			StorageReclamation: conclusion.StorageReclamation, CapacityRecovery: conclusion.CapacityRecovery,
			BackupState: conclusion.BackupState, BackupRetainUntil: conclusion.BackupRetainUntil,
			BackupDisposedAt: conclusion.BackupDisposedAt,
		}
	}
	return result, tx.Commit()
}

func (s Service) destructionRequestHandler(member func(*http.Request) (string, bool)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		actor, ok := member(r)
		if !ok || actor == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		workspace := r.PathValue("workspaceId")
		var result destructionRequest
		var err error
		status := http.StatusOK
		if r.Method == http.MethodPost {
			key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
			var input struct{ Reason string }
			decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
			decoder.DisallowUnknownFields()
			if key == "" || len(key) > 255 || len(r.Header.Values("Idempotency-Key")) != 1 ||
				decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF ||
				strings.TrimSpace(input.Reason) == "" || len(input.Reason) > 1024 || strings.ContainsRune(input.Reason, 0) {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			result, err = s.submitDestructionRequest(r.Context(), actor, workspace, key, strings.TrimSpace(input.Reason))
			status = http.StatusCreated
		} else {
			result, err = s.getDestructionRequest(r.Context(), actor, workspace, r.PathValue("requestId"))
		}

		switch {
		case errors.Is(err, auth.ErrMemberRevoked):
			w.WriteHeader(http.StatusUnauthorized)
		case errors.Is(err, errDestructionRequestConflict):
			w.WriteHeader(http.StatusConflict)
		case missing(err):
			http.NotFound(w, r)
		case err != nil:
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			if status == http.StatusCreated {
				w.Header().Set("Location", "/api/v1/workspaces/"+url.PathEscape(workspace)+"/destruction-requests/"+result.ID)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(result)
		}
	})
}
