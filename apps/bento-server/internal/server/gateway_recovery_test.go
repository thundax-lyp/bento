package server

import (
	"context"
	"encoding/json"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/workspace"
)

type recoveryProvider struct {
	isolationProvider
	targets map[string]string
}

func (p *recoveryProvider) Inspect(ctx context.Context, a environment.Allocation) (environment.Observation, error) {
	observed, err := p.isolationProvider.Inspect(ctx, a)
	observed.Binding.Target = p.targets[a.MemberID]
	observed.Binding.LaunchToken = "workspace-launch-" + a.WorkspaceID
	return observed, err
}

func TestGatewayRouteIsolationAndRecoveryHTTPS(t *testing.T) {
	dsn := os.Getenv("BENTO_AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set BENTO_AUTH_TEST_DATABASE_URL to an isolated PostgreSQL database")
	}
	db := isolationDatabase(t, dsn)
	idp := admissionIssuer(t)
	t.Cleanup(idp.Close)

	var aliceRequests, bobRequests atomic.Int32
	backend := func(marker string, count *atomic.Int32) http.HandlerFunc {
		resource := filepath.Join(t.TempDir(), "resource.txt")
		if err := os.WriteFile(resource, []byte(marker), 0600); err != nil {
			t.Fatal(err)
		}
		return func(w http.ResponseWriter, r *http.Request) {
			count.Add(1)
			space, _, _ := strings.Cut(r.Host, ".")
			switch {
			case r.URL.Path == "/" && r.URL.Query().Get("token") == "workspace-launch-"+space:
				http.SetCookie(w, &http.Cookie{Name: "dsh-auth-test", Value: marker, Path: "/", HttpOnly: true})
				w.Header().Set("Location", "./")
				w.WriteHeader(http.StatusSeeOther)
			case r.URL.Path == "/":
				cookie, err := r.Cookie("dsh-auth-test")
				if err != nil || cookie.Value != marker {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				http.ServeFile(w, r, resource)
			default:
				http.NotFound(w, r)
			}
		}
	}
	aliceBackend := backend("alice-original-resource", &aliceRequests)
	a := httptest.NewServer(aliceBackend)
	t.Cleanup(a.Close)
	b := httptest.NewServer(backend("bob-original-resource", &bobRequests))
	t.Cleanup(b.Close)
	provider := &recoveryProvider{targets: map[string]string{"alice": a.URL, "bob": b.URL}}

	portal := httptest.NewUnstartedServer(nil)
	t.Cleanup(portal.Close)
	host := portal.Listener.Addr().String()
	cfg := config.Config{
		Origin: "https://" + host, PortalHost: host, Issuer: idp.URL, ClientID: "bento", ClientSecret: "test",
		Members: map[auth.Identity]string{
			{Issuer: idp.URL, Subject: "alice"}: "alice",
			{Issuer: idp.URL, Subject: "bob"}:   "bob",
		},
		Retention: time.Hour, Kubernetes: config.Kubernetes{AppDomain: "env.test"},
	}
	handler, err := serverHandler(t.Context(), cfg, &workspace.Service{DB: db, Provider: provider, Template: "test"})
	if err != nil {
		t.Fatal(err)
	}
	portal.Config.Handler = handler
	portal.StartTLS()
	alice := isolationLogin(t, portal, idp.URL, "alice", "", http.StatusOK)
	bob := isolationLogin(t, portal, idp.URL, "bob", "", http.StatusOK)
	aliceSpace := isolationOpen(t, portal, alice)
	bobSpace := isolationOpen(t, portal, bob)
	if aliceSpace == bobSpace {
		t.Fatal("accounts share a Workspace")
	}

	ticket := func(client *http.Client, space string) *url.URL {
		t.Helper()
		body := isolationRequest(t, client, portal, http.MethodPost,
			"/api/v1/workspaces/"+space+"/access", nil, http.StatusOK)
		var response struct{ EntryURL string }
		if err := json.Unmarshal(body, &response); err != nil {
			t.Fatal(err)
		}
		entry, err := url.Parse(response.EntryURL)
		if err != nil || entry.Scheme != "https" || entry.Host != space+".env.test" ||
			entry.Path != "/_bento/entry" || entry.Query().Get("ticket") == "" {
			t.Fatal("access returned an invalid Workspace entry")
		}
		return entry
	}
	envClient := portal.Client()
	envClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	request := func(t *testing.T, host, target string, cookies []*http.Cookie, want int) (http.Header, []*http.Cookie, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, portal.URL+target, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = host
		for _, cookie := range cookies {
			req.AddCookie(cookie)
		}
		resp, err := envClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != want {
			t.Fatalf("environment request: status %d, want %d, read error %v", resp.StatusCode, want, err)
		}
		return resp.Header, resp.Cookies(), string(data)
	}
	redeem := func(entry *url.URL) []*http.Cookie {
		t.Helper()
		header, cookies, _ := request(t, entry.Host, entry.RequestURI(), nil, http.StatusSeeOther)
		if header.Get("Location") != "/" {
			t.Fatal("environment exchange did not redirect to the app")
		}
		return cookies
	}
	readResource := func(host string, cookies []*http.Cookie, marker string) {
		t.Helper()
		_, _, body := request(t, host, "/", cookies, http.StatusOK)
		if body != marker {
			t.Fatal("proxy did not return the expected Workspace resource")
		}
	}
	assertRequests := func(t *testing.T, alice, bob int32) {
		t.Helper()
		if gotA, gotB := aliceRequests.Load(), bobRequests.Load(); gotA != alice || gotB != bob {
			t.Fatalf("upstream request counts Alice/Bob = %d/%d, want %d/%d", gotA, gotB, alice, bob)
		}
	}
	bindings := func() [2]string {
		t.Helper()
		var records [2]string
		for i, space := range []string{aliceSpace, bobSpace} {
			err := db.QueryRowContext(t.Context(), `SELECT json_build_array(member_id, workspace_id, operation_id,
 allocation_key, volume, instance, version, target)::text FROM default_workspace WHERE workspace_id=$1`, space).Scan(&records[i])
			if err != nil {
				t.Fatal(err)
			}
		}
		return records
	}

	aliceEntry, bobEntry := ticket(alice, aliceSpace), ticket(bob, bobSpace)
	request(t, bobEntry.Host, aliceEntry.RequestURI(), nil, http.StatusNotFound)
	assertRequests(t, 0, 0)
	aliceCookies, bobCookies := redeem(aliceEntry), redeem(bobEntry)
	readResource(aliceEntry.Host, aliceCookies, "alice-original-resource")
	readResource(bobEntry.Host, bobCookies, "bob-original-resource")
	assertRequests(t, 2, 2)
	before, allocations := bindings(), provider.snapshot()
	if len(allocations) != 2 {
		t.Fatalf("initial allocation calls = %d, want 2", len(allocations))
	}
	t.Log("Both accounts opened independently and read their own resource")

	for _, tc := range []struct {
		name, host, route string
		status            int
	}{
		{"other environment cookie", bobEntry.Host, "/", http.StatusUnauthorized},
		{"unallocated environment", "unallocated.env.test", "/", http.StatusUnauthorized},
		{"unknown service host", "metrics." + aliceEntry.Host, "/", http.StatusNotFound},
		{"namespace root", aliceEntry.Host, "/_bento", http.StatusNotFound},
		{"unknown platform route", aliceEntry.Host, "/_bento/services/metrics", http.StatusNotFound},
		{"encoded platform namespace", aliceEntry.Host, "/%5fbento/services/metrics", http.StatusNotFound},
		{"normalized platform namespace", aliceEntry.Host, "/segment/../_bento/services/metrics", http.StatusNotFound},
		{"invalid reserved route", aliceEntry.Host, "/_bento/../", http.StatusNotFound},
		{"noncanonical entry", aliceEntry.Host, "/_bento/%65ntry", http.StatusNotFound},
		{"invalid request path", aliceEntry.Host, "//metrics/", http.StatusNotFound},
		{"consumed ticket", aliceEntry.Host, aliceEntry.RequestURI(), http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			header, cookies, body := request(t, tc.host, tc.route, aliceCookies, tc.status)
			if len(cookies) != 0 || header.Get("Location") != "" ||
				(body != "" && body != "404 page not found\n") {
				t.Fatal("denial exposed upstream content or issued credentials")
			}
			assertRequests(t, 2, 2)
		})
	}
	t.Log("Wrong-environment credentials and unsupported routes caused zero upstream requests")

	address := a.Listener.Addr().String()
	a.Close()
	unavailable := func(target string, cookies []*http.Cookie) {
		t.Helper()
		header, issued, body := request(t, aliceEntry.Host, target, cookies, http.StatusBadGateway)
		if header.Get("Cache-Control") != "no-store" || header.Get("Location") != "" ||
			len(issued) != 0 || body != "Workspace application temporarily unavailable\n" {
			t.Fatal("upstream outage did not return the application-unavailable response")
		}
	}
	unavailable("/", aliceCookies)
	failedEntry := ticket(alice, aliceSpace)
	unavailable(failedEntry.RequestURI(), nil)
	readResource(bobEntry.Host, bobCookies, "bob-original-resource")
	assertRequests(t, 2, 3)
	if got := bindings(); got != before {
		t.Fatal("outage changed a persisted Workspace binding")
	}
	t.Log("A real TCP interruption returned 502 for proxy and ticket exchange while Bob remained available")

	listener, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	recovered := &httptest.Server{Listener: listener, Config: &http.Server{Handler: aliceBackend}}
	recovered.Start()
	t.Cleanup(recovered.Close)
	request(t, aliceEntry.Host, failedEntry.RequestURI(), nil, http.StatusNotFound)
	newEntry := ticket(alice, aliceSpace)
	if newEntry.Host != aliceEntry.Host || newEntry.RawQuery == failedEntry.RawQuery {
		t.Fatal("recovery did not issue a new ticket for the original environment")
	}
	readResource(newEntry.Host, redeem(newEntry), "alice-original-resource")
	assertRequests(t, 4, 3)
	if got := bindings(); got != before || !reflect.DeepEqual(allocations, provider.snapshot()) {
		t.Fatal("recovery changed a persisted binding or made another allocation call")
	}
	var workspaceCount int
	if err := db.QueryRowContext(t.Context(), "SELECT count(*) FROM default_workspace").Scan(&workspaceCount); err != nil || workspaceCount != 2 {
		t.Fatalf("Workspace count after recovery = %d, want 2 (err=%v)", workspaceCount, err)
	}
	t.Log("Fresh ticket recovered the original resource and persisted binding; two allocation calls and two Workspace rows total")
}
