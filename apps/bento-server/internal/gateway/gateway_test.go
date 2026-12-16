package gateway

import (
	"context"
	"crypto/rand"
	"database/sql"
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

	_ "github.com/lib/pq"
)

type memoryStore struct{ values sync.Map }

func (s *memoryStore) put(_ context.Context, ticket bool, host string, value grant, ttl time.Duration) (string, error) {
	key := rand.Text()
	value.expires = time.Now().Add(ttl)
	s.values.Store(memoryKey{ticket, host, key}, value)
	return key, nil
}

type memoryKey struct {
	ticket    bool
	host, key string
}

func (s *memoryStore) get(_ context.Context, ticket bool, host, key string) (grant, error) {
	lookup := memoryKey{ticket, host, key}
	var raw any
	var ok bool
	if ticket {
		raw, ok = s.values.LoadAndDelete(lookup)
	} else {
		raw, ok = s.values.Load(lookup)
	}
	if !ok || !time.Now().Before(raw.(grant).expires) {
		return grant{}, sql.ErrNoRows
	}
	return raw.(grant), nil
}

func TestGateway(t *testing.T) {
	store := &memoryStore{}
	testGateway(t, store, store)
}

func TestGatewayPostgres(t *testing.T) {
	dsn := os.Getenv("BENTO_GATEWAY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set BENTO_GATEWAY_TEST_DATABASE_URL to an isolated PostgreSQL database")
	}
	open := func() PostgresStore {
		db, err := sql.Open("postgres", dsn)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		return PostgresStore{DB: db}
	}
	a, b := open(), open()
	if _, err := a.DB.Exec(Schema); err != nil {
		t.Fatal(err)
	}
	testGateway(t, a, b)
	for _, ticket := range []bool{true, false} {
		key, err := a.put(t.Context(), ticket, "expired.example", grant{
			user: Identity{"alice", "login"}, workspace: "workspace",
			binding: bindingHash(Binding{Host: "expired.example"}),
		}, -time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := b.get(t.Context(), ticket, "expired.example", key); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("expired grant (ticket=%t) returned %v", ticket, err)
		}
	}
}

func testGateway(t *testing.T, firstStore, secondStore grantStore) {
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
	replica := func(store grantStore) *Gateway {
		return &Gateway{
			Store:        store,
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
	}
	g, other := replica(firstStore), replica(secondStore)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/workspaces/{workspaceId}/access", g.Access)
	mux.Handle("/", g)
	sendTo := func(handler http.Handler, method, target, origin, user string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		u, err := url.Parse(target)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(method, u.RequestURI(), nil)
		r.Host = u.Host
		r.Header.Set("Origin", origin)
		r.Header.Set("X-Fixture-User", user)
		for _, c := range cookies {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	send := func(method, target, origin, user string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		return sendTo(mux, method, target, origin, user, cookies...)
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
	for _, handler := range []http.Handler{g, other} {
		calls.Go(func() { results <- sendTo(handler, "GET", entry, "", "") })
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
	stream := sendTo(other, "GET", "https://"+host+"/events", "", "", cookies...)
	check(stream.Code, 200)
	if stream.Body.String() != "data: greeting\n\n" {
		t.Fatal("unexpected SSE data")
	}
	version.Add(1)
	check(upgrade(host, "https://"+host), 401)
	check(sendTo(other, "GET", "https://"+host+"/events", "", "", cookies...).Code, 401)
	aliceEntry := sendTo(other, "GET", issue(access, "alice"), "", "")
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
	check(sendTo(other, "GET", "https://"+host+"/events", "", "", cookies...).Code, 401)
	check(sendTo(other, "GET", pending, "", "").Code, 404)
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
	launch := os.Getenv("BENTO_TEST_DSH_URL")
	if launch == "" {
		t.Skip("no local DSH")
	}
	target, err := url.Parse(launch)
	if err != nil {
		t.Fatal(err)
	}
	binding := Binding{"a.apps.bento.example", "instance", "1", target.Scheme + "://" + target.Host, target.Query().Get("token")}
	g := &Gateway{
		Store:        &memoryStore{},
		PortalOrigin: "https://bento.example",
		Identity:     func(*http.Request) (Identity, bool) { return Identity{"alice", "login"}, true },
		Active:       func(context.Context, Identity) bool { return true },
		Ready:        func(context.Context, string, string) (Binding, bool) { return binding, true },
	}
	key, err := g.Store.put(t.Context(), true, binding.Host, grant{user: Identity{"alice", "login"}, workspace: "root", binding: bindingHash(binding)}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/_bento/entry?ticket="+key, nil)
	r.Host = binding.Host
	g.ServeHTTP(w, r)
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
	g.connections.Store(&connection{user: Identity{"alice", "first"}, workspace: "target", cancel: cancelOwner}, streamRoute{})
	g.connections.Store(&connection{user: Identity{"alice", "second"}, workspace: "target", cancel: cancelAnother}, streamRoute{})
	g.connections.Store(&connection{user: Identity{"bob", "third"}, workspace: "other", cancel: cancelOther}, streamRoute{})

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
	g.connections.Store(&connection{user: Identity{"exiting", "first"}, workspace: "old", cancel: cancelFirst}, streamRoute{})
	g.connections.Store(&connection{user: Identity{"exiting", "second"}, workspace: "other", cancel: cancelSecond}, streamRoute{})
	g.connections.Store(&connection{user: Identity{"remaining", "third"}, workspace: "new", cancel: cancelOther}, streamRoute{})
	g.CloseMember("exiting")
	if first.Err() != context.Canceled || second.Err() != context.Canceled || other.Err() != nil {
		t.Fatal("exit must close every session of the exiting member and leave the other member connected")
	}
}

type gatewayRoundTrip func(*http.Request) (*http.Response, error)

func (fn gatewayRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) {
	return fn(r)
}

func TestGatewayTiming(t *testing.T) {
	const host = "a.apps.bento.example"
	store := &memoryStore{}
	timing := Timing{TicketTTL: 13 * time.Second, SessionTTL: 24 * time.Second, ExchangeTimeout: 3 * time.Second}
	g := &Gateway{
		Timing: timing, Store: store, PortalOrigin: "https://bento.example",
		Identity: func(*http.Request) (Identity, bool) { return Identity{"alice", "login"}, true },
		Active:   func(context.Context, Identity) bool { return true },
		Ready: func(context.Context, string, string) (Binding, bool) {
			return Binding{host, "instance", "1", "http://backend.test", "bootstrap"}, true
		},
	}
	var exchangeStart time.Time
	g.Transport = gatewayRoundTrip(func(r *http.Request) (*http.Response, error) {
		deadline, ok := r.Context().Deadline()
		if !ok || deadline.Before(exchangeStart.Add(timing.ExchangeTimeout)) ||
			deadline.After(time.Now().Add(timing.ExchangeTimeout)) {
			t.Fatalf("unexpected exchange deadline: %v", deadline)
		}
		return &http.Response{StatusCode: http.StatusSeeOther, Header: http.Header{
			"Location": {"./"}, "Set-Cookie": {"dsh-auth-fixture=native; Path=/"},
		}, Body: http.NoBody}, nil
	})
	checkGrant := func(ticket bool, key string, from time.Time, ttl time.Duration) {
		t.Helper()
		raw, ok := store.values.Load(memoryKey{ticket, host, key})
		if !ok {
			t.Fatal("missing persisted grant")
		}
		expiry := raw.(grant).expires
		if expiry.Before(from.Add(ttl)) || expiry.After(time.Now().Add(ttl)) {
			t.Fatalf("unexpected grant expiry: %v", expiry)
		}
	}
	req := httptest.NewRequest("POST", g.PortalOrigin+"/api/v1/workspaces/workspace/access", nil)
	req.SetPathValue("workspaceId", "workspace")
	req.Header.Set("Origin", g.PortalOrigin)
	start := time.Now()
	access := httptest.NewRecorder()
	g.Access(access, req)
	var response struct{ EntryURL string }
	if err := json.Unmarshal(access.Body.Bytes(), &response); access.Code != 200 || err != nil {
		t.Fatalf("access failed: %d (%v)", access.Code, err)
	}
	entryURL, err := url.Parse(response.EntryURL)
	if err != nil {
		t.Fatal(err)
	}
	entry := httptest.NewRequest("GET", entryURL.RequestURI(), nil)
	entry.Host = entryURL.Host
	checkGrant(true, entry.URL.Query().Get("ticket"), start, timing.TicketTTL)
	exchangeStart = time.Now()
	exchange := httptest.NewRecorder()
	g.ServeHTTP(exchange, entry)
	if exchange.Code != 303 {
		t.Fatalf("exchange failed: %d", exchange.Code)
	}
	for _, cookie := range exchange.Result().Cookies() {
		if cookie.Name == sessionCookie {
			checkGrant(false, cookie.Value, exchangeStart, timing.SessionTTL)
			return
		}
	}
	t.Fatal("missing environment session cookie")
}
