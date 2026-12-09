package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestGateway(t *testing.T) {
	const portal = "https://bento.example"
	const host = "a.apps.bento.example"
	const bobHost = "b.apps.bento.example"
	var version atomic.Int64
	var revoked, closing atomic.Bool
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host && r.Host != bobHost {
			t.Errorf("backend received incorrect Host")
		}
		if r.URL.Query().Get("token") == "bootstrap" {
			http.SetCookie(w, &http.Cookie{Name: "dsh-auth-fixture", Value: "native", Path: "/"})
			w.Header().Set("Location", "./")
			w.WriteHeader(303)
			return
		}
		if _, err := r.Cookie(sessionCookie); err == nil {
			t.Error("Bento credential leaked to backend")
		}
		if _, err := r.Cookie("dsh-auth-fixture"); err != nil {
			t.Error("native cookie missing")
		}
		if r.Header.Get("Upgrade") == "websocket" {
			conn, rw, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			fmt.Fprint(rw, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
			rw.Flush()
			io.Copy(conn, conn)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: greeting\n\n")
	}))
	defer backend.Close()
	g := &Gateway{
		PortalOrigin: portal,
		Identity:     func(r *http.Request) (Identity, bool) { return Identity{r.Header.Get("X-Fixture-User"), "login"}, true },
		Active:       func(_ context.Context, user Identity) bool { return user.MemberID != "alice" || !revoked.Load() },
		Ready: func(_ context.Context, member, workspace string) (Binding, bool) {
			if member == "bob" && workspace == "bob-workspace" {
				return Binding{bobHost, "bob-instance", "1", backend.URL, "bootstrap"}, true
			}
			generation := fmt.Sprint(version.Load())
			return Binding{host, "instance-" + generation, generation, backend.URL, "bootstrap"},
				member == "alice" && workspace == "workspace" && !closing.Load()
		},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/workspaces/{workspaceId}/access", g.Access)
	mux.Handle("/", g)
	send := func(method, target, origin, user string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, target, nil)
		r.Header.Set("Origin", origin)
		r.Header.Set("X-Fixture-User", user)
		for _, c := range cookies {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	check := func(got, want int) {
		t.Helper()
		if got != want {
			t.Fatalf("status %d, want %d", got, want)
		}
	}
	access := portal + "/api/v1/workspaces/workspace/access"
	issue := func(path, member string) string {
		w := send("POST", path, portal, member)
		check(w.Code, 200)
		var body map[string]string
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body["entryUrl"]
	}
	check(send("POST", access, portal, "bob").Code, 404)
	check(send("POST", access, "https://evil.example", "alice").Code, 403)
	old := issue(access, "alice")
	closing.Store(true)
	check(send("POST", access, portal, "alice").Code, 404)
	version.Add(1)
	closing.Store(false)
	check(send("GET", old, "", "").Code, 404)
	entry := issue(access, "alice")
	check(send("GET", strings.Replace(entry, host, "b.apps.bento.example", 1), "", "").Code, 404)
	results := make(chan *httptest.ResponseRecorder, 2)
	var calls sync.WaitGroup
	for range 2 {
		calls.Go(func() { results <- send("GET", entry, "", "") })
	}
	calls.Wait()
	first, second := <-results, <-results
	if second.Code == 303 {
		first, second = second, first
	}
	check(first.Code, 303)
	check(second.Code, 404)
	if first.Header().Get("Location") != "/" {
		t.Fatal("expected clean redirect")
	}
	cookies := first.Result().Cookies()
	if len(cookies) != 2 || !cookies[0].Secure || !cookies[1].Secure || cookies[1].Domain != "" {
		t.Fatal("invalid cookies")
	}
	proxy := httptest.NewServer(mux)
	defer proxy.Close()
	open := func(requestHost, origin string, cookies []*http.Cookie) *http.Response {
		t.Helper()
		req, _ := http.NewRequest("GET", proxy.URL+"/api/remote.mux", nil)
		req.Host = requestHost
		req.Header.Set("Origin", origin)
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Upgrade", "websocket")
		for _, c := range cookies {
			req.AddCookie(c)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	upgrade := func(requestHost, origin string) int {
		res := open(requestHost, origin, cookies)
		defer res.Body.Close()
		return res.StatusCode
	}
	check(upgrade(host, "https://"+host), 101)
	check(upgrade(host, "https://evil.example"), 403)
	check(upgrade("b.apps.bento.example", "https://b.apps.bento.example"), 401)
	stream := send("GET", "https://"+host+"/events", "", "", cookies...)
	check(stream.Code, 200)
	if stream.Body.String() != "data: greeting\n\n" {
		t.Fatal("unexpected SSE data")
	}
	version.Add(1)
	check(upgrade(host, "https://"+host), 401)
	aliceEntry := send("GET", issue(access, "alice"), "", "")
	check(aliceEntry.Code, 303)
	cookies = aliceEntry.Result().Cookies()
	bobEntry := send("GET", issue(portal+"/api/v1/workspaces/bob-workspace/access", "bob"), "", "")
	check(bobEntry.Code, 303)
	bob := open(bobHost, "https://"+bobHost, bobEntry.Result().Cookies())
	defer bob.Body.Close()
	check(bob.StatusCode, 101)
	alice := open(host, "https://"+host, cookies)
	defer alice.Body.Close()
	check(alice.StatusCode, 101)
	pending := issue(access, "alice")
	revoked.Store(true)
	g.CloseSession(Identity{"alice", "login"})
	closed := make(chan error, 1)
	go func() {
		_, err := alice.Body.Read(make([]byte, 1))
		closed <- err
	}()
	select {
	case err := <-closed:
		if !errors.Is(err, io.EOF) {
			t.Fatalf("expected closed Alice connection, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("logout left Alice WebSocket open")
	}
	echo := make(chan error, 1)
	go func() {
		_, err := fmt.Fprint(bob.Body.(io.Writer), "b")
		if err == nil {
			data := make([]byte, 1)
			_, err = io.ReadFull(bob.Body, data)
			if err == nil && string(data) != "b" {
				err = fmt.Errorf("incorrect echo: %q", data)
			}
		}
		echo <- err
	}()
	select {
	case err := <-echo:
		if err != nil {
			t.Fatalf("Bob connection interrupted: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Bob connection stopped responding")
	}
	check(upgrade(host, "https://"+host), 401)
	check(send("GET", pending, "", "").Code, 404)
	check(send("POST", access, portal, "alice").Code, 401)

	g.CloseMember("bob")
	go func() {
		_, err := bob.Body.Read(make([]byte, 1))
		closed <- err
	}()
	select {
	case err := <-closed:
		if !errors.Is(err, io.EOF) {
			t.Fatalf("expected closed Bob connection, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("member exit left Bob WebSocket open")
	}
}

func TestNativeDSH(t *testing.T) {
	launch := os.Getenv("BENTO_C_DSH_URL")
	if launch == "" {
		t.Skip("no local DSH")
	}
	target, err := url.Parse(launch)
	if err != nil {
		t.Fatal(err)
	}
	binding := Binding{"a.apps.bento.example", "instance", "1", target.Scheme + "://" + target.Host, target.Query().Get("token")}
	g := &Gateway{
		PortalOrigin: "https://bento.example",
		Identity:     func(*http.Request) (Identity, bool) { return Identity{"alice", "login"}, true },
		Active:       func(context.Context, Identity) bool { return true },
		Ready:        func(context.Context, string, string) (Binding, bool) { return binding, true },
	}
	key := remember(&g.tickets, grant{user: Identity{"alice", "login"}, workspace: "root", binding: binding, backend: &url.URL{Scheme: target.Scheme, Host: target.Host}}, time.Minute)
	w := httptest.NewRecorder()
	g.ServeHTTP(w, httptest.NewRequest("GET", "https://"+binding.Host+"/_bento/entry?ticket="+key, nil))
	if w.Code != 303 {
		t.Fatalf("exchange status %d", w.Code)
	}
	cookies := w.Result().Cookies()
	proxy := httptest.NewServer(g)
	defer proxy.Close()
	for _, endpoint := range []string{"/", "/api/remote.mux"} {
		req, _ := http.NewRequest("GET", proxy.URL+endpoint, nil)
		req.Host = binding.Host
		for _, c := range cookies {
			req.AddCookie(c)
		}
		if endpoint != "/" {
			req.Header.Set("Origin", "https://"+binding.Host)
			req.Header.Set("Connection", "Upgrade")
			req.Header.Set("Upgrade", "websocket")
			req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
			req.Header.Set("Sec-WebSocket-Version", "13")
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		want := 101
		if endpoint == "/" {
			want = 200
		}
		if res.StatusCode != want {
			t.Fatalf("%s: status %d want %d", endpoint, res.StatusCode, want)
		}
	}
}

func TestCloseWorkspaceCancelsMatchingConnections(t *testing.T) {
	var g Gateway
	owner, cancelOwner := context.WithCancel(context.Background())
	defer cancelOwner()
	anotherSession, cancelAnother := context.WithCancel(context.Background())
	defer cancelAnother()
	otherWorkspace, cancelOther := context.WithCancel(context.Background())
	defer cancelOther()
	g.connections.Store(&connection{user: Identity{"alice", "first"}, workspace: "target", cancel: cancelOwner}, struct{}{})
	g.connections.Store(&connection{user: Identity{"alice", "second"}, workspace: "target", cancel: cancelAnother}, struct{}{})
	g.connections.Store(&connection{user: Identity{"bob", "third"}, workspace: "other", cancel: cancelOther}, struct{}{})

	g.CloseWorkspace("target")

	if owner.Err() != context.Canceled || anotherSession.Err() != context.Canceled || otherWorkspace.Err() != nil {
		t.Fatal("close must cancel both sessions accessing the target Workspace and keep the other Workspace connected")
	}
}

func TestCloseMemberCancelsEveryLoginSession(t *testing.T) {
	var g Gateway
	first, cancelFirst := context.WithCancel(context.Background())
	defer cancelFirst()
	second, cancelSecond := context.WithCancel(context.Background())
	defer cancelSecond()
	other, cancelOther := context.WithCancel(context.Background())
	defer cancelOther()
	g.connections.Store(&connection{user: Identity{"exiting", "first"}, workspace: "old", cancel: cancelFirst}, struct{}{})
	g.connections.Store(&connection{user: Identity{"exiting", "second"}, workspace: "other", cancel: cancelSecond}, struct{}{})
	g.connections.Store(&connection{user: Identity{"remaining", "third"}, workspace: "new", cancel: cancelOther}, struct{}{})
	g.CloseMember("exiting")
	if first.Err() != context.Canceled || second.Err() != context.Canceled || other.Err() != nil {
		t.Fatal("exit must close every session of the exiting member and leave the other member connected")
	}
}
