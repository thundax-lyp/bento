package server

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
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

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/workspace"
)

func TestPortalOIDCInstanceFailoverBrowser(t *testing.T) {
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
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	var replicas [2]*httputil.ReverseProxy
	var processes [2]*exec.Cmd
	for i := range replicas {
		address, process := startBrowserCommand(t, ctx, "TestOIDCInstanceProcess", "BENTO_OIDC_TEST_INSTANCE", x509.MarshalPKCS1PrivateKey(key))
		// Keep the public issuer's Host header for discovery, claims and JWKS URLs.
		replicas[i] = httputil.NewSingleHostReverseProxy(&url.URL{Scheme: "http", Host: address})
		processes[i] = process
		t.Logf("OIDC %c pid=%d listener=%s", 'A'+i, process.Process.Pid, address)
	}

	router := &oidcFailoverRoute{replicas: replicas, primary: processes[0], t: t}
	replicas[0].ErrorHandler = router.primaryTransportFailure
	issuer := httptest.NewServer(router)
	t.Cleanup(issuer.Close)
	t.Logf("Single trusted test issuer %s", issuer.URL)
	record := &admissionProvider{}
	portal := httptest.NewUnstartedServer(nil)
	t.Cleanup(portal.Close)
	host := portal.Listener.Addr().String()
	handler, err := serverHandler(ctx, config.Config{
		Origin: "https://" + host, PortalHost: host, Issuer: issuer.URL,
		ClientID: "bento", ClientSecret: "test",
		Members:   map[auth.Identity]string{{Issuer: issuer.URL, Subject: "admitted"}: loginFixtureMember},
		Retention: time.Hour, Kubernetes: config.Kubernetes{AppDomain: "env.test"},
	}, &workspace.Service{DB: db, Template: "test", Provider: record})
	if err != nil {
		t.Fatal(err)
	}
	portal.Config.Handler = handler
	portal.StartTLS()

	control := http.NewServeMux()
	control.HandleFunc("POST /arm", router.armFault)
	control.HandleFunc("POST /switch", router.switchInstance)
	control.HandleFunc("GET /state", func(w http.ResponseWriter, r *http.Request) {
		var sessions int
		var admissions, bindings json.RawMessage
		err := db.QueryRowContext(r.Context(), `
SELECT (SELECT count(*) FROM bento_login_sessions),
       (SELECT COALESCE(jsonb_agg(jsonb_build_object('issuer', issuer, 'subject', subject, 'member', member_id)
          ORDER BY member_id), '[]') FROM bento_member_admissions),
       (SELECT COALESCE(jsonb_agg(to_jsonb(b) ORDER BY member_id), '[]') FROM default_workspace b)
`).Scan(&sessions, &admissions, &bindings)
		if err != nil {
			t.Error(err)
			http.Error(w, "read test state", http.StatusInternalServerError)
			return
		}
		allocations := len(record.snapshot())
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"sessions": sessions, "admissions": admissions,
			"bindings": bindings, "allocations": allocations,
		})
	})
	controlServer := httptest.NewServer(control)
	t.Cleanup(controlServer.Close)

	cmd := exec.CommandContext(ctx, "node", "../../../../scripts/acceptance/ben-06-06-oidc-failover.mjs",
		module, portal.URL, issuer.URL, controlServer.URL)
	output, err := cmd.CombinedOutput()
	t.Logf("%s", output)
	if err != nil {
		t.Fatal(err)
	}
}

type oidcFailoverRoute struct {
	mu       sync.Mutex
	replicas [2]*httputil.ReverseProxy
	primary  *exec.Cmd
	armed    bool
	stopped  time.Time
	failed   bool
	active   int
	t        *testing.T
}

func (r *oidcFailoverRoute) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	active := r.active
	stop := r.armed && req.URL.Path == "/token"
	if stop {
		r.armed = false
		r.stopped = time.Now()
		if err := r.primary.Process.Kill(); err != nil {
			r.mu.Unlock()
			r.t.Error(err)
			http.Error(w, "terminate test issuer A", http.StatusInternalServerError)
			return
		}
		var exit *exec.ExitError
		if err := r.primary.Wait(); !errors.As(err, &exit) {
			r.mu.Unlock()
			r.t.Errorf("expected killed OIDC process: %v", err)
			http.Error(w, "reap test issuer A", http.StatusInternalServerError)
			return
		}
		r.t.Logf("OIDC A terminated at %s on token exchange", r.stopped.UTC().Format(time.RFC3339Nano))
	}
	r.mu.Unlock()

	w.Header().Set("X-Test-OIDC-Instance", string(rune('A'+active)))
	r.replicas[active].ServeHTTP(w, req)
}

func (r *oidcFailoverRoute) primaryTransportFailure(w http.ResponseWriter, req *http.Request, err error) {
	r.mu.Lock()
	if req.URL.Path == "/token" && !r.stopped.IsZero() {
		r.failed = true
		r.t.Logf("OIDC A token request failed at the test router: %v", err)
	}
	r.mu.Unlock()
	http.Error(w, "test identity instance unavailable", http.StatusBadGateway)
}

func (r *oidcFailoverRoute) armFault(w http.ResponseWriter, _ *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.armed || !r.stopped.IsZero() {
		http.Error(w, "fault already armed or executed", http.StatusConflict)
		return
	}
	r.armed = true
	w.WriteHeader(http.StatusNoContent)
}

func (r *oidcFailoverRoute) switchInstance(w http.ResponseWriter, _ *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.failed || r.active != 0 {
		http.Error(w, "A token transport failure not observed", http.StatusConflict)
		return
	}
	r.active = 1
	r.t.Logf("Test issuer routes to OIDC B after %s", time.Since(r.stopped))
	_ = json.NewEncoder(w).Encode(r.stopped.UnixMilli())
}

func TestOIDCInstanceProcess(t *testing.T) {
	if os.Getenv("BENTO_OIDC_TEST_INSTANCE") != "1" {
		t.Skip("started by the OIDC failover browser test")
	}
	var encoded []byte
	if err := json.NewDecoder(os.Stdin).Decode(&encoded); err != nil {
		t.Fatal(err)
	}
	key, err := x509.ParsePKCS1PrivateKey(encoded)
	if err != nil {
		t.Fatal(err)
	}
	handler, _, err := admissionIssuerHandler(key, nil)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	fmt.Fprintln(os.Stdout, "ready", listener.Addr())
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	t.Fatal(server.Serve(listener))
}
