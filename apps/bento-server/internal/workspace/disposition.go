package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"
)

type operationReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type dispositionBinding struct {
	Status         string `json:"status"`
	Template       string `json:"template"`
	Volume         string `json:"volume,omitempty"`
	Instance       string `json:"instance,omitempty"`
	BindingVersion string `json:"bindingVersion,omitempty"`
}

type dispositionOperation struct {
	OperationID     string                         `json:"operationId"`
	Kind            string                         `json:"kind"`
	ActorID         string                         `json:"actorId"`
	Reason          string                         `json:"reason"`
	AcceptedAt      time.Time                      `json:"acceptedAt"`
	ExitOperationID *string                        `json:"exitOperationId,omitempty"`
	Authorization   *destructionAuditAuthorization `json:"authorization,omitempty"`
	Claims          []dispositionClaim             `json:"claims,omitempty"`
}

type destructionAuditAuthorization struct {
	RequestID    string    `json:"requestId"`
	ActorID      string    `json:"actorId"`
	AuthorizedAt time.Time `json:"authorizedAt"`
	Scope        string    `json:"scope"`
	BackupPolicy string    `json:"backupPolicy"`
}

type dispositionClaim struct {
	ID      string `json:"claimId"`
	Outcome string `json:"outcome"`
}

type disposition struct {
	WorkspaceID    string                 `json:"workspaceId"`
	MemberID       string                 `json:"memberId"`
	WorkspaceState string                 `json:"workspaceState"`
	Binding        dispositionBinding     `json:"binding"`
	Exit           *exitResult            `json:"exit,omitempty"`
	Destruction    *destructionResult     `json:"destruction,omitempty"`
	LastObservedAt *time.Time             `json:"lastObservedAt"`
	Operations     []dispositionOperation `json:"operations"`
}

func (s Service) readDisposition(ctx context.Context, id string) (disposition, error) {
	out := disposition{WorkspaceID: id, Operations: []dispositionOperation{}}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()

	var closing, released, bindingPending bool
	var exitID, destroyID sql.NullString
	b := &out.Binding
	err = tx.QueryRowContext(ctx, `SELECT w.member_id, w.template, COALESCE(w.volume, ''),
 COALESCE(w.instance, ''), COALESCE(w.version, ''), w.closing, w.released, w.binding_mismatch_at IS NOT NULL,
 e.operation_id, d.operation_id,
 GREATEST(w.binding_mismatch_at, c.write_release_confirmed_at, d.online_deleted_at,
          (d.storage_receipt->>'CompletedAt')::timestamptz, (d.capacity_receipt->>'ObservedAt')::timestamptz)
 FROM default_workspace w
 LEFT JOIN workspace_member_exit e ON e.workspace_id = w.workspace_id AND e.resumed_at IS NULL
 LEFT JOIN workspace_close_operation c ON c.operation_id = e.close_operation_id
 AND c.workspace_id = w.workspace_id AND c.status = 'succeeded'
 AND (c.member_id, c.allocation_key, c.template, c.instance, c.binding_version, c.volume)
   = (w.member_id, w.allocation_key, w.template, w.instance, w.version, w.volume)
 LEFT JOIN workspace_destruction_operation d ON d.workspace_id = w.workspace_id
 WHERE w.workspace_id = $1`, id).Scan(&out.MemberID, &b.Template, &b.Volume, &b.Instance,
		&b.BindingVersion, &closing, &released, &bindingPending, &exitID, &destroyID, &out.LastObservedAt)
	if err != nil {
		return out, err
	}
	b.Status = "pending_confirmation"
	out.WorkspaceState = "initializing"
	if b.Volume != "" && b.Instance != "" && b.BindingVersion != "" {
		b.Status = "recorded"
		out.WorkspaceState = "available"
	}
	if bindingPending {
		b.Status = "pending_confirmation"
	}
	if closing {
		out.WorkspaceState = "closing"
	} else if released {
		out.WorkspaceState = "released"
	}
	if exitID.Valid {
		result, err := readExit(ctx, tx, exitID.String)
		if err != nil {
			return out, err
		}
		out.Exit = &result
		out.WorkspaceState = result.WorkspaceState
	}
	if destroyID.Valid {
		result, err := readDestruction(ctx, tx, destroyID.String)
		if err != nil {
			return out, err
		}
		out.Destruction = &result
		out.WorkspaceState = result.WorkspaceState
	}

	out.Operations, err = readDispositionOperations(ctx, tx, id)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func readDispositionOperations(ctx context.Context, tx *sql.Tx, id string) ([]dispositionOperation, error) {
	rows, err := tx.QueryContext(ctx, `SELECT op.operation_id, op.kind, op.actor_id, op.reason, op.event_at,
 op.exit_id, d.request_id, d.actor_id, d.created_at, d.scope, d.backup_policy
 FROM (
 SELECT operation_id, 'exit' AS kind, actor_id, reason, effective_at AS event_at,
 NULL::text AS exit_id, NULL::text AS confirmation_id
 FROM workspace_member_exit WHERE workspace_id = $1
 UNION ALL
 SELECT operation_id, 'retrieval', actor_id, reason, accepted_at, exit_operation_id, NULL
 FROM workspace_retrieval_operation WHERE workspace_id = $1
 UNION ALL
 SELECT operation_id, 'destroy', actor_id, reason, accepted_at, NULL, confirmation_id
 FROM workspace_destruction_operation WHERE workspace_id = $1
 ) op LEFT JOIN workspace_destruction_confirmation d USING (confirmation_id)
 ORDER BY op.event_at, op.operation_id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	operations := []dispositionOperation{}
	retrievals := map[string]int{}
	for rows.Next() {
		var op dispositionOperation
		var request, confirmer, scope, policy sql.NullString
		var authorized sql.NullTime
		if err := rows.Scan(&op.OperationID, &op.Kind, &op.ActorID, &op.Reason, &op.AcceptedAt,
			&op.ExitOperationID, &request, &confirmer, &authorized, &scope, &policy); err != nil {
			return nil, err
		}
		if request.Valid {
			op.Authorization = &destructionAuditAuthorization{request.String, confirmer.String, authorized.Time, scope.String, policy.String}
		}
		if op.Kind == "retrieval" {
			retrievals[op.OperationID] = len(operations)
		}
		operations = append(operations, op)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(retrievals) == 0 {
		return operations, nil
	}

	claims, err := tx.QueryContext(ctx, `SELECT c.operation_id, c.claim_id, c.outcome
 FROM workspace_retrieval_claim c JOIN workspace_retrieval_operation r USING (operation_id)
 WHERE r.workspace_id = $1 ORDER BY c.requested_at, c.claim_id`, id)
	if err != nil {
		return nil, err
	}
	defer claims.Close()
	for claims.Next() {
		var opID string
		var claim dispositionClaim
		if err := claims.Scan(&opID, &claim.ID, &claim.Outcome); err != nil {
			return nil, err
		}
		op := &operations[retrievals[opID]]
		op.Claims = append(op.Claims, claim)
	}
	return operations, claims.Err()
}

func (s Service) dispositionHandler(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.claimOperator(w, r); !ok {
		return
	}
	result, err := s.readDisposition(r.Context(), r.PathValue("workspaceId"))
	switch {
	case missing(err):
		http.NotFound(w, r)
	case err != nil:
		w.WriteHeader(http.StatusServiceUnavailable)
	default:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(result)
	}
}

// dispositionTicketHandler resolves an organization reference to original
// operations. The ticket itself and its verification material are never echoed.
func (s Service) dispositionTicketHandler(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.claimOperator(w, r); !ok {
		return
	}
	var input struct {
		TicketID string `json:"ticketId"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	ticket := strings.TrimSpace(input.TicketID)
	if ticket == "" || len(ticket) > 1024 || strings.ContainsFunc(ticket, unicode.IsControl) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	rows, err := s.DB.QueryContext(r.Context(), `SELECT workspace_id, operation_id
 FROM workspace_retrieval_operation WHERE ticket_id = $1 ORDER BY accepted_at, operation_id`, ticket)
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	defer rows.Close()
	type match struct {
		WorkspaceID string `json:"workspaceId"`
		OperationID string `json:"operationId"`
	}
	matches := []match{}
	for rows.Next() {
		var result match
		if err := rows.Scan(&result.WorkspaceID, &result.OperationID); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		matches = append(matches, result)
	}
	if rows.Err() != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(matches)
}
