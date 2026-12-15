package server

// Historical PDF extension fixture. Use the pre-migration image and matching
// harness for replay. Native file coverage lives in native_dsh_browser_test.go.

import (
	"context"
	"fmt"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/workspace"
)

type pdfFailureProvider struct {
	isolationProvider
	domain string
	prefix string
}

func (p *pdfFailureProvider) Ensure(ctx context.Context, a environment.Allocation) error {
	authority := a.WorkspaceID + "." + p.domain
	path := filepath.Join(os.Getenv("BENTO_PDF_FAILURE_ROOT"), a.MemberID, "authority")
	if err := os.WriteFile(path, []byte(authority), 0600); err != nil {
		return err
	}
	return p.isolationProvider.Ensure(ctx, a)
}

func (p *pdfFailureProvider) Inspect(ctx context.Context, a environment.Allocation) (environment.Observation, error) {
	observation, err := p.isolationProvider.Inspect(ctx, a)
	if err != nil {
		return observation, err
	}
	container := p.prefix + "-" + a.MemberID
	port, err := exec.CommandContext(ctx, "docker", "port", container, "3000/tcp").Output()
	if err != nil {
		return environment.Observation{}, fmt.Errorf("resolve DSH port: %w", err)
	}
	token, err := exec.CommandContext(ctx, "docker", "exec", container, "cat", "/run/bento/launch-token").Output()
	if err != nil || len(token) == 0 {
		return environment.Observation{}, fmt.Errorf("DSH launch token unavailable")
	}
	observation.Binding.Target = "http://" + strings.TrimSpace(string(port))
	observation.Binding.AppURL = "https://" + a.WorkspaceID + "." + p.domain
	observation.Binding.LaunchToken = strings.TrimSpace(string(token))
	return observation, nil
}

// Run with a disposable database, a locally built DSH image and Chromium.
func TestPDFWriteFailureBrowser(t *testing.T) {
	prefix := os.Getenv("BENTO_PDF_FAILURE_PREFIX")
	if prefix == "" {
		t.Skip("run the BEN-05-03 acceptance runner")
	}
	db := isolationDatabase(t, os.Getenv("BENTO_AUTH_TEST_DATABASE_URL"))
	idp := admissionIssuer(t)
	defer idp.Close()
	portal := httptest.NewUnstartedServer(nil)
	defer portal.Close()
	_, port, _ := strings.Cut(portal.Listener.Addr().String(), ":")
	domain := "ben0503.localhost:" + port
	host := "portal." + domain
	provider := &pdfFailureProvider{domain: domain, prefix: prefix}
	cfg := config.Config{
		Origin: "https://" + host, PortalHost: host, Issuer: idp.URL, ClientID: "bento", ClientSecret: "test",
		Members: map[auth.Identity]string{
			{Issuer: idp.URL, Subject: "alice"}: "alice",
			{Issuer: idp.URL, Subject: "bob"}:   "bob",
		},
		Retention: time.Hour, Kubernetes: config.Kubernetes{AppDomain: domain},
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	var err error
	spaces := &workspace.Service{DB: db, Provider: provider, Template: "test"}
	portal.Config.Handler, err = serverHandler(ctx, cfg, spaces)
	if err != nil {
		t.Fatal(err)
	}
	portal.StartTLS()
	cmd := exec.CommandContext(ctx, "node", "scripts/acceptance/ben-05-03-browser.mjs", cfg.Origin, idp.URL)
	cmd.Dir = "../../../.."
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
}
