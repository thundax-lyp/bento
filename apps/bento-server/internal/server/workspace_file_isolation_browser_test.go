package server

// Historical PDF extension fixture. Use the pre-migration image and matching
// harness for replay. Native file coverage lives in native_dsh_browser_test.go.

import (
	"context"
	"fmt"
	"io"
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
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/workspace"
)

// Hold the rest of the body after a prefix has been forwarded to DSH.
type heldPDFBody struct {
	io.ReadCloser
	prefix  io.Reader
	ctx     context.Context
	release <-chan struct{}
}

func (b *heldPDFBody) Read(dst []byte) (int, error) {
	if n, err := b.prefix.Read(dst); err != io.EOF || n != 0 {
		return n, err
	}
	select {
	case <-b.ctx.Done():
		return 0, b.ctx.Err()
	case <-b.release:
		return b.ReadCloser.Read(dst)
	}
}

type pdfRequests struct {
	upload, lookup, read atomic.Int32
}

type pdfIsolationProvider struct {
	isolationProvider
	requests              map[string]*pdfRequests
	quotaRelease          chan struct{}
	quotaReleaseOnce      sync.Once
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
			"--publish", "127.0.0.1::3000", "--volume", "/workspace",
			"--env", "BENTO_PDF_MAX_BYTES=8388608", "--env", "BENTO_PDF_WORKSPACE_QUOTA_BYTES=33554432",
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
				case "/api/bento/workspace-pdf":
					if r.Method == http.MethodPost {
						counts.upload.Add(1)
						name := r.URL.Query().Get("name")
						if a.MemberID == "alice" && name == "concurrent-quota.pdf" {
							wait, cancel := context.WithTimeout(r.Context(), 30*time.Second)
							defer cancel()
							r.Body = &heldPDFBody{ReadCloser: r.Body, prefix: io.LimitReader(r.Body, 64<<10), ctx: wait, release: p.quotaRelease}
						}
						if a.MemberID == "bob" && name == "during-quota.pdf" {
							defer p.quotaReleaseOnce.Do(func() { close(p.quotaRelease) })
						}
					}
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
	portal.EnableHTTP2 = true
	defer portal.Close()
	_, port, _ := strings.Cut(portal.Listener.Addr().String(), ":")
	domain := "ben0103.localhost:" + port
	host := "portal." + domain
	provider := &pdfIsolationProvider{t: t, prefix: prefix, image: os.Getenv("BENTO_PDF_ISOLATION_IMAGE"),
		domain: domain, quotaRelease: make(chan struct{}), requests: map[string]*pdfRequests{"alice": {}, "bob": {}}, backends: make(map[string]environment.Binding)}
	cfg := config.Config{
		Origin: "https://" + host, PortalHost: host, Issuer: idp.URL, ClientID: "bento", ClientSecret: "test",
		Members: map[auth.Identity]string{
			{Issuer: idp.URL, Subject: "alice"}: "alice",
			{Issuer: idp.URL, Subject: "bob"}:   "bob",
		},
		Retention: time.Hour, Kubernetes: config.Kubernetes{AppDomain: domain},
	}
	spaces := &workspace.Service{DB: db, Provider: provider, Template: "test"}
	handler, err := serverHandler(ctx, cfg, spaces)
	if err != nil {
		t.Fatal(err)
	}
	portal.Config.Handler = handler
	portal.StartTLS()

	cmd := exec.CommandContext(ctx, "node", "scripts/acceptance/ben-01-03-browser.mjs", cfg.Origin, idp.URL)
	cmd.Dir = "../../../.."
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	expected := map[string]struct{ uploads, lookups, reads int32 }{
		"alice": {uploads: 20, lookups: 13, reads: 5},
		"bob":   {uploads: 4, lookups: 4, reads: 5},
	}
	for member, want := range expected {
		counts := provider.requests[member]
		uploads, lookups, reads := counts.upload.Load(), counts.lookup.Load(), counts.read.Load()
		t.Logf("%s upstream: %d uploads, %d lookups, %d binary reads", member, uploads, lookups, reads)
		if uploads != want.uploads || lookups != want.lookups || reads != want.reads {
			t.Errorf("%s upstream expected %d uploads, %d lookups, %d binary reads",
				member, want.uploads, want.lookups, want.reads)
		}
	}
}
