package main

import (
	"context"
	"database/sql"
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
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/release" && r.Method == http.MethodPost:
			provider.release.Store(true)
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
	server.Config.Handler, err = serverHandler(ctx, cfg, spaces)
	if err != nil {
		server.Close()
		t.Fatal(err)
	}
	handler := server.Config.Handler
	// Replace the first committed receipt to exercise a real same-key replay.
	var lostResponse atomic.Bool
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
		handler.ServeHTTP(w, r)
	})
	server.StartTLS()
	defer server.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		spaces.RunCloseOperations(ctx)
	}()
	defer func() {
		cancel()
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
}
