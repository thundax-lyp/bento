package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"time"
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
	OperationID string `json:"operationId"`
	Kind        string `json:"kind"`
	ActorID     string `json:"actorId"`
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
          (d.storage_receipt->>'CompletedAt')::timestamptz)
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

	rows, err := tx.QueryContext(ctx, `SELECT operation_id, kind, actor_id FROM (
 SELECT operation_id, 'exit' AS kind, actor_id, effective_at AS event_at
 FROM workspace_member_exit WHERE workspace_id = $1
 UNION ALL
 SELECT operation_id, 'retrieval', actor_id, accepted_at FROM workspace_retrieval_operation WHERE workspace_id = $1
 UNION ALL
 SELECT operation_id, 'destroy', actor_id, accepted_at FROM workspace_destruction_operation WHERE workspace_id = $1
 ) AS operations ORDER BY event_at, operation_id`, id)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var op dispositionOperation
		if err := rows.Scan(&op.OperationID, &op.Kind, &op.ActorID); err != nil {
			return out, err
		}
		out.Operations = append(out.Operations, op)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func (s Service) dispositionHandler(w http.ResponseWriter, r *http.Request) {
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
