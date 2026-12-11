package server

import (
	"context"
	"encoding/json"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"sync"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/workspace"
)

// The substitute covers only the Provider boundary. OIDC, HTTP handlers,
// portal JavaScript, PostgreSQL and the close worker are the production paths.
type dispositionProvider struct {
	mu           sync.Mutex
	bindingFault string
	release      bool
	ensures      int
	inspects     int
	stops        []environment.StopTarget
}

func (p *dispositionProvider) Ensure(context.Context, environment.Allocation) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensures++
	return nil
}

func (p *dispositionProvider) Inspect(_ context.Context, allocation environment.Allocation) (environment.Observation, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.inspects++
	if p.bindingFault == "missing" {
		return environment.Observation{}, environment.ErrBindingMismatch
	}
	instance := "instance-" + allocation.WorkspaceID
	if p.bindingFault == "mismatch" {
		instance = "replacement-instance"
	}
	volume := "volume-" + allocation.WorkspaceID
	return environment.Observation{
		Allocation: allocation, Volume: volume, MountedVolume: volume, DSHReady: true,
		Binding: environment.Binding{Instance: instance, Version: "1", Target: "http://unused.test",
			AppURL: "https://" + allocation.WorkspaceID + ".env.test"},
	}, nil
}

func (p *dispositionProvider) Stop(_ context.Context, target environment.StopTarget) (environment.StopState, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stops = append(p.stops, target)
	if p.release {
		return environment.StopReleased, nil
	}
	return environment.StopPending, nil
}

func TestDispositionEvidenceBrowser(t *testing.T) {
	module := os.Getenv("BENTO_TEST_PLAYWRIGHT_MODULE")
	if module == "" {
		t.Skip("set BENTO_TEST_PLAYWRIGHT_MODULE to playwright-core/index.mjs")
	}
	dsn := os.Getenv("BENTO_AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("set BENTO_AUTH_TEST_DATABASE_URL to an isolated PostgreSQL database")
	}
	for _, fault := range []string{"missing", "mismatch", "unconfirmed"} {
		t.Run(fault, func(t *testing.T) {
			db := isolationDatabase(t, dsn)
			issuer := admissionIssuer(t)
			defer issuer.Close()
			provider := &dispositionProvider{}
			if fault == "missing" {
				provider.bindingFault = fault
			}
			portal := httptest.NewUnstartedServer(nil)
			defer portal.Close()
			host := portal.Listener.Addr().String()
			members := map[auth.Identity]string{}
			for _, subject := range []string{"owner", "member", "operator"} {
				members[auth.Identity{Issuer: issuer.URL, Subject: subject}] = "disposition-" + subject
			}
			cfg := config.Config{
				Origin: "https://" + host, PortalHost: host, Issuer: issuer.URL,
				ClientID: "bento", ClientSecret: "test", Members: members,
				Operators: map[string]bool{"disposition-operator": true}, Retention: time.Hour,
				Kubernetes: config.Kubernetes{AppDomain: "env.test"},
			}
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			service := &workspace.Service{DB: db, Provider: provider, Template: "disposition-fixture"}
			handler, err := serverHandler(ctx, cfg, service)
			if err != nil {
				t.Fatal(err)
			}
			portal.Config.Handler = handler
			portal.StartTLS()

			// The separate local listener controls only test faults and reports
			// durable progress. The browser always uses the real Bento router.
			control := http.NewServeMux()
			var worker sync.Once
			done := make(chan struct{})
			workerStarted := make(chan struct{})
			defer func() {
				cancel()
				select {
				case <-workerStarted:
					<-done
				default:
				}
			}()
			control.HandleFunc("POST /fault", func(w http.ResponseWriter, _ *http.Request) {
				provider.mu.Lock()
				provider.bindingFault = "mismatch"
				provider.mu.Unlock()
				w.WriteHeader(204)
			})
			control.HandleFunc("POST /run", func(w http.ResponseWriter, _ *http.Request) {
				worker.Do(func() {
					close(workerStarted)
					go func() {
						defer close(done)
						service.RunCloseOperations(ctx)
					}()
				})
				w.WriteHeader(204)
			})
			control.HandleFunc("POST /recover", func(w http.ResponseWriter, _ *http.Request) {
				provider.mu.Lock()
				provider.bindingFault, provider.release = "", true
				provider.mu.Unlock()
				w.WriteHeader(204)
			})
			control.HandleFunc("GET /snapshot", func(w http.ResponseWriter, r *http.Request) {
				var progress, closeID string
				var released bool
				var sessions, revocations, exits, retrievals, destructions int
				err := db.QueryRowContext(r.Context(), `SELECT w.released,
 COALESCE(c.status, ''), COALESCE(c.operation_id, ''),
 (SELECT count(*) FROM bento_login_sessions WHERE member_id = w.member_id),
 (SELECT count(*) FROM bento_member_revocations WHERE member_id = w.member_id),
 (SELECT count(*) FROM workspace_member_exit),
 (SELECT count(*) FROM workspace_retrieval_operation),
 (SELECT count(*) FROM workspace_destruction_operation)
 FROM default_workspace w LEFT JOIN workspace_close_operation c USING (workspace_id)
 WHERE w.member_id = 'disposition-owner'`).Scan(&released, &progress, &closeID,
					&sessions, &revocations, &exits, &retrievals, &destructions)
				if err != nil {
					http.Error(w, err.Error(), 500)
					return
				}
				provider.mu.Lock()
				defer provider.mu.Unlock()
				_ = json.NewEncoder(w).Encode(map[string]any{
					"released": released, "progress": progress, "closeId": closeID, "sessions": sessions,
					"revocations": revocations, "exits": exits, "retrievals": retrievals, "destructions": destructions,
					"ensures": provider.ensures, "inspects": provider.inspects, "stops": provider.stops,
				})
			})
			fixture := httptest.NewServer(control)
			defer fixture.Close()
			cmd := exec.CommandContext(ctx, "node", "../../../../scripts/acceptance/ben-07-02-browser.mjs",
				module, portal.URL, issuer.URL, fixture.URL, fault)
			output, err := cmd.CombinedOutput()
			t.Logf("%s", output)
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}
