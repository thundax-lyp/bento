package workspace

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

type summary struct {
	BindingRecovery   string                         `json:"bindingRecovery,omitempty"`
	CloseCapabilities *environment.CloseCapabilities `json:"closeCapabilities,omitempty"`
	WorkspaceID       string                         `json:"workspaceId,omitempty"`
	WorkspaceState    string                         `json:"workspaceState"`
	EnvironmentState  string                         `json:"environmentState"`
	AppURL            string                         `json:"appUrl,omitempty"`
	FailureStage      environment.PreparationFailure `json:"failureStage,omitempty"`
	CloseOperationID  string                         `json:"closeOperationId,omitempty"`
	CloseKind         string                         `json:"closeKind,omitempty"`
	PreparationPhase  string                         `json:"preparationPhase,omitempty"`
	OpenOperationID   string                         `json:"openOperationId,omitempty"`
}

// Register installs the Workspace routes using a validated server-side session.
func (s Service) Register(mux *http.ServeMux, readSession func(*http.Request) (auth.Session, error)) {
	const base = "/api/v1/workspaces/default"
	const operations = "/api/v1/operations/"
	csrf := http.NewCrossOriginProtection()
	handle := func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		session, status := workspaceSession(req, readSession)
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		id, ctx := session.MemberID, req.Context()
		op := req.PathValue("operationId")
		if op != "" {
			if s.isOperator(ctx, id) {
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
			if session.SessionID != "" {
				sessions = append(sessions, session.SessionID)
			}
			accepted, err := s.acceptOpen(ctx, id, key, sessions...)
			switch {
			case errors.Is(err, auth.ErrMemberRevoked):
				w.WriteHeader(http.StatusUnauthorized)
			case allocationPaused(err):
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusServiceUnavailable)
				_ = json.NewEncoder(w).Encode(map[string]string{"code": allocationPausedCode})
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
		if err == nil && op == "" && r.destructionLocked {
			// The old binding stays locked. A restored member sees the first-open
			// action only when the same conditions as the allocation transaction hold.
			var replace bool
			err = s.DB.QueryRowContext(ctx, `SELECT `+replaceDestroyedWorkspace+`
 FROM default_workspace w WHERE w.workspace_id = $1`, r.WorkspaceID).Scan(&replace)
			if err == nil && replace {
				err = sql.ErrNoRows
			}
		}
		var body any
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
			state := summary{CloseCapabilities: s.closeCapabilities(), WorkspaceID: r.WorkspaceID, WorkspaceState: "initializing", EnvironmentState: "provisioning", CloseKind: r.closeKind}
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
			if r.released && r.reopenOperationID != "" {
				state.OpenOperationID, state.PreparationPhase = r.reopenOperationID, "checking_reopen"
			} else if r.released {
				state.EnvironmentState = "released"
			} else if r.closing {
				state.EnvironmentState = "closing"
				state.CloseOperationID = r.closeOperationID
			} else if bindingPending {
				state.EnvironmentState, state.OpenOperationID = "binding_pending_confirmation", r.operationID
			} else if ready {
				state.EnvironmentState, state.AppURL = "ready", binding.AppURL
				if state.CloseCapabilities != nil && !state.CloseCapabilities.Stop {
					state.BindingRecovery = "bound"
					if r.reopened {
						state.BindingRecovery = "reopened"
					}
				}
			} else if r.instance.Valid && checkingRuntime {
				state.EnvironmentState = "backend_unavailable"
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
		default:
			enabled, err := s.allocationEnabled(ctx)
			if err != nil {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			state := summary{CloseCapabilities: s.closeCapabilities(), WorkspaceState: "uninitialized", EnvironmentState: "absent"}
			if !enabled {
				state.EnvironmentState = "allocation_paused"
			}
			body = state
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(body)
	}
	mux.HandleFunc("GET /api/v1/ops/confirmation-cases", s.confirmationCasesHandler(true, readSession))
	mux.HandleFunc("GET /api/v1/workspaces/confirmation-cases", s.confirmationCasesHandler(false, readSession))
	mux.HandleFunc("GET /api/v1/ops/workspaces/{workspaceId}/disposition", s.dispositionHandler)
	mux.Handle("POST /api/v1/ops/disposition-tickets", csrf.Handler(http.HandlerFunc(s.dispositionTicketHandler)))
	mux.Handle("POST /api/v1/ops/members/{memberId}/exit", csrf.Handler(http.HandlerFunc(s.exitHandler)))
	mux.Handle("POST /api/v1/ops/workspaces/{workspaceId}/retrievals", csrf.Handler(http.HandlerFunc(s.retrievalHandler)))
	mux.Handle("POST "+retrievalClaimsPath, csrf.Handler(http.HandlerFunc(s.claimRetrievalHandler)))
	mux.Handle("PUT "+retrievalClaimsPath+"/{claimId}/handoff", csrf.Handler(http.HandlerFunc(s.recordRetrievalHandoffHandler)))
	mux.HandleFunc("GET "+retrievalClaimsPath+"/{claimId}", s.getRetrievalClaimHandler)
	member := func(r *http.Request) (string, bool) {
		session, err := readSession(r)
		return session.MemberID, err == nil
	}
	mux.Handle("POST "+destructionRequestsPath, csrf.Handler(s.destructionRequestHandler(member)))
	mux.Handle("POST "+destructionPath, csrf.Handler(http.HandlerFunc(s.destructionHandler)))
	mux.Handle("POST "+destructionConfirmationsPath, csrf.Handler(http.HandlerFunc(s.destructionConfirmationHandler)))
	mux.Handle("GET "+destructionRequestsPath+"/{requestId}", s.destructionRequestHandler(member))
	mux.HandleFunc("GET "+base, handle)
	mux.Handle("POST "+base+"/open", csrf.Handler(http.HandlerFunc(handle)))
	mux.HandleFunc("GET "+operations+"{operationId}", handle)
	for _, kind := range []string{"stop", "release"} {
		mux.Handle("POST /api/v1/workspaces/{workspaceId}/"+kind, csrf.Handler(s.closeHandler(kind, operations, readSession)))
	}
}

// workspaceSession maps a missing or revoked session to 401 and a failed
// session lookup to a retryable 503, without authorizing either request.
func workspaceSession(r *http.Request, readSession func(*http.Request) (auth.Session, error)) (auth.Session, int) {
	session, err := readSession(r)
	switch {
	case missing(err):
		return auth.Session{}, http.StatusUnauthorized
	case err != nil:
		return auth.Session{}, http.StatusServiceUnavailable
	case session.MemberID == "":
		return auth.Session{}, http.StatusUnauthorized
	default:
		return session, 0
	}
}
