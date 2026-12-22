package gateway

import (
	"bufio"
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

func quotaGateway(db *sql.DB, backend string) *Gateway {
	return &Gateway{
		Store:  PostgresStore{DB: db},
		Quota:  NewConnectionQuota(db, 6, func(string, ...any) {}),
		Active: func(_ context.Context, id Identity) bool { return id.SessionID != "revoked" },
		Ready: func(_ context.Context, member, workspace string) (Binding, bool) {
			return quotaBinding(member, backend), member+"-workspace" == workspace
		},
	}
}

func quotaBinding(member, backend string) Binding {
	return Binding{Host: member + ".apps.example", InstanceID: member + "-instance", Version: "1", BackendURL: backend}
}

func TestConnectionQuotaPostgres(t *testing.T) {
	dsn := os.Getenv("BENTO_GATEWAY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set BENTO_GATEWAY_TEST_DATABASE_URL to an isolated PostgreSQL database")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if upstream := os.Getenv("BENTO_QUOTA_TEST_CHILD_UPSTREAM"); upstream != "" {
		proxy := quotaGateway(db, upstream)
		server := httptest.NewServer(proxy)
		fmt.Println(server.URL, proxy.Quota.OwnerID())
		// The parent deliberately kills this instance while a stream is active.
		<-time.After(2 * time.Minute)
		return
	}

	if _, err := db.Exec(Schema); err != nil {
		t.Fatal(err)
	}
	deadStreamClosed := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/handshake-failure":
			http.Error(w, "handshake rejected", http.StatusBadRequest)
		case "/file":
			fmt.Fprint(w, r.Host+" retained bytes")
		case "/ws":
			conn, rw, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			fmt.Fprint(rw, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
			rw.Flush()
			io.Copy(io.Discard, conn)
		default:
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			fmt.Fprint(w, "data: ready\n\n")
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			if r.URL.Path == "/interrupted" {
				close(deadStreamClosed)
			}
		}
	}))
	defer upstream.Close()

	firstGateway := quotaGateway(db, upstream.URL)
	first := httptest.NewServer(firstGateway)
	defer first.Close()
	childCtx, stopChild := context.WithTimeout(t.Context(), time.Minute)
	defer stopChild()
	child := exec.CommandContext(childCtx, os.Args[0], "-test.run=^TestConnectionQuotaPostgres$")
	child.Env = append(os.Environ(), "BENTO_QUOTA_TEST_CHILD_UPSTREAM="+upstream.URL)
	out, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	child.Stderr = os.Stderr
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	waited := false
	defer func() {
		if !waited {
			child.Process.Kill()
			child.Wait()
		}
	}()
	var second, owner string
	if _, err := fmt.Fscan(bufio.NewReader(out), &second, &owner); err != nil {
		t.Fatal(err)
	}

	store := PostgresStore{DB: db}
	grantFor := func(member, session string) string {
		t.Helper()
		binding := quotaBinding(member, upstream.URL)
		key, err := store.put(t.Context(), false, binding.Host, grant{
			user: Identity{member, session}, workspace: member + "-workspace", binding: bindingHash(binding),
		}, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		return key
	}
	alice := []string{grantFor("alice", "one"), grantFor("alice", "two")}
	bob := grantFor("bob", "one")
	revoked := grantFor("alice", "revoked")
	requestCtx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	send := func(target, member, key, route, protocol string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(requestCtx, "GET", target+route, nil)
		if err != nil {
			return nil, err
		}
		req.Host = quotaBinding(member, upstream.URL).Host
		req.Header.Set("X-Member-ID", "another-member")
		switch protocol {
		case "ws":
			req.Header.Set("Origin", "https://"+req.Host)
			req.Header.Set("Connection", "Upgrade")
			req.Header.Set("Upgrade", "websocket")
		case "sse":
			req.Header.Set("Accept", "text/event-stream")
		}
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: key})
		return http.DefaultClient.Do(req)
	}
	expect := func(target, member, key, route, protocol string, status int, body string) {
		t.Helper()
		res, err := send(target, member, key, route, protocol)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != status {
			t.Fatalf("%s returned %d, want %d", route, res.StatusCode, status)
		}
		if body != "" {
			data, err := io.ReadAll(res.Body)
			if err != nil || !strings.Contains(string(data), body) {
				t.Fatalf("%s body = %q, %v", route, data, err)
			}
		}
	}
	waitCount := func(member string, want int) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			var count int
			if err := db.QueryRowContext(requestCtx, "SELECT count(*) FROM gateway_connection_slot WHERE member_id = $1", member).Scan(&count); err != nil {
				t.Fatal(err)
			}
			if count == want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s slots = %d, want %d", member, count, want)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	expect(first.URL, "alice", revoked, "/ws", "ws", http.StatusUnauthorized, "")
	expect(first.URL, "bob", alice[0], "/events", "sse", http.StatusUnauthorized, "")
	waitCount("alice", 0)
	expect(second, "alice", alice[0], "/handshake-failure", "ws", http.StatusBadRequest, "")
	waitCount("alice", 0)

	// An unsuccessful release must retain the reservation for a later retry.
	slot, err := firstGateway.Quota.acquire(requestCtx, "alice", connectionSlot)
	if err != nil {
		t.Fatal(err)
	}
	firstGateway.Quota.closed.Store(slot, "alice")
	releaseCtx, cancelRelease := context.WithCancel(requestCtx)
	cancelRelease()
	firstGateway.Quota.release(releaseCtx, slot, "alice")
	waitCount("alice", 1)
	firstGateway.Quota.retryReleases(requestCtx)
	waitCount("alice", 0)

	interrupted, err := send(second, "alice", alice[0], "/interrupted", "sse")
	if err != nil {
		t.Fatal(err)
	}
	defer interrupted.Body.Close()
	if interrupted.StatusCode != http.StatusOK {
		t.Fatalf("interrupted stream returned %d", interrupted.StatusCode)
	}

	type result struct {
		response *http.Response
		err      error
	}
	var calls sync.WaitGroup
	results := make(chan result, 12)
	for i := range 12 {
		calls.Go(func() {
			target := first.URL
			if i%3 != 0 {
				target = second
			}
			route, protocol := "/events", "sse"
			if i%2 == 0 {
				route, protocol = "/ws", "ws"
			}
			res, err := send(target, "alice", alice[i%2], route, protocol)
			results <- result{res, err}
		})
	}
	calls.Wait()
	close(results)
	var admitted []*http.Response
	for got := range results {
		if got.err != nil {
			t.Error(got.err)
			continue
		}
		defer got.response.Body.Close()
		switch got.response.StatusCode {
		case http.StatusOK, http.StatusSwitchingProtocols:
			admitted = append(admitted, got.response)
		case http.StatusTooManyRequests:
			data, err := io.ReadAll(got.response.Body)
			if err != nil || !strings.Contains(string(data), "member_connection_limit") {
				t.Errorf("quota response = %q, %v", data, err)
			}
		default:
			t.Errorf("unexpected admission status %d", got.response.StatusCode)
		}
	}
	if len(admitted) != 5 {
		t.Fatalf("admitted %d additional connections, want 5", len(admitted))
	}
	waitCount("alice", 6)
	expect(first.URL, "alice", alice[0], "/events", "", http.StatusTooManyRequests, "member_connection_limit")
	expect(second, "bob", bob, "/file", "", http.StatusOK, "bob.apps.example retained bytes")
	expect(first.URL, "bob", bob, "/ws", "ws", http.StatusSwitchingProtocols, "")
	admitted[0].Body.Close()
	waitCount("alice", 5)
	replacement, err := send(second, "alice", alice[0], "/events", "sse")
	if err != nil {
		t.Fatal(err)
	}
	defer replacement.Body.Close()
	if replacement.StatusCode != http.StatusOK {
		t.Fatalf("returned slot could not be reused on another replica: %d", replacement.StatusCode)
	}
	waitCount("alice", 6)
	expect(first.URL, "alice", alice[0], "/ws", "ws", http.StatusTooManyRequests, "member_connection_limit")
	replacement.Body.Close()
	for _, res := range admitted[1:] {
		res.Body.Close()
	}
	waitCount("alice", 1)
	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	child.Wait()
	waited = true
	select {
	case <-deadStreamClosed:
	case <-requestCtx.Done():
		t.Fatal("upstream did not observe interrupted stream closing")
	}
	waitCount("alice", 1)

	// Keep five live streams on the surviving instance. The orphan consumes
	// the sixth slot until the process exit and upstream close are confirmed.
	for range 5 {
		res, err := send(first.URL, "alice", alice[0], "/events", "sse")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("surviving replica returned %d", res.StatusCode)
		}
	}
	expect(first.URL, "alice", alice[1], "/ws", "ws", http.StatusTooManyRequests, "member_connection_limit")
	deleted, err := db.Exec("DELETE FROM gateway_connection_slot WHERE owner_id = $1", owner)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := deleted.RowsAffected(); err != nil || n != 1 {
		t.Fatalf("recovered %d slots, want 1: %v", n, err)
	}
	expect(first.URL, "alice", alice[1], "/ws", "ws", http.StatusSwitchingProtocols, "")
	waitCount("alice", 5)
}

func TestTransferQuotaAcrossReplicas(t *testing.T) {
	dsn := os.Getenv("BENTO_GATEWAY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set BENTO_GATEWAY_TEST_DATABASE_URL to an isolated PostgreSQL database")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(Schema); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	started := make(chan struct{}, 3)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("hold") {
			if _, err := io.Copy(io.Discard, r.Body); err != nil {
				return
			}
			started <- struct{}{}
			select {
			case <-r.Context().Done():
			case <-ctx.Done():
			}
			return
		}
		fmt.Fprint(w, "file")
	}))
	defer upstream.Close()

	first, second := quotaGateway(db, upstream.URL), quotaGateway(db, upstream.URL)
	call := func(ctx context.Context, replica *Gateway, member, route string) *httptest.ResponseRecorder {
		t.Helper()
		binding := quotaBinding(member, upstream.URL)
		key, err := replica.Store.put(ctx, false, binding.Host, grant{
			user:      Identity{MemberID: member, SessionID: member + "-session"},
			workspace: member + "-workspace", binding: bindingHash(binding),
		}, time.Minute)
		if err != nil {
			t.Error(err)
			return httptest.NewRecorder()
		}
		req := httptest.NewRequest(http.MethodPost, "https://"+binding.Host+route, strings.NewReader("file")).WithContext(ctx)
		req.URL.Scheme, req.URL.Host = "", ""
		req.RequestURI = route
		req.Header.Set("Origin", "https://"+binding.Host)
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: key})
		response := httptest.NewRecorder()
		replica.ServeHTTP(response, req)
		return response
	}

	const upload = "/api/session/uploadFileBinary"
	const download = "/api/workspaceFiles/readBytes"
	var transfers sync.WaitGroup
	release := make([]context.CancelFunc, 0, 3)
	defer func() {
		for _, stop := range release {
			stop()
		}
		transfers.Wait()
	}()
	hold := func(replica *Gateway, route string) {
		t.Helper()
		inflight, stop := context.WithCancel(ctx)
		release = append(release, stop)
		transfers.Go(func() { call(inflight, replica, "alice", route+"?hold") })
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("transfer did not reach the upstream")
		}
	}
	hold(first, upload)
	hold(first, download)
	hold(second, download)
	for _, tc := range []struct{ route, code string }{
		{upload, "member_upload_limit"},
		{download, "member_download_limit"},
	} {
		for _, replica := range []*Gateway{first, second} {
			r := call(ctx, replica, "alice", tc.route)
			if r.Code != http.StatusTooManyRequests || !strings.Contains(r.Body.String(), tc.code) {
				t.Errorf("saturated %s: got %d %s", tc.route, r.Code, r.Body.String())
			}
		}
		if r := call(ctx, second, "bob", tc.route); r.Code != http.StatusOK {
			t.Errorf("other member %s: got %d", tc.route, r.Code)
		}
	}
	for _, stop := range release {
		stop()
	}
	transfers.Wait()
	for _, route := range []string{upload, download} {
		if r := call(ctx, second, "alice", route); r.Code != http.StatusOK {
			t.Errorf("retry after cancellation %s: got %d", route, r.Code)
		}
	}
}

// Exercise the periodic retry path with a real blocked PostgreSQL delete.
// A different stream of the same member must keep its quota.
func TestConnectionQuotaRetryAfterBlockedRelease(t *testing.T) {
	dsn := os.Getenv("BENTO_GATEWAY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set BENTO_GATEWAY_TEST_DATABASE_URL to an isolated PostgreSQL database")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(Schema); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	g := quotaGateway(db, "")
	g.Timing.ConnectionCheckInterval = 20 * time.Millisecond
	member := "retry-" + g.Quota.OwnerID()
	defer db.Exec("DELETE FROM gateway_connection_slot WHERE owner_id = $1", g.Quota.OwnerID())
	closed, err := g.Quota.acquire(ctx, member, connectionSlot)
	if err != nil {
		t.Fatal(err)
	}
	live, err := g.Quota.acquire(ctx, member, connectionSlot)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, lockMemberSlots, member); err != nil {
		t.Fatal(err)
	}
	g.Quota.closed.Store(closed, member)
	blocked, stop := context.WithTimeout(ctx, 100*time.Millisecond)
	g.Quota.release(blocked, closed, member)
	stop()
	if _, queued := g.Quota.closed.Load(closed); !queued {
		t.Fatal("lost blocked release")
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	checks, finish := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); g.RunConnectionChecks(checks, db, func(err error) { t.Error(err) }) }()
	defer func() { finish(); <-done }()
	for {
		if _, queued := g.Quota.closed.Load(closed); !queued {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
	var count int
	var remaining string
	if err := db.QueryRowContext(ctx, "SELECT count(*),min(slot_id) FROM gateway_connection_slot WHERE owner_id=$1", g.Quota.OwnerID()).Scan(&count, &remaining); err != nil {
		t.Fatal(err)
	}
	if count != 1 || remaining != live {
		t.Fatalf("unexpected remaining reservations: %d", count)
	}
}
