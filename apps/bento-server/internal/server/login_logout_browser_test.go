package server

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/workspace"
)

const loginFixtureMember = "login-browser-member"

type loginBrowserProvider struct {
	isolationProvider
	target, launchToken, allocationURL, appDomain string
}

func (p *loginBrowserProvider) Ensure(ctx context.Context, allocation environment.Allocation) error {
	body, err := json.Marshal(allocation)
	if err != nil {
		return err
	}
	endpoint := p.allocationURL
	if endpoint == "" {
		endpoint = p.target + "/allocation"
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		return fmt.Errorf("record fixture allocation: HTTP %d", response.StatusCode)
	}
	return nil
}

func (p *loginBrowserProvider) Inspect(ctx context.Context, allocation environment.Allocation) (environment.Observation, error) {
	if p.allocationURL != "" {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, p.allocationURL+"/"+allocation.WorkspaceID, nil)
		if err != nil {
			return environment.Observation{}, err
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			return environment.Observation{}, err
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusNoContent {
			return environment.Observation{}, nil
		}
	}
	observation, err := p.isolationProvider.Inspect(ctx, allocation)
	observation.Target = p.target
	if p.appDomain != "" {
		observation.AppURL = "https://" + allocation.WorkspaceID + "." + p.appDomain
	}
	observation.LaunchToken = p.launchToken
	return observation, err
}

// Use the real Gateway ticket exchange and authorization in front of a private
// test backend. Read a file from disk through that Gateway after every login.
func loginFixtureWorkspace(t *testing.T, record *admissionProvider) *httptest.Server {
	t.Helper()
	const fileName = "login-fixture.txt"
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, fileName), []byte("original Workspace file\n"), 0600); err != nil {
		t.Fatal(err)
	}
	files := http.FileServer(http.Dir(dir))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/" && r.URL.Query().Get("token") == "launch-test":
			http.SetCookie(w, &http.Cookie{Name: "dsh-auth-login-test", Value: "fixture"})
			w.Header().Set("Location", "./")
			w.WriteHeader(http.StatusSeeOther)
		case r.URL.Path == "/":
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, `<h1>Test Workspace</h1><a href="/login-fixture.txt">Read test file</a>`)
		case r.URL.Path == "/allocation" && r.Method == http.MethodPost:
			var allocation environment.Allocation
			if err := json.NewDecoder(r.Body).Decode(&allocation); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if err := record.Ensure(r.Context(), allocation); err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/"+fileName:
			files.ServeHTTP(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestPortalLoginLogoutAcrossReplicasBrowser(t *testing.T) {
	module := os.Getenv("BENTO_TEST_PLAYWRIGHT_MODULE")
	if module == "" {
		t.Skip("set BENTO_TEST_PLAYWRIGHT_MODULE to the absolute playwright-core/index.mjs path")
	}
	dsn := os.Getenv("BENTO_AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("set BENTO_AUTH_TEST_DATABASE_URL to an isolated PostgreSQL database")
	}
	dsn = isolationDatabaseDSN(t, dsn)
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	idp, _ := admissionIssuerWithFaults(t, func(w http.ResponseWriter, r *http.Request) bool {
		subject, err := r.Cookie("test_subject")
		if r.URL.Path != "/authorize" || err != nil || subject.Value != "logout-pause" {
			return false
		}
		_, _ = io.WriteString(w, "Signed out")
		return true
	})
	t.Cleanup(idp.Close)
	record := &admissionProvider{}
	upstream := loginFixtureWorkspace(t, record)
	portal := httptest.NewUnstartedServer(nil)
	t.Cleanup(portal.Close)
	origin := "https://" + portal.Listener.Addr().String()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	replicaConfig := loginReplicaConfig{DSN: dsn, Origin: origin, Issuer: idp.URL, Target: upstream.URL, LaunchToken: "launch-test"}
	replicas := [2]http.Handler{
		startLoginReplica(t, ctx, replicaConfig),
		startLoginReplica(t, ctx, replicaConfig),
	}
	portal.Config.Handler = roundRobinReplicas(replicas)
	portal.StartTLS()

	cmd := exec.CommandContext(ctx, "node", "../../../../scripts/acceptance/ben-01-01-login.mjs", module, portal.URL, idp.URL)
	output, err := cmd.CombinedOutput()
	t.Logf("%s", output)
	if err != nil {
		t.Fatal(err)
	}

	var issuer, subject, member, workspaceID string
	var sessions, bindings int
	err = db.QueryRowContext(ctx, `
		SELECT a.issuer, a.subject, w.member_id, w.workspace_id,
			(SELECT count(*) FROM bento_login_sessions WHERE member_id = w.member_id),
			(SELECT count(*) FROM default_workspace)
		FROM default_workspace w JOIN bento_member_admissions a USING (member_id)`).Scan(
		&issuer, &subject, &member, &workspaceID, &sessions, &bindings)
	if err != nil {
		t.Fatal(err)
	}
	allocations := record.snapshot()
	if issuer != idp.URL || subject != "admitted" || member != loginFixtureMember ||
		sessions != 2 || bindings != 1 || len(allocations) != 1 ||
		allocations[0].MemberID != member || allocations[0].WorkspaceID != workspaceID {
		t.Fatalf("unexpected identity, session or Workspace binding (sessions=%d, bindings=%d, allocations=%d)",
			sessions, bindings, len(allocations))
	}
	t.Log("PostgreSQL confirmed one admitted identity, one Workspace allocation and two active sessions")
}

func roundRobinReplicas(replicas [2]http.Handler) http.Handler {
	var sequence atomic.Uint64
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		index := (sequence.Add(1) - 1) % uint64(len(replicas))
		w.Header().Set("X-Test-Replica", strconv.FormatUint(index, 10))
		replicas[index].ServeHTTP(w, r)
	})
}

// Subprocesses exercise independent Bento process state and PostgreSQL pools.
// The settings travel on stdin so no DSN is written to the test log or command arguments.
type loginReplicaConfig struct {
	DSN, Origin, Issuer, Target, LaunchToken string
	AllocationURL, Replica, AppDomain        string
}

func startLoginReplica(t *testing.T, ctx context.Context, cfg loginReplicaConfig) http.Handler {
	t.Helper()
	address, _ := startBrowserProcess(t, ctx, "TestPortalLoginReplicaProcess", "BENTO_LOGIN_TEST_REPLICA", cfg)
	return httputil.NewSingleHostReverseProxy(&url.URL{Scheme: "http", Host: address})
}

func startBrowserProcess(t *testing.T, ctx context.Context, test, marker string, cfg any) (string, *os.Process) {
	t.Helper()
	address, cmd := startBrowserCommand(t, ctx, test, marker, cfg)
	return address, cmd.Process
}

func startBrowserCommand(t *testing.T, ctx context.Context, test, marker string, cfg any) (string, *exec.Cmd) {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	settings, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, executable, "-test.run=^"+test+"$")
	cmd.Env = append(os.Environ(), marker+"=1")
	cmd.Stdin = bytes.NewReader(settings)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})

	output := bufio.NewScanner(stdout)
	if !output.Scan() {
		t.Fatal("Bento replica exited before reporting readiness")
	}
	address, ok := strings.CutPrefix(output.Text(), "ready ")
	if !ok {
		t.Fatal("Bento replica failed to start")
	}
	return address, cmd
}

func TestPortalLoginReplicaProcess(t *testing.T) {
	if os.Getenv("BENTO_LOGIN_TEST_REPLICA") != "1" {
		t.Skip("started by the login browser test")
	}
	var settings loginReplicaConfig
	if err := json.NewDecoder(os.Stdin).Decode(&settings); err != nil {
		t.Fatal("decode replica settings")
	}
	db, err := sql.Open("postgres", settings.DSN)
	if err != nil {
		t.Fatal("open replica database")
	}
	defer db.Close()
	host, _ := strings.CutPrefix(settings.Origin, "https://")
	if settings.AppDomain == "" {
		settings.AppDomain = "env.test"
	}
	cfg := config.Config{
		Origin: settings.Origin, PortalHost: host, Issuer: settings.Issuer, ClientID: "bento", ClientSecret: "test",
		Members:   map[auth.Identity]string{{Issuer: settings.Issuer, Subject: "admitted"}: loginFixtureMember},
		Retention: time.Hour, Kubernetes: config.Kubernetes{AppDomain: settings.AppDomain},
	}
	if settings.AllocationURL != "" {
		cfg.Members[auth.Identity{Issuer: settings.Issuer, Subject: "waiting"}] = failoverWaitingMember
	}
	spaces := &workspace.Service{DB: db, Provider: &loginBrowserProvider{
		target: settings.Target, appDomain: settings.AppDomain, launchToken: settings.LaunchToken, allocationURL: settings.AllocationURL,
	}, Template: "test"}
	handler, err := serverHandler(t.Context(), cfg, spaces)
	if err != nil {
		t.Fatal("initialize Bento replica")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	fmt.Fprintln(os.Stdout, "ready", listener.Addr())
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if settings.Replica != "" {
			w.Header().Set("X-Test-Replica", settings.Replica)
		}
		handler.ServeHTTP(w, r)
	}), ReadHeaderTimeout: 5 * time.Second}
	if err := server.Serve(listener); err != nil {
		t.Fatal(err)
	}
}
