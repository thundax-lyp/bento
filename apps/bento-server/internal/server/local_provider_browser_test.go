package server

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/workspace"
)

type localProviderWithLostRelease struct {
	environment.LocalBridge
	lost      atomic.Bool
	mutations atomic.Int64
}

func (p *localProviderWithLostRelease) Stop(ctx context.Context, target environment.StopTarget) (environment.StopState, error) {
	p.mutations.Add(1)
	state, err := p.LocalBridge.Stop(ctx, target)
	if err == nil && state == environment.StopReleased && p.lost.CompareAndSwap(false, true) {
		return environment.StopPending, environment.ErrBackendUnavailable
	}
	return state, err
}

func (p *localProviderWithLostRelease) Ensure(ctx context.Context, a environment.Allocation) error {
	p.mutations.Add(1)
	return p.LocalBridge.Ensure(ctx, a)
}

func (p *localProviderWithLostRelease) Reopen(ctx context.Context, target environment.ReopenTarget) (environment.Observation, error) {
	p.mutations.Add(1)
	return p.LocalBridge.Reopen(ctx, target)
}

func TestLocalProviderPortalReleaseReopen(t *testing.T) {
	socket, module := os.Getenv("BENTO_LOCAL_PROVIDER_SOCKET"), os.Getenv("BENTO_TEST_PLAYWRIGHT_MODULE")
	dsn := os.Getenv("BENTO_AUTH_TEST_DATABASE_URL")
	if socket == "" || module == "" || dsn == "" {
		t.Skip("set BENTO_LOCAL_PROVIDER_SOCKET, BENTO_TEST_PLAYWRIGHT_MODULE and BENTO_AUTH_TEST_DATABASE_URL")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 9*time.Minute)
	defer cancel()
	db, err := sql.Open("postgres", isolationDatabaseDSN(t, dsn))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	issuer := admissionIssuer(t)
	defer issuer.Close()
	portal := httptest.NewUnstartedServer(nil)
	defer portal.Close()
	const host = "portal.env.test"
	embedProxyPort, _ := strconv.Atoi(os.Getenv("BENTO_LOCAL_EMBED_PROXY_PORT"))
	limits := map[string]string{
		"BENTO_AUTH_QUERY_TIMEOUT":                  "10s",
		"BENTO_GATEWAY_AUTH_QUERY_TIMEOUT":          "10s",
		"BENTO_GATEWAY_BINDING_TIMEOUT":             "40s",
		"BENTO_WORKSPACE_INITIAL_PROVISION_TIMEOUT": "35s",
		"BENTO_WORKSPACE_WORKER_TIMEOUT":            "90s",
		"BENTO_WORKSPACE_CLOSE_TIMEOUT":             "55s",
		"BENTO_WORKSPACE_REOPEN_TIMEOUT":            "80s",
	}
	timing, err := config.LoadTiming(func(name string) string { return limits[name] })
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		Timeouts: timing, GatewayTiming: config.GatewayTiming{ExchangeTimeout: 30 * time.Second},
		Origin: "https://" + host, PortalHost: host, Issuer: issuer.URL,
		ClientID: "bento", ClientSecret: "test",
		Operators: map[string]bool{"local-provider-operator": true}, Retention: time.Hour,
		Members: map[auth.Identity]string{
			{Issuer: issuer.URL, Subject: "operator"}: "local-provider-operator",
			{Issuer: issuer.URL, Subject: "admitted"}: "local-provider-alice",
			{Issuer: issuer.URL, Subject: "neighbor"}: "local-provider-bob",
		},
		LocalProviderSocket: socket, LocalEmbedProxyPort: embedProxyPort,
		Kubernetes: config.Kubernetes{
			Template: os.Getenv("BENTO_SANDBOX_TEMPLATE"), AppDomain: "env.test", Port: 3000,
		},
	}
	quota := os.Getenv("BENTO_TEST_PROVIDER_QUOTA") == "1"
	if quota {
		if os.Getenv("BENTO_TEST_PROVIDER_REVOKE") != "1" {
			t.Fatal("quota test needs both Gateway handlers")
		}
		cfg.ConnectionLimit = 6
	}
	provider := &localProviderWithLostRelease{LocalBridge: environment.NewLocalBridge(socket)}
	spaces := &workspace.Service{DB: db, Template: cfg.Kubernetes.Template, Provider: provider}
	portal.Config.Handler, err = serverHandler(ctx, cfg, spaces)
	if err != nil {
		t.Fatal(err)
	}
	go spaces.RunCloseOperations(ctx)
	go spaces.RunReopenOperations(ctx)
	revoke := os.Getenv("BENTO_TEST_PROVIDER_REVOKE") == "1"
	var checked atomic.Bool
	if revoke {
		// The edge routes a second browser to a distinct proxy with its own
		// connection registry. Only the first proxy receives the exit request.
		primary := portal.Config.Handler
		secondary, err := serverHandler(ctx, cfg, &workspace.Service{DB: db, Template: cfg.Kubernetes.Template, Provider: provider})
		if err != nil {
			t.Fatal(err)
		}
		var upgraded atomic.Bool
		portal.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.UserAgent() == "BentoAcceptanceSecondary" {
				if r.URL.Path == "/api/remote.mux" && r.Header.Get("Upgrade") != "" {
					upgraded.Store(true)
				}
				secondary.ServeHTTP(w, r)
				return
			}
			// Member exit schedules its own close. Check the manual release
			// and reopen while the workspace is still active.
			if r.Method == "POST" && r.URL.Path == "/api/v1/ops/members/local-provider-alice/exit" {
				checkLocalReopen(ctx, t, db)
				if quota {
					var n, owners int
					err := db.QueryRowContext(ctx, "SELECT count(*), count(DISTINCT owner_id) FROM gateway_connection_slot WHERE member_id = 'local-provider-alice'").Scan(&n, &owners)
					if err != nil || n != 6 || owners != 2 {
						t.Errorf("connection slots=%d gateway owners=%d err=%v", n, owners, err)
					} else {
						t.Logf("connection slots=%d gateway owners=%d", n, owners)
					}
				}
				checked.Store(true)
			}
			primary.ServeHTTP(w, r)
		})
		defer func() {
			if !upgraded.Load() {
				t.Error("missing secondary Gateway upgrade request")
			}
		}()
	}
	next := portal.Config.Handler
	snapshot := func() string {
		var row string
		err := db.QueryRowContext(ctx, `SELECT json_build_array(member_id,workspace_id,allocation_key,instance,volume,version,closing,released,
 (SELECT count(*) FROM workspace_close_operation),
 (SELECT count(*) FROM workspace_reopen_operation))::text FROM default_workspace WHERE member_id='local-provider-alice'`).Scan(&row)
		if err != nil {
			t.Error(err)
		}
		return row
	}
	portal.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Bento-Test") != "unsupported" {
			next.ServeHTTP(w, r)
			return
		}
		before, calls := snapshot(), provider.mutations.Load()
		next.ServeHTTP(w, r)
		after, delta := snapshot(), provider.mutations.Load()-calls
		t.Logf("path=%s before=%s after=%s provider_mutations=%d", r.URL.Path, before, after, delta)
		if before != after || delta != 0 {
			t.Error("unsupported request changed workspace or called mutating provider method")
		}
	})
	portal.StartTLS()

	cmd := exec.CommandContext(ctx, "node", "../../../../scripts/acceptance/ben-08-local-provider.mjs",
		module, cfg.Origin, portal.Listener.Addr().String(), issuer.URL)
	output, err := cmd.CombinedOutput()
	t.Logf("%s", output)
	if err != nil {
		t.Fatal(err)
	}

	if !provider.lost.Load() {
		t.Fatal("the test did not discard the initial release confirmation")
	}
	if !revoke {
		checkLocalReopen(ctx, t, db)
	} else if !checked.Load() {
		t.Error("missing pre-exit binding check")
	}
}

func checkLocalReopen(ctx context.Context, t *testing.T, db *sql.DB) {
	t.Helper()
	var preserved bool
	var before, after, volume string
	if err := db.QueryRowContext(ctx, `SELECT c.instance <> w.instance AND c.binding_version <> w.version
 AND c.volume = w.volume AND c.member_id = w.member_id AND c.allocation_key = w.allocation_key
 AND c.status = 'succeeded' AND r.status = 'succeeded' AND NOT w.released AND NOT w.closing
 AND (SELECT count(*) FROM workspace_close_operation WHERE workspace_id = w.workspace_id) = 1, c.instance, w.instance, w.volume
 FROM default_workspace w JOIN workspace_close_operation c USING (workspace_id)
 JOIN workspace_reopen_operation r ON r.close_operation_id = c.operation_id
 WHERE w.member_id = 'local-provider-alice'`).Scan(&preserved, &before, &after, &volume); err != nil || !preserved {
		t.Errorf("original binding and replacement instance were not confirmed: %v", err)
		return
	}
	t.Logf("instance_before=%s instance_after=%s volume=%s", before, after, volume)
}
