package server

import (
	"context"
	"database/sql"
	"fmt"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/workspace"
)

const lateExitMember = "exit-browser-late"

type browserExitProvider struct {
	admissionProvider
	upstream        string
	release         atomic.Bool
	stopped         chan environment.StopTarget
	lateVisible     atomic.Bool
	lateUnavailable chan struct{}
	lateRelease     atomic.Bool
	stopUnknown     chan environment.StopTarget
	lateUnknown     chan environment.StopTarget
	lateStopped     chan environment.StopTarget
}

func (p *browserExitProvider) Inspect(ctx context.Context, a environment.Allocation) (environment.Observation, error) {
	if a.MemberID == lateExitMember {
		return environment.Observation{}, fmt.Errorf("DSH never became ready")
	}
	observation, err := p.admissionProvider.Inspect(ctx, a)
	observation.Target = p.upstream
	observation.LaunchToken = "browser-test"
	return observation, err
}

func (p *browserExitProvider) InspectStopBinding(ctx context.Context, a environment.Allocation) (environment.Observation, error) {
	if a.MemberID != lateExitMember {
		return p.Inspect(ctx, a)
	}
	if !p.lateVisible.Load() {
		select {
		case p.lateUnavailable <- struct{}{}:
		default:
		}
		return environment.Observation{}, fmt.Errorf("backend unavailable")
	}
	observation, err := p.admissionProvider.Inspect(ctx, a)
	observation.DSHReady = false
	observation.Target, observation.AppURL = "", ""
	return observation, err
}

func (p *browserExitProvider) Stop(_ context.Context, target environment.StopTarget) (environment.StopState, error) {
	if target.MemberID == lateExitMember {
		if p.lateRelease.Load() {
			select {
			case p.lateStopped <- target:
			default:
			}
			return environment.StopReleased, nil
		}
		select {
		case p.lateUnknown <- target:
		default:
		}
		return environment.StopReleased, fmt.Errorf("stop outcome unknown")
	}
	if !p.release.Load() {
		select {
		case p.stopUnknown <- target:
		default:
		}
		return environment.StopPending, fmt.Errorf("backend unavailable")
	}
	select {
	case p.stopped <- target:
	default:
	}
	return environment.StopReleased, nil
}

type browserRetrievalRunner struct{}

func (browserRetrievalRunner) Retrieve(_ context.Context, target environment.RetrievalTarget, out io.Writer) (environment.RetrievalResult, error) {
	if target.RelativePath != " reports/test.txt" || target.Released.Volume != "test-volume" ||
		target.Released.MemberID != "exit-browser-member" || target.OperationID == "" {
		return environment.RetrievalResult{Cleanup: "not_started"}, fmt.Errorf("unexpected authorized target: %+v", target)
	}
	_, err := io.WriteString(out, "isolated browser retrieval\n")
	return environment.RetrievalResult{JobUID: "browser-retrieval-fixture", Cleanup: "confirmed"}, err
}

func (browserRetrievalRunner) CleanRetrieval(context.Context, environment.RetrievalTarget) (string, error) {
	return "browser-retrieval-fixture", nil
}

// Run against a fresh isolated database. Chromium is included in the fixture via
// playwright-core; BENTO_TEST_CHROMIUM can point to an existing executable.
func TestWorkspaceExitBrowser(t *testing.T) {
	module := os.Getenv("BENTO_TEST_PLAYWRIGHT_MODULE")
	if module == "" {
		t.Skip("set BENTO_TEST_PLAYWRIGHT_MODULE to the absolute playwright-core/index.mjs path")
	}
	dsn := os.Getenv("BENTO_AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("set BENTO_AUTH_TEST_DATABASE_URL to an isolated PostgreSQL database")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	idp := admissionIssuer(t)
	defer idp.Close()
	provider := &browserExitProvider{
		stopped: make(chan environment.StopTarget, 1), lateStopped: make(chan environment.StopTarget, 1),
		stopUnknown: make(chan environment.StopTarget, 1), lateUnknown: make(chan environment.StopTarget, 1),
		lateUnavailable: make(chan struct{}, 1),
	}
	lateOpenReply := make(chan struct{})
	lateOpenAccepted := make(chan struct{})
	disconnected := make(chan struct{}, 1)
	extract := make(chan struct{}, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/late-open-accepted":
			select {
			case <-lateOpenAccepted:
				w.WriteHeader(http.StatusNoContent)
			case <-r.Context().Done():
			}
		case r.URL.Path == "/late-backend-unavailable":
			select {
			case <-provider.lateUnavailable:
				w.WriteHeader(http.StatusNoContent)
			case <-r.Context().Done():
			}
		case r.URL.Path == "/late-reveal" && r.Method == http.MethodPost:
			provider.lateVisible.Store(true)
			close(lateOpenReply)
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/late-release" && r.Method == http.MethodPost:
			provider.lateRelease.Store(true)
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/stop-unknown" || r.URL.Path == "/late-stop-unknown":
			unknown := provider.stopUnknown
			if r.URL.Path == "/late-stop-unknown" {
				unknown = provider.lateUnknown
			}
			select {
			case target := <-unknown:
				_, _ = io.WriteString(w, target.MemberID)
			case <-r.Context().Done():
			}
		case r.URL.Path == "/release" && r.Method == http.MethodPost:
			provider.release.Store(true)
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/extract" && r.Method == http.MethodPost:
			extract <- struct{}{}
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/expire" && r.Method == http.MethodPost:
			_, err := db.ExecContext(r.Context(), `UPDATE workspace_member_exit
 SET retain_until = clock_timestamp() - interval '1 second' WHERE member_id = 'exit-browser-member'`)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/stream":
			_, _ = w.Write([]byte("connected\n"))
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			select {
			case disconnected <- struct{}{}:
			default:
			}
		case r.URL.Query().Get("token") == "browser-test":
			http.SetCookie(w, &http.Cookie{Name: "dsh-auth-test", Value: "test"})
			w.Header().Set("Location", "./")
			w.WriteHeader(http.StatusSeeOther)
		default:
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<h1>Test Workspace</h1>"))
		}
	}))
	defer upstream.Close()
	provider.upstream = upstream.URL

	server := httptest.NewUnstartedServer(nil)
	host := server.Listener.Addr().String()
	cfg := config.Config{
		Origin: "https://" + host, PortalHost: host, Issuer: idp.URL, ClientID: "bento", ClientSecret: "test",
		Members: map[auth.Identity]string{
			{Issuer: idp.URL, Subject: "operator"}: "exit-browser-operator",
			{Issuer: idp.URL, Subject: "member"}:   "exit-browser-member",
			{Issuer: idp.URL, Subject: "late"}:     lateExitMember,
		},
		Operators: map[string]bool{"exit-browser-operator": true}, Retention: time.Hour,
		Kubernetes: config.Kubernetes{AppDomain: "env.test"},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	spaces := &workspace.Service{DB: db, Provider: provider, Template: "test"}
	spaces.Retrier = browserRetrievalRunner{}
	spaces.VerifyRetained = func(_ context.Context, target environment.StopTarget) error {
		if target.MemberID != "exit-browser-member" || target.Volume != "test-volume" || !provider.release.Load() {
			return environment.ErrRetainedVolumeUnverified
		}
		return nil
	}
	server.Config.Handler, err = serverHandler(ctx, cfg, spaces)
	if err != nil {
		server.Close()
		t.Fatal(err)
	}
	handler := server.Config.Handler
	// Replace the first committed receipt to exercise a real same-key replay.
	var lostResponse, lostRetrieval atomic.Bool
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/workspaces/default/open" &&
			r.Header.Get("Idempotency-Key") == "late-first-open" {
			receipt := httptest.NewRecorder()
			handler.ServeHTTP(receipt, r)
			if receipt.Code == http.StatusAccepted {
				close(lateOpenAccepted)
			} else {
				w.WriteHeader(receipt.Code)
				return
			}
			select {
			case <-lateOpenReply:
				for key, values := range receipt.Header() {
					w.Header()[key] = values
				}
				w.WriteHeader(receipt.Code)
				_, _ = w.Write(receipt.Body.Bytes())
			case <-r.Context().Done():
			}
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/ops/members/exit-browser-member/exit" &&
			r.Header.Get("Origin") == cfg.Origin && r.Header.Get("Sec-Fetch-Site") == "same-origin" &&
			r.Header.Get("Idempotency-Key") != "" && lostResponse.CompareAndSwap(false, true) {
			receipt := httptest.NewRecorder()
			handler.ServeHTTP(receipt, r)
			if receipt.Code == http.StatusAccepted {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(receipt.Code)
			return
		}
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/retrievals") &&
			r.Header.Get("Origin") == cfg.Origin && r.Header.Get("Sec-Fetch-Site") == "same-origin" &&
			!lostRetrieval.Load() {
			receipt := httptest.NewRecorder()
			handler.ServeHTTP(receipt, r)
			if receipt.Code == http.StatusAccepted && lostRetrieval.CompareAndSwap(false, true) {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(receipt.Code)
			return
		}
		handler.ServeHTTP(w, r)
	})
	server.StartTLS()
	defer server.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		spaces.RunCloseOperations(ctx)
	}()
	retrievalDone := make(chan struct{})
	go func() {
		defer close(retrievalDone)
		select {
		case <-extract:
			spaces.RunRetrievalOperations(ctx)
		case <-ctx.Done():
		}
	}()
	defer func() {
		cancel()
		<-retrievalDone
		<-done
	}()

	cmd := exec.CommandContext(ctx, "node", "../../../../scripts/acceptance/operations-exit.mjs",
		module, server.URL, idp.URL, upstream.URL)
	output, err := cmd.CombinedOutput()
	t.Logf("%s", output)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-disconnected:
	default:
		t.Fatal("upstream never observed cancellation of the active request")
	}
	var stopped environment.StopTarget
	select {
	case stopped = <-provider.stopped:
	default:
		t.Fatal("close worker never reached the substitute Provider")
	}
	var actor, reason, key, operation, workspaceID, volume string
	err = db.QueryRowContext(ctx, `SELECT e.actor_id, e.reason, e.idempotency_key, e.operation_id, w.workspace_id, w.volume
 FROM workspace_member_exit e JOIN default_workspace w USING (workspace_id) WHERE e.member_id = $1`,
		"exit-browser-member").Scan(&actor, &reason, &key, &operation, &workspaceID, &volume)
	if err != nil || actor != "exit-browser-operator" || reason != "浏览器验收" || key == "" ||
		!strings.Contains(string(output), "operation "+operation+"\n") ||
		workspaceID != stopped.WorkspaceID || volume != "test-volume" || stopped.Volume != volume ||
		stopped.MemberID != "exit-browser-member" || stopped.Instance != "test-instance" || stopped.BindingVersion != "1" {
		t.Fatalf("audit or stop binding mismatch (actor=%q workspace=%q volume=%q target=%+v): %v", actor, workspaceID, volume, stopped, err)
	}
	var retrievalID, ticket, claimant, relativePath, retrievalReason, cleanup string
	err = db.QueryRowContext(ctx, `SELECT operation_id, ticket_id, claimant_verification_ref,
 relative_path, reason, cleanup_status FROM workspace_retrieval_operation WHERE workspace_id = $1`, workspaceID).
		Scan(&retrievalID, &ticket, &claimant, &relativePath, &retrievalReason, &cleanup)
	var accepted, claims int
	if err != nil || ticket != "ORG-123" || claimant != "verified-456" ||
		relativePath != " reports/test.txt" || retrievalReason != "取回验收" || cleanup != "confirmed" ||
		!strings.Contains(string(output), "retrieval "+retrievalID+"\n") {
		t.Fatalf("retrieval audit mismatch (operation=%q, cleanup=%q): %v", retrievalID, cleanup, err)
	}
	err = db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM workspace_retrieval_operation WHERE workspace_id = $1),
 (SELECT count(*) FROM workspace_retrieval_claim WHERE operation_id = $2)`, workspaceID, retrievalID).Scan(&accepted, &claims)
	if err != nil || accepted != 1 || claims != 2 {
		t.Fatalf("unexpected replay counts: accepted=%d claims=%d (%v)", accepted, claims, err)
	}
	select {
	case target := <-provider.lateStopped:
		var original environment.Allocation
		var exitID, closeID, exitVolume string
		err := db.QueryRowContext(ctx, `SELECT e.operation_id, e.close_operation_id, w.workspace_id,
 w.member_id, w.allocation_key, w.template, w.volume
 FROM workspace_member_exit e JOIN default_workspace w USING (workspace_id) WHERE e.member_id = $1`, lateExitMember).
			Scan(&exitID, &closeID, &original.WorkspaceID, &original.MemberID, &original.Key, &original.Template, &exitVolume)
		if err != nil || target.Allocation != original || target.OperationID != closeID ||
			target.Volume != "test-volume" || target.Volume != exitVolume || target.Instance != "test-instance" ||
			target.BindingVersion != "1" || !strings.Contains(string(output), "late operation "+exitID+"\n") {
			t.Fatalf("late stop did not use original exit binding: target=%+v allocation=%+v err=%v", target, original, err)
		}
		allocations := provider.snapshot()
		if len(allocations) != 2 || allocations[1] != original {
			t.Fatalf("expected one initial allocation per member: %+v", allocations)
		}
	default:
		t.Fatal("close worker never confirmed the late binding")
	}
}
