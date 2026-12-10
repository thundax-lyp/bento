package main

import (
	"context"
	"database/sql"
	"fmt"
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

type browserExitProvider struct {
	admissionProvider
	upstream string
	release  atomic.Bool
	stopped  chan environment.StopTarget
}

func (p *browserExitProvider) Inspect(ctx context.Context, a environment.Allocation) (environment.Observation, error) {
	observation, err := p.admissionProvider.Inspect(ctx, a)
	observation.Target = p.upstream
	observation.LaunchToken = "browser-test"
	return observation, err
}

func (p *browserExitProvider) Stop(_ context.Context, target environment.StopTarget) (environment.StopState, error) {
	if !p.release.Load() {
		return environment.StopPending, nil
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
	provider := &browserExitProvider{stopped: make(chan environment.StopTarget, 1)}
	disconnected := make(chan struct{}, 1)
	extract := make(chan struct{}, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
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
	cfg := config{
		origin: "https://" + host, portalHost: host, issuer: idp.URL, clientID: "bento", clientSecret: "test",
		members: map[auth.Identity]string{
			{Issuer: idp.URL, Subject: "operator"}: "exit-browser-operator",
			{Issuer: idp.URL, Subject: "member"}:   "exit-browser-member",
		},
		operators: map[string]bool{"exit-browser-operator": true}, retention: time.Hour,
		kubernetes: environment.Kubernetes{AppDomain: "env.test"},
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
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/ops/members/exit-browser-member/exit" &&
			r.Header.Get("Origin") == cfg.origin && r.Header.Get("Sec-Fetch-Site") == "same-origin" &&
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
			r.Header.Get("Origin") == cfg.origin && r.Header.Get("Sec-Fetch-Site") == "same-origin" &&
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

	cmd := exec.CommandContext(ctx, "node", "../../scripts/acceptance/operations-exit.mjs",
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

}
