package workspace

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

const openTestPath = "/api/v1/workspaces/default"
const openTestOperations = "/api/v1/operations/"

type openTestProvider struct {
	mu       sync.Mutex
	bindings map[environment.Allocation]environment.Observation
	visible  bool
}

func (p *openTestProvider) Ensure(_ context.Context, a environment.Allocation) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.bindings[a] = environment.Observation{
		Allocation: a, DSHReady: true, Volume: a.Key, MountedVolume: a.Key,
		Binding: environment.Binding{Instance: a.Key, Version: a.Key, Target: "http://127.0.0.1:3080", AppURL: "https://" + a.WorkspaceID + ".example.test"},
	}
	return nil
}

func (p *openTestProvider) Inspect(_ context.Context, a environment.Allocation) (environment.Observation, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.visible {
		return environment.Observation{}, nil
	}
	return p.bindings[a], nil
}

func TestConcurrentDefaultOpenHTTP(t *testing.T) {
	provider := &openTestProvider{bindings: make(map[environment.Allocation]environment.Observation)}
	verifyOpenHTTP(t, provider, func() {
		provider.mu.Lock()
		defer provider.mu.Unlock()
		provider.visible = true
	}, func(_ context.Context, state []record) {
		provider.mu.Lock()
		defer provider.mu.Unlock()
		if len(provider.bindings) != len(state) {
			t.Fatalf("provider allocated %d bindings for %d workspaces", len(provider.bindings), len(state))
		}
		for _, r := range state {
			matchOpenBinding(t, r, provider.bindings[r.Allocation])
		}
	})
}

type openHTTPResult struct {
	status   int
	location string
	body     []byte
	err      error
}

func verifyOpenHTTP(t *testing.T, provider environment.Provider, allowReady func(), checkBackend func(context.Context, []record)) {
	t.Helper()
	db, dsn := workspaceTestConnection(t)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	execute := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	execute(Schema)
	for token, member := range map[string]string{"alice-a": "alice", "alice-b": "alice", "bob": "bob"} {
		execute(`INSERT INTO bento_login_sessions (session_id, member_id, expires_at)
 VALUES ($1, $2, now() + interval '1 hour')`, fmt.Sprintf("%x", sha256.Sum256([]byte(token))), member)
	}

	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"issuer": base, "authorization_endpoint": base + "/authorize",
			"token_endpoint": base + "/token", "jwks_uri": base + "/jwks",
		})
	}))
	defer issuer.Close()

	service := Service{DB: db, Provider: provider, Template: "open-test"}
	newReplica := func(pool *sql.DB, arrivals chan<- struct{}, release <-chan struct{}) *httptest.Server {
		replica := httptest.NewUnstartedServer(nil)
		local := service
		local.DB = pool
		identity, err := auth.New(ctx, issuer.URL, "bento", "test", "https://"+replica.Listener.Addr().String(), nil, pool, nil)
		if err != nil {
			replica.Close()
			t.Fatal(err)
		}
		local.ExitSession = identity.FromRequest
		mux := http.NewServeMux()
		local.Register(mux, func(r *http.Request) (string, bool) {
			session, ok := identity.FromRequest(r)
			return session.MemberID, ok
		})
		replica.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Test-Concurrent") == "1" {
				arrivals <- struct{}{}
				select {
				case <-release:
				case <-r.Context().Done():
					return
				}
			}
			mux.ServeHTTP(w, r)
		})
		replica.StartTLS()
		t.Cleanup(replica.Close)
		return replica
	}

	arrivals := make(chan struct{}, 2)
	release := make(chan struct{})
	first := newReplica(db, arrivals, release)
	secondPool, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = secondPool.Close() })
	second := newReplica(secondPool, arrivals, release)

	firstURL, err := url.Parse(first.URL)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(firstURL)
	proxy.Transport = first.Client().Transport
	dropped := make(chan openHTTPResult, 1)
	proxy.ModifyResponse = func(response *http.Response) error {
		if response.Request.Method != http.MethodPost || response.Request.URL.Path != openTestPath+"/open" ||
			response.Request.Header.Get("Idempotency-Key") != "first-tab" {
			return nil
		}
		data, err := io.ReadAll(response.Body)
		dropped <- openHTTPResult{response.StatusCode, response.Header.Get("Location"), data, err}
		return fmt.Errorf("test drops the committed receipt")
	}
	proxy.ErrorHandler = func(http.ResponseWriter, *http.Request, error) { panic(http.ErrAbortHandler) }
	loss := httptest.NewTLSServer(proxy)
	t.Cleanup(loss.Close)

	send := func(server *httptest.Server, method, path, token, key string, concurrent bool) openHTTPResult {
		req, err := http.NewRequestWithContext(ctx, method, server.URL+path, nil)
		if err != nil {
			return openHTTPResult{err: err}
		}
		req.AddCookie(&http.Cookie{Name: "__Host-bento-session", Value: token})
		req.Header.Set("Origin", server.URL)
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		if concurrent {
			req.Header.Set("X-Test-Concurrent", "1")
		}
		response, err := server.Client().Do(req)
		if err != nil {
			return openHTTPResult{err: err}
		}
		defer response.Body.Close()
		data, err := io.ReadAll(response.Body)
		return openHTTPResult{response.StatusCode, response.Header.Get("Location"), data, err}
	}
	expect := func(raw openHTTPResult, status int, result any) {
		t.Helper()
		if raw.err != nil || raw.status != status {
			t.Fatalf("HTTP status %d, want %d (%v): %s", raw.status, status, raw.err, raw.body)
		}
		if result != nil {
			if err := json.Unmarshal(raw.body, result); err != nil {
				t.Fatal(err)
			}
		}
	}
	accepted := func(raw openHTTPResult) operation {
		t.Helper()
		var op operation
		expect(raw, 202, &op)
		if op.Kind != "open" || op.ID == "" || raw.location != openTestOperations+op.ID {
			t.Fatalf("invalid open receipt: %+v, Location=%s", op, raw.location)
		}
		return op
	}
	open := openTestPath + "/open"
	lost := make(chan openHTTPResult, 1)
	otherTab := make(chan openHTTPResult, 1)
	go func() { lost <- send(loss, "POST", open, "alice-a", "first-tab", true) }()
	go func() { otherTab <- send(second, "POST", open, "alice-b", "second-tab", true) }()
	for range 2 {
		select {
		case <-arrivals:
		case <-ctx.Done():
			t.Fatal("both replicas did not receive concurrent requests")
		}
	}
	close(release)
	if raw := <-lost; raw.err == nil {
		t.Fatal("the isolated proxy delivered the receipt to the client")
	}
	var firstOp operation
	select {
	case raw := <-dropped:
		firstOp = accepted(raw)
	case <-ctx.Done():
		t.Fatal("proxy did not receive the durable 202 response")
	}
	original := func(member string) record {
		t.Helper()
		r, err := service.load(ctx, member)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	firstRecord := original("alice")
	tabOp := accepted(<-otherTab)
	replay := accepted(send(second, "POST", open, "alice-a", "first-tab", false))
	if firstOp.ID != tabOp.ID || firstOp.ID != replay.ID || firstRecord.operationID != replay.ID ||
		firstOp.Status != "pending_confirmation" || tabOp.Status != firstOp.Status || replay.Status != firstOp.Status {
		t.Fatalf("same member did not reuse the in-flight operation: %+v, %+v, %+v", firstOp, tabOp, replay)
	}
	location := openTestOperations + firstOp.ID
	var current summary
	expect(send(second, "GET", openTestPath, "alice-a", "", false), 200, &current)
	if current.WorkspaceID != firstRecord.WorkspaceID ||
		(current.EnvironmentState != "ready" && current.OpenOperationID != firstOp.ID) {
		t.Fatalf("default Workspace cannot resume the original operation: %+v", current)
	}

	// The same idempotency key is independent for another member.
	controlOp := accepted(send(first, "POST", open, "bob", "first-tab", false))
	expect(send(second, "GET", location, "bob", "", false), 404, nil)
	allowReady()
	for _, target := range []struct{ member, id string }{{"alice-a", firstOp.ID}, {"bob", controlOp.ID}} {
		for {
			var op operation
			expect(send(second, "GET", openTestOperations+target.id, target.member, "", false), 200, &op)
			if op.ID != target.id || op.Kind != "open" {
				t.Fatalf("unexpected operation result: %+v", op)
			}
			if op.Status == "succeeded" {
				break
			}
			if op.Status != "pending_confirmation" {
				t.Fatalf("unexpected operation status: %s", op.Status)
			}
			select {
			case <-time.After(time.Second):
			case <-ctx.Done():
				t.Fatal("original operation did not confirm readiness")
			}
		}
	}

	alice, bob := original("alice"), original("bob")
	current = summary{}
	expect(send(second, "GET", openTestPath, "alice-a", "", false), 200, &current)
	if current.WorkspaceID != alice.WorkspaceID || current.EnvironmentState != "ready" || current.AppURL == "" || current.OpenOperationID != "" {
		t.Fatalf("unexpected confirmed Workspace: %+v", current)
	}
	if alice.Allocation != firstRecord.Allocation || alice.operationID != firstOp.ID ||
		bob.operationID != controlOp.ID || alice.operationID == bob.operationID || alice.WorkspaceID == bob.WorkspaceID ||
		alice.Key == bob.Key || alice.instance == bob.instance || alice.volume == bob.volume {
		t.Fatal("allocation changed on replay or control member shares a binding")
	}
	bindings := []record{alice, bob}
	checkBackend(ctx, bindings)
	replay = accepted(send(first, "POST", open, "alice-a", "first-tab", false))
	if replay.ID != firstOp.ID || replay.Status != "succeeded" || original("alice") != alice {
		t.Fatalf("confirmed replay changed the operation or binding: %+v", replay)
	}
	checkBackend(ctx, bindings)
	var rows, keys, archived, reopens int
	err = db.QueryRowContext(ctx, `SELECT count(*), (SELECT count(*) FROM workspace_initial_open_key),
 count(*) FILTER (WHERE archived), (SELECT count(*) FROM workspace_reopen_operation) FROM default_workspace`).
		Scan(&rows, &keys, &archived, &reopens)
	if err != nil || rows != 2 || keys != 3 || archived != 0 || reopens != 0 {
		t.Fatalf("unexpected persisted counts: workspaces=%d keys=%d archived=%d reopens=%d (%v)", rows, keys, archived, reopens, err)
	}
}

func matchOpenBinding(t *testing.T, r record, observed environment.Observation) {
	t.Helper()
	if !observed.Confirms(r.Allocation) || observed.Volume != r.volume.String ||
		observed.Instance != r.instance.String || observed.Version != r.version.String || observed.Target != r.target.String {
		t.Fatalf("persisted binding differs from the backend for %s", r.MemberID)
	}
}
