package server

import (
	"context"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/workspace"
)

type preparationFixture struct {
	mu         sync.Mutex
	volumes    map[environment.Allocation]bool
	writers    map[environment.Allocation]bool
	repaired   map[string]bool
	firstPhase string
	target     string
}

func (p *preparationFixture) Ensure(_ context.Context, a environment.Allocation) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	stage := environment.PreparationFailure(a.MemberID)
	if stage == environment.BackendRejected && !p.repaired[a.MemberID] {
		return stage
	}
	p.volumes[a] = true
	if a.MemberID == "control" || p.repaired[a.MemberID] {
		p.writers[a] = true
	}
	return nil
}

func (p *preparationFixture) Inspect(_ context.Context, a environment.Allocation) (environment.Observation, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if a.MemberID == "first" && p.volumes[a] {
		mounted := "wrong-volume"
		if p.firstPhase != "" {
			mounted = "volume-" + a.Key
		}
		ready := p.firstPhase == "ready"
		if ready {
			p.writers[a] = true
		}
		return environment.Observation{
			Allocation: a, Volume: "volume-" + a.Key, MountedVolume: mounted, DSHReady: p.firstPhase != "starting",
			Binding: environment.Binding{Instance: "writer-" + a.Key, Version: a.Key,
				AppURL: "https://" + a.WorkspaceID + ".env.test", Target: p.target, LaunchToken: "fixture"},
		}, nil
	}
	if p.writers[a] {
		return environment.Observation{
			Allocation: a, Volume: "volume-" + a.Key, MountedVolume: "volume-" + a.Key, DSHReady: true,
			Binding: environment.Binding{Instance: "writer-" + a.Key, Version: a.Key,
				AppURL: "https://" + a.WorkspaceID + ".env.test", Target: p.target, LaunchToken: "fixture"},
		}, nil
	}
	if p.volumes[a] {
		return environment.Observation{}, environment.PreparationFailure(a.MemberID)
	}
	return environment.Observation{}, nil
}

func TestPortalOpenPreparationBrowser(t *testing.T) {
	module := os.Getenv("BENTO_TEST_PLAYWRIGHT_MODULE")
	if module == "" {
		t.Skip("requires Playwright and isolated PostgreSQL")
	}
	dsn := os.Getenv("BENTO_AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("set BENTO_AUTH_TEST_DATABASE_URL to isolated PostgreSQL")
	}
	db := isolationDatabase(t, dsn)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	provider := &preparationFixture{
		volumes: make(map[environment.Allocation]bool), writers: make(map[environment.Allocation]bool),
		repaired: make(map[string]bool),
	}
	idp, _ := admissionIssuerWithFaults(t, nil)
	defer idp.Close()
	dir := t.TempDir()
	members := make(map[auth.Identity]string)
	for _, name := range []string{"control", "first", string(environment.BackendRejected), string(environment.InsufficientCapacity),
		string(environment.VolumeMountFailed), string(environment.DSHStartupFailed)} {
		members[auth.Identity{Issuer: idp.URL, Subject: name}] = name
		if err := os.WriteFile(filepath.Join(dir, name), []byte("original "+name+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/first-ready":
			provider.mu.Lock()
			if provider.firstPhase == "" {
				provider.firstPhase = "starting"
			} else {
				provider.firstPhase = "ready"
			}
			provider.mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/repair":
			provider.mu.Lock()
			provider.repaired[r.URL.Query().Get("member")] = true
			provider.mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/" && r.URL.Query().Get("token") == "fixture":
			http.SetCookie(w, &http.Cookie{Name: "dsh-auth-prepare", Value: "fixture"})
			w.Header().Set("Location", "./")
			w.WriteHeader(http.StatusSeeOther)
		default:
			provider.mu.Lock()
			defer provider.mu.Unlock()
			for a := range provider.writers {
				if r.Host == a.WorkspaceID+".env.test" {
					if r.Method == http.MethodPost && r.URL.Path == "/write-probe" {
						if err := os.WriteFile(filepath.Join(dir, a.MemberID+".writer"), []byte(a.Key), 0600); err != nil {
							w.WriteHeader(http.StatusInternalServerError)
							return
						}
						w.WriteHeader(http.StatusNoContent)
						return
					}
					data, err := os.ReadFile(filepath.Join(dir, a.MemberID))
					if err != nil {
						w.WriteHeader(http.StatusInternalServerError)
						return
					}
					_, _ = w.Write(data)
					return
				}
			}
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	provider.target = upstream.URL
	portal := httptest.NewUnstartedServer(nil)
	defer portal.Close()
	host := portal.Listener.Addr().String()
	cfg := config.Config{Origin: "https://" + host, PortalHost: host, Issuer: idp.URL, ClientID: "bento", ClientSecret: "test",
		Members: members, Retention: time.Hour, Kubernetes: config.Kubernetes{AppDomain: "env.test"}}
	var err error
	portal.Config.Handler, err = serverHandler(ctx, cfg, &workspace.Service{DB: db, Provider: provider, Template: "test"})
	if err != nil {
		t.Fatal(err)
	}
	portal.StartTLS()
	cmd := exec.CommandContext(ctx, "node", "../../../../scripts/acceptance/ben-02-04-preparation.mjs", module, portal.URL, idp.URL, upstream.URL)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	provider.mu.Lock()
	defer provider.mu.Unlock()
	if len(provider.volumes) != len(members) || len(provider.writers) != len(members) {
		t.Fatal("expected exactly one volume and writer per member")
	}
	for a := range provider.writers {
		var op, volume, instance string
		err := db.QueryRowContext(ctx, `SELECT operation_id, volume, instance FROM default_workspace
 WHERE member_id=$1 AND workspace_id=$2 AND allocation_key=$3 AND NOT archived`, a.MemberID, a.WorkspaceID, a.Key).
			Scan(&op, &volume, &instance)
		if err != nil || op == "" || volume != "volume-"+a.Key || instance != "writer-"+a.Key || !provider.volumes[a] {
			t.Fatalf("%s did not retain the original volume and writer: %v", a.MemberID, err)
		}
		data, err := os.ReadFile(filepath.Join(dir, a.MemberID))
		if err != nil || string(data) != "original "+a.MemberID+"\n" {
			t.Fatalf("%s original data changed", a.MemberID)
		}
		written, err := os.ReadFile(filepath.Join(dir, a.MemberID+".writer"))
		if a.MemberID == "control" {
			if !os.IsNotExist(err) {
				t.Fatal("retry touched the control Workspace")
			}
		} else if err != nil || string(written) != a.Key {
			t.Fatalf("%s write did not reach the original allocation", a.MemberID)
		}
	}
	var extra int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM default_workspace`).Scan(&extra); err != nil {
		t.Fatal(err)
	}
	if extra != len(members) {
		t.Fatalf("expected one durable reservation per member, got %d", extra)
	}
}
