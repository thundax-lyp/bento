package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/workspace"
)

type pdfRequests struct {
	lookup, read atomic.Int32
}

type pdfIsolationProvider struct {
	isolationProvider
	requests              map[string]*pdfRequests
	t                     *testing.T
	prefix, image, domain string
	mu                    sync.Mutex
	backends              map[string]environment.Binding
}

func (p *pdfIsolationProvider) Ensure(ctx context.Context, a environment.Allocation) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.backends[a.WorkspaceID]; ok {
		return nil
	}
	container := p.prefix + "-" + a.MemberID
	host := a.WorkspaceID + "." + p.domain
	docker := func(args ...string) (string, error) {
		out, err := exec.CommandContext(ctx, "docker", args...).Output()
		return strings.TrimSpace(string(out)), err
	}
	if _, err := docker("container", "inspect", "--format", "{{.Id}}", container); err != nil {
		if _, err := docker("run", "--detach", "--pull=never", "--name", container,
			"--publish", "127.0.0.1::3000", "--tmpfs", "/workspace",
			"--env", "BENTO_DSH_PORT=3000", "--env", "DSH_HOME=/tmp/dsh",
			"--env", "DEEPSEEK_API_KEY=fixture", "--env", "BENTO_DSH_AUTHORITY="+host,
			"--entrypoint", "sh", p.image, "-ec",
			`export BENTO_DSH_HOST="$(hostname -i)"; exec node /opt/bento/start.mjs`); err != nil {
			p.t.Logf("DSH container startup failed for %s: %v", a.MemberID, err)
			return err
		}
	}
	port, err := docker("port", container, "3000/tcp")
	if err != nil {
		return err
	}
	for {
		token, err := docker("exec", container, "cat", "/run/bento/launch-token")
		if err == nil && token != "" {
			target := &url.URL{Scheme: "http", Host: port}
			proxy := httputil.NewSingleHostReverseProxy(target)
			counts := p.requests[a.MemberID]
			observer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/bento/workspace-pdf/file":
					counts.lookup.Add(1)
				case "/api/workspaceFiles/readBytes":
					counts.read.Add(1)
				}
				proxy.ServeHTTP(w, r)
			}))
			p.t.Cleanup(observer.Close)
			p.backends[a.WorkspaceID] = environment.Binding{
				Instance: "instance-" + a.WorkspaceID, Version: "1", AppURL: "https://" + host,
				Target: observer.URL, LaunchToken: token,
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("DSH launch token unavailable: %w", ctx.Err())
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func (p *pdfIsolationProvider) Inspect(ctx context.Context, a environment.Allocation) (environment.Observation, error) {
	observed, err := p.isolationProvider.Inspect(ctx, a)
	p.mu.Lock()
	defer p.mu.Unlock()
	observed.Binding, observed.DSHReady = p.backends[a.WorkspaceID]
	return observed, err
}

func TestSavedPDFIsolationBrowser(t *testing.T) {
	prefix := os.Getenv("BENTO_PDF_ISOLATION_PREFIX")
	if prefix == "" {
		t.Skip("run the BEN-01-03 acceptance runner")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	db := isolationDatabase(t, os.Getenv("BENTO_AUTH_TEST_DATABASE_URL"))
	idp := admissionIssuer(t)
	defer idp.Close()
	portal := httptest.NewUnstartedServer(nil)
	defer portal.Close()
	_, port, _ := strings.Cut(portal.Listener.Addr().String(), ":")
	domain := "ben0103.localhost:" + port
	host := "portal." + domain
	provider := &pdfIsolationProvider{t: t, prefix: prefix, image: os.Getenv("BENTO_PDF_ISOLATION_IMAGE"),
		domain: domain, requests: map[string]*pdfRequests{"alice": {}, "bob": {}}, backends: make(map[string]environment.Binding)}
	cfg := config{
		origin: "https://" + host, portalHost: host, issuer: idp.URL, clientID: "bento", clientSecret: "test",
		members: map[auth.Identity]string{
			{Issuer: idp.URL, Subject: "alice"}: "alice",
			{Issuer: idp.URL, Subject: "bob"}:   "bob",
		},
		retention: time.Hour, kubernetes: environment.Kubernetes{AppDomain: domain},
	}
	spaces := &workspace.Service{DB: db, Provider: provider, Template: "test"}
	handler, err := serverHandler(ctx, cfg, spaces)
	if err != nil {
		t.Fatal(err)
	}
	portal.Config.Handler = handler
	portal.StartTLS()

	cmd := exec.CommandContext(ctx, "node", "scripts/acceptance/ben-01-03-browser.mjs", cfg.origin, idp.URL)
	cmd.Dir = "../.."
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	for member, wantLookups := range map[string]int32{"alice": 5, "bob": 4} {
		counts := provider.requests[member]
		if got := counts.lookup.Load(); got != wantLookups {
			t.Errorf("%s backend received %d lookups, want %d", member, got, wantLookups)
		}
		if got := counts.read.Load(); got != 2 {
			t.Errorf("%s backend received %d binary reads, want 2", member, got)
		}
	}
	t.Log("Upstream counts match own-Workspace requests only")
}
