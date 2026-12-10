package workspace

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

type summary struct {
	WorkspaceID      string                         `json:"workspaceId,omitempty"`
	WorkspaceState   string                         `json:"workspaceState"`
	EnvironmentState string                         `json:"environmentState"`
	AppURL           string                         `json:"appUrl,omitempty"`
	FailureStage     environment.PreparationFailure `json:"failureStage,omitempty"`
	CloseOperationID string                         `json:"closeOperationId,omitempty"`
	CloseKind        string                         `json:"closeKind,omitempty"`
	PreparationPhase string                         `json:"preparationPhase,omitempty"`
	OpenOperationID  string                         `json:"openOperationId,omitempty"`
}

// Register installs the Workspace routes. member resolves a validated server-side session.
func (s Service) Register(mux *http.ServeMux, member func(*http.Request) (string, bool)) {
	const base = "/api/v1/workspaces/default"
	const operations = "/api/v1/operations/"
	csrf := http.NewCrossOriginProtection()
	handle := func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		id, ok := member(req)
		if !ok || id == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		ctx := req.Context()
		op := req.PathValue("operationId")
		if op != "" {
			if s.Operators[id] {
				destroyed, err := s.getDestruction(ctx, op)
				if !missing(err) {
					if err != nil {
						w.WriteHeader(http.StatusServiceUnavailable)
					} else {
						writeDestruction(w, http.StatusOK, destroyed)
					}
					return
				}
				exited, err := s.getExit(ctx, op)
				if !missing(err) {
					if err != nil {
						w.WriteHeader(http.StatusServiceUnavailable)
					} else {
						writeExit(w, http.StatusOK, exited)
					}
					return
				}
				retrieval, err := s.getRetrieval(ctx, op)
				if !missing(err) {
					if err != nil {
						w.WriteHeader(http.StatusServiceUnavailable)
					} else {
						writeRetrieval(w, http.StatusOK, retrieval)
					}
					return
				}
			}
			closed, err := s.lifecycleOperation(ctx, id, op)
			if err == nil {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(closed)
				return
			}
			if !missing(err) {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
		}
		if req.Method == http.MethodPost {
			key := req.Header.Get("Idempotency-Key")
			if len(req.Header.Values("Idempotency-Key")) != 1 ||
				strings.TrimSpace(key) == "" || len(key) > 255 || req.ContentLength != 0 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			var sessions []string
			if s.ExitSession != nil {
				session, ok := s.ExitSession(req)
				if !ok || session.MemberID != id {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				sessions = append(sessions, session.SessionID)
			}
			accepted, err := s.acceptOpen(ctx, id, key, sessions...)
			switch {
			case errors.Is(err, auth.ErrMemberRevoked):
				w.WriteHeader(http.StatusUnauthorized)
			case errors.Is(err, errReopenConflict):
				w.WriteHeader(http.StatusConflict)
			case err != nil:
				w.WriteHeader(http.StatusServiceUnavailable)
			default:
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Location", operations+accepted.ID)
				w.WriteHeader(http.StatusAccepted)
				_ = json.NewEncoder(w).Encode(accepted)
			}
			return
		}
		r, err := s.load(ctx, id)
		body := any(summary{WorkspaceState: "uninitialized", EnvironmentState: "absent"})
		switch {
		case err != nil && !missing(err):
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		case op != "" && r.operationID != op:
			http.NotFound(w, req)
			return
		case err == nil:
			binding, ready, stage, checkingRuntime, bindingPending := s.inspect(ctx, r)
			initializing := !bindingPending && !ready && !r.instance.Valid && !r.closing && !r.released && !r.destructionLocked
			if op != "" && initializing && stage == "" {
				// Retry the original allocation after delayed binding or a lost Ensure.
				stage = s.ensureInitial(ctx, r.Allocation)
			}
			state := summary{WorkspaceID: r.WorkspaceID, WorkspaceState: "initializing", EnvironmentState: "provisioning", CloseKind: r.closeKind}
			if initializing {
				state.OpenOperationID = r.operationID
				if stage != "" {
					state.EnvironmentState, state.FailureStage = "preparation_failed", stage
				} else if checkingRuntime {
					state.PreparationPhase = "checking_runtime"
				}
			}
			if ready || r.instance.Valid {
				state.WorkspaceState = "available"
			}
			if r.released {
				state.EnvironmentState = "released"
			} else if r.closing {
				state.EnvironmentState = "closing"
				state.CloseOperationID = r.closeOperationID
			} else if bindingPending {
				state.EnvironmentState, state.OpenOperationID = "binding_pending_confirmation", r.operationID
			} else if ready {
				state.EnvironmentState, state.AppURL = "ready", binding.AppURL
			}
			if r.destructionLocked {
				state.WorkspaceState = "destruction_locked"
			}
			body = state
			if op != "" {
				progress := "pending_confirmation"
				if !bindingPending && (r.instance.Valid || ready) {
					progress = "succeeded"
				}
				result := map[string]string{"operationId": r.operationID, "kind": "open", "status": progress}
				if bindingPending {
					result["preparationPhase"] = "checking_binding"
				} else if state.FailureStage != "" {
					result["status"], result["failureStage"] = "preparation_failed", string(state.FailureStage)
				} else if state.PreparationPhase != "" {
					result["preparationPhase"] = state.PreparationPhase
				}
				body = result
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(body)
	}
	mux.HandleFunc("GET /api/v1/ops/workspaces/{workspaceId}/disposition", s.dispositionHandler)
	mux.Handle("POST /api/v1/ops/members/{memberId}/exit", csrf.Handler(http.HandlerFunc(s.exitHandler)))
	mux.Handle("POST /api/v1/ops/workspaces/{workspaceId}/retrievals", csrf.Handler(http.HandlerFunc(s.retrievalHandler)))
	mux.Handle("POST "+retrievalClaimsPath, csrf.Handler(http.HandlerFunc(s.claimRetrievalHandler)))
	mux.HandleFunc("GET "+retrievalClaimsPath+"/{claimId}", s.getRetrievalClaimHandler)
	mux.Handle("POST "+destructionRequestsPath, csrf.Handler(s.destructionRequestHandler(member)))
	mux.Handle("POST "+destructionPath, csrf.Handler(http.HandlerFunc(s.destructionHandler)))
	mux.Handle("POST "+destructionConfirmationsPath, csrf.Handler(http.HandlerFunc(s.destructionConfirmationHandler)))
	mux.Handle("GET "+destructionRequestsPath+"/{requestId}", s.destructionRequestHandler(member))
	mux.HandleFunc("GET "+base, handle)
	mux.Handle("POST "+base+"/open", csrf.Handler(http.HandlerFunc(handle)))
	mux.HandleFunc("GET "+operations+"{operationId}", handle)
	for _, kind := range []string{"stop", "release"} {
		mux.Handle("POST /api/v1/workspaces/{workspaceId}/"+kind, csrf.Handler(s.closeHandler(kind, operations, member)))
	}
}
