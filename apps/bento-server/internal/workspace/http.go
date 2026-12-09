package workspace

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

type summary struct {
	WorkspaceID      string `json:"workspaceId,omitempty"`
	WorkspaceState   string `json:"workspaceState"`
	EnvironmentState string `json:"environmentState"`
	AppURL           string `json:"appUrl,omitempty"`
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
		var r record
		var err error
		if req.Method == http.MethodPost {
			key := req.Header.Get("Idempotency-Key")
			if len(req.Header.Values("Idempotency-Key")) != 1 ||
				strings.TrimSpace(key) == "" || len(key) > 255 || req.ContentLength != 0 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			reserved, reserveErr := s.reserveReopen(ctx, id, key)
			switch {
			case reserveErr == nil:
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Location", operations+reserved.ID)
				w.WriteHeader(http.StatusAccepted)
				_ = json.NewEncoder(w).Encode(reserved)
				return
			case errors.Is(reserveErr, errReopenConflict):
				w.WriteHeader(http.StatusConflict)
				return
			case !missing(reserveErr):
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			r, err = s.open(ctx, id)
		} else {
			r, err = s.load(ctx, id)
		}
		status, body := http.StatusOK, any(summary{WorkspaceState: "uninitialized", EnvironmentState: "absent"})
		switch {
		case err != nil && !missing(err):
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		case req.Method == http.MethodPost && (r.closing || r.released):
			w.WriteHeader(http.StatusConflict)
			return
		case op != "" && r.operationID != op:
			http.NotFound(w, req)
			return
		case err == nil:
			binding, ready := s.observe(ctx, r)
			if op != "" && !ready && !r.instance.Valid && !r.closing && !r.released {
				// Retry the original allocation after delayed binding or a lost Ensure.
				_ = s.Provider.Ensure(ctx, r.Allocation)
			}
			state := summary{r.WorkspaceID, "initializing", "provisioning", ""}
			if ready || r.instance.Valid {
				state.WorkspaceState = "available"
			}
			if r.released {
				state.EnvironmentState = "released"
			} else if r.closing {
				state.EnvironmentState = "closing"
			} else if ready {
				state.EnvironmentState, state.AppURL = "ready", binding.AppURL
			}
			body = state
			if op != "" || req.Method == http.MethodPost {
				progress := "pending_confirmation"
				if r.instance.Valid || ready {
					progress = "succeeded"
				}
				body = map[string]string{"operationId": r.operationID, "kind": "open", "status": progress}
				if op == "" {
					status = http.StatusAccepted
					w.Header().Set("Location", operations+r.operationID)
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	}
	mux.HandleFunc("GET "+base, handle)
	mux.Handle("POST "+base+"/open", csrf.Handler(http.HandlerFunc(handle)))
	mux.HandleFunc("GET "+operations+"{operationId}", handle)
	for _, kind := range []string{"stop", "release"} {
		mux.Handle("POST /api/v1/workspaces/{workspaceId}/"+kind, csrf.Handler(s.closeHandler(kind, operations, member)))
	}
}
