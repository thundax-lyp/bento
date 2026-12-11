package server

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/workspace"
)

// The fixture only changes what the Provider observes. The platform's trust
// record, OIDC sessions, Gateway grants and operations use real PostgreSQL.
type bindingMismatchFixture struct {
	target string
	fault  atomic.Int32
	writes atomic.Int32
}

func (p *bindingMismatchFixture) Ensure(context.Context, environment.Allocation) error { return nil }

func (p *bindingMismatchFixture) Inspect(_ context.Context, a environment.Allocation) (environment.Observation, error) {
	binding := environment.Observation{
		Allocation: a, Volume: "volume-" + a.WorkspaceID, MountedVolume: "volume-" + a.WorkspaceID, DSHReady: true,
		Binding: environment.Binding{
			Instance: "instance-" + a.WorkspaceID, Version: "sandbox-" + a.WorkspaceID, Target: p.target,
			AppURL: "https://" + a.WorkspaceID + ".env.test", LaunchToken: "fixture",
		},
	}
	if a.MemberID == "affected" {
		switch p.fault.Load() {
		case 1:
			binding.Instance = "replacement-uid"
			binding.DSHReady = false
			return binding, environment.DSHStartupFailed
		case 2:
			binding.Allocation.MemberID = "control"
		case 3:
			return environment.Observation{}, environment.ErrBindingMismatch
		}
	}
	return binding, nil
}

func (p *bindingMismatchFixture) Stop(context.Context, environment.StopTarget) (environment.StopState, error) {
	p.writes.Add(1)
	return environment.StopPending, nil
}

func (p *bindingMismatchFixture) PrepareDestruction(context.Context, environment.StopTarget, string) (environment.DestructionTarget, error) {
	p.writes.Add(1)
	return environment.DestructionTarget{}, environment.ErrBindingMismatch
}

func (p *bindingMismatchFixture) Destroy(context.Context, environment.DestructionTarget) (environment.DestructionResult, error) {
	p.writes.Add(1)
	return environment.DestructionResult{}, environment.ErrBindingMismatch
}

func TestPortalBindingMismatch(t *testing.T) {
	dsn := os.Getenv("BENTO_AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	db := isolationDatabase(t, dsn)
	idp := admissionIssuer(t)
	t.Cleanup(idp.Close)
	provider := &bindingMismatchFixture{}
	var affectedHost, controlHost atomic.Value
	var affectedTraffic, controlTraffic atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Host {
		case affectedHost.Load():
			affectedTraffic.Add(1)
		case controlHost.Load():
			controlTraffic.Add(1)
		default:
			t.Errorf("unexpected app host %q", r.Host)
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("token") == "fixture" {
			http.SetCookie(w, &http.Cookie{Name: "dsh-auth-binding", Value: "fixture"})
			w.Header().Set("Location", "./")
			w.WriteHeader(http.StatusSeeOther)
			return
		}
		_, _ = io.WriteString(w, "original:"+r.Host)
	}))
	t.Cleanup(upstream.Close)
	provider.target = upstream.URL
	portal := httptest.NewUnstartedServer(nil)
	t.Cleanup(portal.Close)
	host := portal.Listener.Addr().String()
	members := make(map[auth.Identity]string)
	for _, name := range []string{"affected", "control", "operator"} {
		members[auth.Identity{Issuer: idp.URL, Subject: name}] = name
	}
	cfg := config.Config{Origin: "https://" + host, PortalHost: host, Issuer: idp.URL, ClientID: "bento", ClientSecret: "test",
		Members: members, Operators: map[string]bool{"operator": true}, Retention: time.Hour,
		Kubernetes: config.Kubernetes{AppDomain: "env.test"}}
	spaces := &workspace.Service{DB: db, Provider: provider, Destroyer: provider, Template: "binding-fixture"}
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	handler, err := serverHandler(ctx, cfg, spaces)
	if err != nil {
		t.Fatal(err)
	}
	portal.Config.Handler = handler
	portal.StartTLS()
	go spaces.RunCloseOperations(ctx)
	go spaces.RunDestructionOperations(ctx)

	member := isolationLogin(t, portal, idp.URL, "affected", "", 200)
	control := isolationLogin(t, portal, idp.URL, "control", "", 200)
	operator := isolationLogin(t, portal, idp.URL, "operator", "", 200)
	id := isolationOpen(t, portal, member)
	other := isolationOpen(t, portal, control)
	affectedHost.Store(id + ".env.test")
	controlHost.Store(other + ".env.test")
	const defaultPath = "/api/v1/workspaces/default"
	path := "/api/v1/workspaces/" + id
	ops := "/api/v1/ops/workspaces/" + id
	decode := func(data []byte, out any) {
		t.Helper()
		if err := json.Unmarshal(data, out); err != nil {
			t.Fatalf("invalid JSON %q: %v", data, err)
		}
	}
	field := func(data []byte, key string) string {
		t.Helper()
		var out map[string]any
		decode(data, &out)
		value, _ := out[key].(string)
		return value
	}
	call := func(client *http.Client, method, path string, body []byte, status int) []byte {
		t.Helper()
		return isolationRequest(t, client, portal, method, path, body, status)
	}
	operation := field(call(member, "POST", defaultPath+"/open", nil, 202), "operationId")
	if operation == "" {
		t.Fatal("missing original open operation")
	}
	operationPath := "/api/v1/operations/" + operation
	app := *portal.Client()
	app.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	appCall := func(host, path string, cookies []*http.Cookie, status int) ([]*http.Cookie, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, "GET", portal.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = host
		for _, c := range cookies {
			req.AddCookie(c)
		}
		res, err := app.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != status {
			t.Fatalf("app request to %s: HTTP %d want %d, body=%q (%v)", host, res.StatusCode, status, body, err)
		}
		return res.Cookies(), string(body)
	}
	ticket := func(client *http.Client, id string) *url.URL {
		t.Helper()
		raw := field(call(client, "POST", "/api/v1/workspaces/"+id+"/access", nil, 200), "entryUrl")
		entry, err := url.Parse(raw)
		if err != nil || entry.Host != id+".env.test" || entry.Query().Get("ticket") == "" {
			t.Fatalf("invalid entry %q: %v", raw, err)
		}
		return entry
	}
	enter := func(entry *url.URL) []*http.Cookie {
		t.Helper()
		cookies, _ := appCall(entry.Host, entry.RequestURI(), nil, 303)
		return cookies
	}
	checkApp := func(id string, cookies []*http.Cookie) {
		t.Helper()
		host := id + ".env.test"
		_, body := appCall(host, "/", cookies, 200)
		if body != "original:"+host {
			t.Fatalf("wrong app content %q", body)
		}
	}
	affectedCookies, controlCookies := enter(ticket(member, id)), enter(ticket(control, other))
	checkApp(id, affectedCookies)
	checkApp(other, controlCookies)

	type dispositionRecord struct {
		MemberID string
		Binding  map[string]string
	}
	disposition := func() dispositionRecord {
		t.Helper()
		var out dispositionRecord
		decode(call(operator, "GET", ops+"/disposition", nil, 200), &out)
		return out
	}
	original := disposition()
	requestID := field(call(member, "POST", path+"/destruction-requests", []byte(`{"reason":"fixture check"}`), 201), "requestId")
	confirm := []byte(`{"requestId":"` + requestID + `","memberId":"affected","scope":"workspace_and_dsh","backupPolicy":"retain_separately"}`)
	confirmationID := field(call(operator, "POST", ops+"/destruction-confirmations", confirm, 201), "confirmationId")
	for _, fault := range []struct {
		name string
		mode int32
	}{{"same name, different UID", 1}, {"different allocation owner", 2}, {"Provider ownership error", 3}} {
		t.Run(fault.name, func(t *testing.T) {
			oldTicket := ticket(member, id)
			traffic := affectedTraffic.Load()
			provider.fault.Store(fault.mode)
			appCall(oldTicket.Host, oldTicket.RequestURI(), nil, 404)
			appCall(oldTicket.Host, "/", affectedCookies, 401)
			call(member, "POST", path+"/access", nil, 404)
			summary := call(member, "GET", defaultPath, nil, 200)
			if field(summary, "environmentState") != "binding_pending_confirmation" || field(summary, "openOperationId") != operation ||
				field(summary, "appUrl") != "" {
				t.Fatalf("unexpected Workspace summary: %s", summary)
			}
			progress := call(member, "GET", operationPath, nil, 200)
			if field(progress, "status") != "pending_confirmation" || field(progress, "operationId") != operation {
				t.Fatalf("unexpected open result: %s", progress)
			}
			for _, kind := range []string{"stop", "release"} {
				req, err := http.NewRequestWithContext(ctx, "POST", portal.URL+path+"/"+kind, nil)
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Idempotency-Key", "blocked-"+kind)
				req.Header.Set("Origin", portal.URL)
				res, err := member.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				res.Body.Close()
				if res.StatusCode != 409 {
					t.Fatalf("%s returned %d", kind, res.StatusCode)
				}
			}
			call(operator, "POST", ops+"/destruction-confirmations", confirm, 409)
			call(operator, "POST", ops+"/destroy", []byte(`{"confirmationId":"`+confirmationID+`","reason":"fixture check"}`), 409)
			get := disposition()
			if get.MemberID != original.MemberID || get.Binding["status"] != "pending_confirmation" {
				t.Fatalf("unexpected disposition: %+v", get)
			}
			for _, key := range []string{"template", "volume", "instance", "bindingVersion"} {
				if get.Binding[key] == "" || get.Binding[key] != original.Binding[key] {
					t.Fatalf("original binding %s changed: %+v", key, get)
				}
			}
			if affectedTraffic.Load() != traffic || provider.writes.Load() != 0 {
				t.Fatal("forwarded app traffic or attempted destructive work during mismatch")
			}
			checkApp(other, controlCookies)
			provider.fault.Store(0)
			checkApp(id, enter(ticket(member, id)))
			recovered := call(member, "GET", operationPath, nil, 200)
			if field(recovered, "status") != "succeeded" || !bytes.Contains(recovered, []byte(operation)) {
				t.Fatalf("original operation did not recover: %s", recovered)
			}
		})
	}
	if controlTraffic.Load() < 5 || !strings.HasPrefix(original.Binding["instance"], "instance-") {
		t.Fatal("missing original binding or control app traffic")
	}
}
