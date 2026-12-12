package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

var errClosingConflict = errors.New("workspace has a conflicting close operation")

var errCloseUnsupported = errors.New("provider does not support this close operation")

func (s Service) closeCapabilities() *environment.CloseCapabilities {
	if provider, ok := s.Provider.(environment.CloseCapabilityProvider); ok {
		capabilities := provider.CloseCapabilities()
		return &capabilities
	}
	return nil
}

type operation struct {
	ID     string `json:"operationId"`
	Kind   string `json:"kind"`
	Status string `json:"status"`
}

func (s Service) close(ctx context.Context, member, id, key, kind string) (operation, error) {
	var op operation
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return op, err
	}
	defer tx.Rollback()
	if err := auth.RequireActiveMember(ctx, tx, member); err != nil {
		return op, err
	}
	var closing bool
	err = tx.QueryRowContext(ctx, `SELECT closing OR released OR binding_mismatch_at IS NOT NULL FROM default_workspace
 WHERE member_id = $1 AND workspace_id = $2 FOR UPDATE`, member, id).Scan(&closing)
	if err != nil {
		return op, err
	}
	err = tx.QueryRowContext(ctx, `SELECT operation_id, kind, status FROM workspace_close_operation
 WHERE workspace_id = $1 AND idempotency_key = $2`, id, key).Scan(&op.ID, &op.Kind, &op.Status)
	switch {
	case err == nil:
		if op.Kind != kind {
			return op, errClosingConflict
		}
	case !missing(err):
		return op, err
	case !s.supportsClose(kind):
		return op, errCloseUnsupported
	case closing:
		return op, errClosingConflict
	default:
		var keyUsedForOpen bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS (
 SELECT 1 FROM workspace_initial_open_key WHERE workspace_id = $1 AND idempotency_key = $2
 UNION ALL SELECT 1 FROM workspace_reopen_operation WHERE workspace_id = $1 AND idempotency_key = $2
 )`, id, key).Scan(&keyUsedForOpen)
		if err != nil {
			return op, err
		}
		if keyUsedForOpen {
			return op, errClosingConflict
		}
		err = tx.QueryRowContext(ctx, `INSERT INTO workspace_close_operation
 (workspace_id, idempotency_key, kind, member_id, allocation_key, template, instance, binding_version, volume)
 SELECT workspace_id, $2, $3, member_id, allocation_key, template, instance, version, volume
 FROM default_workspace WHERE workspace_id = $1 RETURNING operation_id, kind, status`, id, key, kind).Scan(&op.ID, &op.Kind, &op.Status)
		if err != nil {
			return op, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE default_workspace SET closing = true WHERE workspace_id = $1`, id); err != nil {
			return op, err
		}
	}
	if err := tx.Commit(); err != nil {
		return op, err
	}
	if s.CloseWorkspace != nil && op.Status == "accepted" {
		s.CloseWorkspace(id)
	}
	return op, nil
}

func (s Service) supportsClose(kind string) bool {
	capabilities := s.closeCapabilities()
	return capabilities == nil ||
		(kind == "stop" && capabilities.Stop) ||
		(kind == "release" && capabilities.Release)
}

func (s Service) lifecycleOperation(ctx context.Context, member, opID string) (operation, error) {
	var op operation
	err := s.DB.QueryRowContext(ctx, `SELECT o.operation_id, o.kind, o.status
 FROM workspace_close_operation o JOIN default_workspace w USING (workspace_id)
 WHERE w.member_id = $1 AND o.operation_id = $2
 UNION ALL
 SELECT r.operation_id, 'open', r.status FROM workspace_reopen_operation r JOIN default_workspace w USING (workspace_id)
 WHERE w.member_id = $1 AND r.operation_id = $2`, member, opID).Scan(&op.ID, &op.Kind, &op.Status)
	return op, err
}

func (s Service) closeHandler(kind, operations string, readSession func(*http.Request) (auth.Session, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		session, status := workspaceSession(r, readSession)
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		key := r.Header.Get("Idempotency-Key")
		if len(r.Header.Values("Idempotency-Key")) != 1 || strings.TrimSpace(key) == "" || len(key) > 255 || r.ContentLength != 0 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		op, err := s.close(r.Context(), session.MemberID, r.PathValue("workspaceId"), key, kind)
		switch {
		case errors.Is(err, auth.ErrMemberRevoked):
			w.WriteHeader(http.StatusUnauthorized)
		case missing(err):
			http.NotFound(w, r)
		case errors.Is(err, errCloseUnsupported):
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]string{"code": "provider_operation_unsupported"})
		case errors.Is(err, errClosingConflict):
			w.WriteHeader(http.StatusConflict)
		case err != nil:
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			w.Header().Set("Location", operations+op.ID)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(op)
		}
	}
}
