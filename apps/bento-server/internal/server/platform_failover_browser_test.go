package server

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"sync"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

const failoverWaitingMember = "failover-waiting-member"

type failoverBackend struct {
	mu      sync.Mutex
	objects map[string]environment.Allocation
	calls   map[string]int
	started chan environment.Allocation
	ready   bool
}

func (b *failoverBackend) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var allocation environment.Allocation
	if r.Method == http.MethodPost && json.NewDecoder(r.Body).Decode(&allocation) != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	b.mu.Lock()
	switch r.Method {
	case http.MethodGet:
		a, exists := b.objects[r.PathValue("workspace")]
		ready := exists && (a.MemberID != failoverWaitingMember || b.ready)
		b.mu.Unlock()
		if !ready {
			w.WriteHeader(http.StatusNotFound)
			return
		}
	case http.MethodPost:
		old, exists := b.objects[allocation.WorkspaceID]
		if exists && old != allocation {
			b.mu.Unlock()
			w.WriteHeader(http.StatusConflict)
			return
		}
		b.objects[allocation.WorkspaceID] = allocation
		b.calls[allocation.WorkspaceID]++
		block := !exists && allocation.MemberID == failoverWaitingMember
		b.mu.Unlock()
		if block {
			// Persist the controlled instance, then lose the first Ensure response.
			b.started <- allocation
			<-r.Context().Done()
			return
		}
	default:
		b.mu.Unlock()
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// The local balancers choose a reachable process for new requests. They do not
// replay a request after handing it to an upstream.
func failoverProxy(addresses ...string) http.Handler {
	proxies := make([]*httputil.ReverseProxy, len(addresses))
	for i, address := range addresses {
		proxies[i] = httputil.NewSingleHostReverseProxy(&url.URL{Scheme: "http", Host: address})
		proxies[i].ErrorHandler = func(w http.ResponseWriter, _ *http.Request, _ error) {
			w.WriteHeader(http.StatusBadGateway)
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for i, address := range addresses {
			conn, err := (&net.Dialer{Timeout: 250 * time.Millisecond}).DialContext(r.Context(), "tcp", address)
			if err == nil {
				conn.Close()
				proxies[i].ServeHTTP(w, r)
				return
			}
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	})
}

type failoverIngressConfig struct {
	Name     string
	Replicas []string
}

func TestPlatformFailoverIngressProcess(t *testing.T) {
	if os.Getenv("BENTO_FAILOVER_TEST_INGRESS") != "1" {
		t.Skip("started by the platform failover browser test")
	}
	var settings failoverIngressConfig
	if err := json.NewDecoder(os.Stdin).Decode(&settings); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	proxy := failoverProxy(settings.Replicas...)
	server := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Test-Ingress", settings.Name)
		proxy.ServeHTTP(w, r)
	})}
	fmt.Fprintln(os.Stdout, "ready", listener.Addr())
	t.Fatal(server.Serve(listener))
}

func TestPlatformFailoverBrowser(t *testing.T) {
	module := os.Getenv("BENTO_TEST_PLAYWRIGHT_MODULE")
	dsn := os.Getenv("BENTO_AUTH_TEST_DATABASE_URL")
	if module == "" || dsn == "" {
		t.Skip("set BENTO_TEST_PLAYWRIGHT_MODULE and BENTO_AUTH_TEST_DATABASE_URL for isolated acceptance")
	}
	for _, fault := range []string{"replica", "ingress"} {
		t.Run(fault, func(t *testing.T) { runPlatformFailover(t, module, dsn, fault) })
	}
}

func runPlatformFailover(t *testing.T, module, dsn, fault string) {
	t.Helper()
	dsn = isolationDatabaseDSN(t, dsn)
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	t.Cleanup(cancel)

	idp, _ := admissionIssuerWithFaults(t, nil)
	t.Cleanup(idp.Close)
	upstream := loginFixtureWorkspace(t, &admissionProvider{})
	backend := &failoverBackend{
		objects: make(map[string]environment.Allocation),
		calls:   make(map[string]int), started: make(chan environment.Allocation, 1),
	}
	mux := http.NewServeMux()
	mux.Handle("/allocation", backend)
	mux.Handle("/allocation/{workspace}", backend)
	provider := httptest.NewServer(mux)
	t.Cleanup(provider.Close)
	portal := httptest.NewUnstartedServer(nil)
	t.Cleanup(portal.Close)
	origin := "https://" + portal.Listener.Addr().String()

	cfg := loginReplicaConfig{
		DSN: dsn, Origin: origin, Issuer: idp.URL, Target: upstream.URL,
		LaunchToken: "launch-test", AllocationURL: provider.URL + "/allocation", Replica: "0",
	}
	primary, replica := startBrowserProcess(t, ctx, "TestPortalLoginReplicaProcess", "BENTO_LOGIN_TEST_REPLICA", cfg)
	cfg.Replica = "1"
	secondary, _ := startBrowserProcess(t, ctx, "TestPortalLoginReplicaProcess", "BENTO_LOGIN_TEST_REPLICA", cfg)
	front, ingress := startBrowserProcess(t, ctx, "TestPlatformFailoverIngressProcess", "BENTO_FAILOVER_TEST_INGRESS",
		failoverIngressConfig{Name: "0", Replicas: []string{primary, secondary}})
	backup, _ := startBrowserProcess(t, ctx, "TestPlatformFailoverIngressProcess", "BENTO_FAILOVER_TEST_INGRESS",
		failoverIngressConfig{Name: "1", Replicas: []string{secondary, primary}})
	portal.Config.Handler = failoverProxy(front, backup)
	portal.StartTLS()

	victim, address := replica, primary
	if fault == "ingress" {
		victim, address = ingress, front
	}
	started, operation := startFailoverControl(t, ctx, db, mux, backend, victim, address)
	spki := sha256.Sum256(portal.Certificate().RawSubjectPublicKeyInfo)
	cmd := exec.CommandContext(ctx, "node", "../../../../scripts/acceptance/ben-06-02-failover.mjs",
		module, origin, idp.URL, provider.URL, fault, base64.StdEncoding.EncodeToString(spki[:]))
	output, err := cmd.CombinedOutput()
	t.Logf("%s", output)
	if err != nil {
		t.Fatal(err)
	}

	a := <-started
	var workspaceID, operationID, instance, volume string
	var bound, total int
	if err := db.QueryRowContext(ctx, `SELECT workspace_id, operation_id, instance, volume,
 (SELECT count(instance) FROM default_workspace), (SELECT count(*) FROM default_workspace)
 FROM default_workspace WHERE member_id = $1`, failoverWaitingMember).
		Scan(&workspaceID, &operationID, &instance, &volume, &bound, &total); err != nil {
		t.Fatal(err)
	}
	backend.mu.Lock()
	defer backend.mu.Unlock()
	untouched := front
	if fault == "ingress" {
		untouched = primary
	}
	conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "tcp", untouched)
	if err != nil {
		t.Fatal("the process outside the injected fault is unavailable:", err)
	}
	conn.Close()
	if workspaceID != a.WorkspaceID || operationID != <-operation ||
		instance != "instance-"+workspaceID || volume != "volume-"+workspaceID ||
		bound != 2 || total != 2 || len(backend.objects) != 2 || backend.calls[workspaceID] < 2 {
		t.Fatalf("binding or controlled instance count changed: bound=%d total=%d instances=%d calls=%d",
			bound, total, len(backend.objects), backend.calls[workspaceID])
	}
	t.Logf("Workspace %s volume %s instance %s, bound rows 1→2, controlled instances 2→2, %d Ensure calls for recovered operation",
		workspaceID, volume, instance, backend.calls[workspaceID])
}

type failoverStart struct {
	OperationID string    `json:"operationId"`
	At          time.Time `json:"at"`
	PID         int       `json:"pid"`
}

func startFailoverControl(t *testing.T, ctx context.Context, db *sql.DB, mux *http.ServeMux, backend *failoverBackend,
	victim *os.Process, address string) (<-chan environment.Allocation, <-chan string) {
	t.Helper()
	started, operation := make(chan environment.Allocation, 1), make(chan string, 1)
	mux.HandleFunc("POST /fault", func(w http.ResponseWriter, r *http.Request) {
		select {
		case a := <-backend.started:
			var op string
			var bound, total int
			err := db.QueryRowContext(r.Context(), `SELECT operation_id,
 (SELECT count(instance) FROM default_workspace), (SELECT count(*) FROM default_workspace)
 FROM default_workspace WHERE workspace_id = $1`, a.WorkspaceID).Scan(&op, &bound, &total)
			backend.mu.Lock()
			count := len(backend.objects)
			backend.mu.Unlock()
			if err != nil || bound != 1 || total != 2 || count != 2 {
				http.Error(w, "unexpected pre-fault operation or resource state", http.StatusInternalServerError)
				return
			}
			at := time.Now().UTC()
			if err := victim.Kill(); err != nil {
				http.Error(w, "could not stop fault target", http.StatusInternalServerError)
				return
			}
			dialer := &net.Dialer{Timeout: 100 * time.Millisecond}
			for {
				conn, err := dialer.DialContext(ctx, "tcp", address)
				if err != nil {
					break
				}
				conn.Close()
				select {
				case <-ctx.Done():
					http.Error(w, "fault target still reachable", http.StatusInternalServerError)
					return
				case <-time.After(10 * time.Millisecond):
				}
			}
			started <- a
			operation <- op
			_ = json.NewEncoder(w).Encode(failoverStart{OperationID: op, At: at, PID: victim.Pid})
		case <-r.Context().Done():
		}
	})
	mux.HandleFunc("POST /ready", func(w http.ResponseWriter, _ *http.Request) {
		backend.mu.Lock()
		backend.ready = true
		backend.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	return started, operation
}
