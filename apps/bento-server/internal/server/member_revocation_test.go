package server

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/workspace"
)

func TestMemberRevocationAcrossGateways(t *testing.T) {
	dsn := os.Getenv("BENTO_AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set BENTO_AUTH_TEST_DATABASE_URL for the isolated two-Gateway regression")
	}
	dsn = isolationDatabaseDSN(t, dsn)
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()

	issuer := admissionIssuer(t)
	defer issuer.Close()
	upstream := httptest.NewServer(http.HandlerFunc(revocationUpstream))
	defer upstream.Close()
	provider := &browserExitProvider{upstream: upstream.URL}
	provider.release.Store(true)
	const filename, contents = "original.txt", "retained before revocation\n"
	volumePath := t.TempDir()
	if err := os.WriteFile(filepath.Join(volumePath, filename), []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	edge := httptest.NewUnstartedServer(nil)
	defer edge.Close()
	host := edge.Listener.Addr().String()
	cfg := config.Config{
		Origin: "https://" + host, PortalHost: host, Issuer: issuer.URL,
		ClientID: "bento", ClientSecret: "test", Retention: time.Hour,
		Members: map[auth.Identity]string{
			{Issuer: issuer.URL, Subject: "operator"}: "revocation-operator",
			{Issuer: issuer.URL, Subject: "alice"}:    "revocation-alice",
			{Issuer: issuer.URL, Subject: "bob"}:      "revocation-bob",
		},
		Operators: map[string]bool{"revocation-operator": true},
	}
	cfg.Kubernetes.AppDomain = "env.test"
	var replicas [2]http.Handler
	var databases [2]*sql.DB
	var services [2]*workspace.Service
	for i := range replicas {
		db, err := sql.Open("postgres", dsn)
		if err != nil {
			t.Fatal(err)
		}
		databases[i] = db
		defer db.Close()
		spaces := &workspace.Service{
			DB: db, Provider: provider, Template: "test",
			Retrier: revocationRetrier{volumePath},
			VerifyRetained: func(_ context.Context, target environment.StopTarget) error {
				if target.MemberID != "revocation-alice" || target.Volume != "test-volume" {
					return environment.ErrRetainedVolumeUnverified
				}
				return nil
			},
		}
		services[i] = spaces
		replicas[i], err = serverHandler(ctx, cfg, spaces)
		if err != nil {
			t.Fatal(err)
		}
	}
	edge.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Test-Replica", "0")
		if r.Header.Get("X-Test-Route") == "1" {
			w.Header().Set("X-Test-Replica", "1")
			replicas[1].ServeHTTP(w, r)
			return
		}
		replicas[0].ServeHTTP(w, r)
	})
	edge.StartTLS()
	portal, err := url.Parse(edge.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := *edge.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	call := func(replica int, method, authority, path string, cookies []*http.Cookie, upgrade bool, body string, want int) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, edge.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Host = authority
		req.Header.Set("X-Test-Route", fmt.Sprint(replica))
		for _, cookie := range cookies {
			req.AddCookie(cookie)
		}
		if method == http.MethodPost {
			req.Header.Set("Origin", edge.URL)
			req.Header.Set("Idempotency-Key", "test-revoke")
			req.Header.Set("Content-Type", "application/json")
		}
		if upgrade {
			req.Header.Set("Origin", "https://"+authority)
			req.Header.Set("Connection", "Upgrade")
			req.Header.Set("Upgrade", "websocket")
			req.Header.Set("Sec-WebSocket-Version", "13")
			req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatalf("%s via replica %d: %v", method, replica, err)
		}
		t.Cleanup(func() { res.Body.Close() })
		if res.StatusCode != want || res.Header.Get("X-Test-Replica") != fmt.Sprint(replica) {
			t.Fatalf("%s via replica %d: got HTTP %d on replica %q, want %d",
				method, replica, res.StatusCode, res.Header.Get("X-Test-Replica"), want)
		}
		return res
	}
	ticket := func(workspace string, cookies []*http.Cookie) *url.URL {
		t.Helper()
		res := call(0, "POST", host, "/api/v1/workspaces/"+workspace+"/access", cookies, false, "", 200)
		defer res.Body.Close()
		var entry struct{ EntryURL string }
		if err := json.NewDecoder(res.Body).Decode(&entry); err != nil {
			t.Fatal(err)
		}
		target, err := url.Parse(entry.EntryURL)
		if err != nil || target.Host != workspace+".env.test" {
			t.Fatal("access did not issue the expected Workspace entry")
		}
		return target
	}
	redeem := func(entry *url.URL) []*http.Cookie {
		res := call(1, "GET", entry.Host, entry.RequestURI(), nil, false, "", 303)
		defer res.Body.Close()
		return res.Cookies()
	}
	alice := isolationLogin(t, edge, issuer.URL, "alice", "", 200)
	bob := isolationLogin(t, edge, issuer.URL, "bob", "", 200)
	operator := isolationLogin(t, edge, issuer.URL, "operator", "", 200)
	aliceSpace := isolationOpen(t, edge, alice)
	bobSpace := isolationOpen(t, edge, bob)
	oldEntries := []*url.URL{ticket(aliceSpace, alice.Jar.Cookies(portal)), ticket(aliceSpace, alice.Jar.Cookies(portal))}
	aliceEnv := redeem(ticket(aliceSpace, alice.Jar.Cookies(portal)))
	bobEnv := redeem(ticket(bobSpace, bob.Jar.Cookies(portal)))
	aliceHost, bobHost := aliceSpace+".env.test", bobSpace+".env.test"

	type disconnect struct {
		at  time.Time
		err error
	}
	var disconnects [2]chan disconnect
	var unaffected [2]io.ReadWriteCloser
	for i := range disconnects {
		stream := call(i, "GET", aliceHost, "/api/remote.mux", aliceEnv, true, "", 101).Body
		defer stream.Close()
		revocationEcho(t, stream.(io.ReadWriteCloser))
		disconnects[i] = make(chan disconnect, 1)
		go func() {
			_, err := stream.Read(make([]byte, 1))
			disconnects[i] <- disconnect{time.Now(), err}
		}()
		unaffected[i] = call(i, "GET", bobHost, "/api/remote.mux", bobEnv, true, "", 101).Body.(io.ReadWriteCloser)
		defer unaffected[i].Close()
		revocationEcho(t, unaffected[i])
	}

	// Only replica 0 receives the operations request and its local callback.
	// Replica 1 receives no signal and must enforce the durable exit itself.
	res := call(0, "POST", host, "/api/v1/ops/members/revocation-alice/exit",
		operator.Jar.Cookies(portal), false, `{"reason":"isolated revocation acceptance"}`, 202)
	var receipt struct {
		EffectiveAt time.Time
		MemberState string
		OperationID string
	}
	err = json.NewDecoder(res.Body).Decode(&receipt)
	res.Body.Close()
	if err != nil || receipt.EffectiveAt.IsZero() || receipt.MemberState != "revoked" || receipt.OperationID == "" {
		t.Fatalf("invalid exit receipt: %+v (%v)", receipt, err)
	}
	deadline, stop := context.WithDeadline(ctx, receipt.EffectiveAt.Add(30*time.Second))
	defer stop()
	for i := range replicas {
		call(i, "GET", aliceHost, "/", aliceEnv, false, "", 401).Body.Close()
		call(i, "GET", aliceHost, "/api/remote.mux", aliceEnv, true, "", 401).Body.Close()
		call(i, "POST", host, "/api/v1/workspaces/"+aliceSpace+"/access",
			alice.Jar.Cookies(portal), false, "", 401).Body.Close()
	}
	// Tickets are single-use. Submit a distinct pre-exit ticket on each replica.
	for i, entry := range oldEntries {
		call(i, "GET", entry.Host, entry.RequestURI(), nil, false, "", 404).Body.Close()
	}
	for i, done := range disconnects {
		select {
		case result := <-done:
			elapsed := result.at.Sub(receipt.EffectiveAt)
			if !errors.Is(result.err, io.EOF) || elapsed < 0 || elapsed > 30*time.Second {
				t.Fatalf("replica %d disconnected at %s after revocation: %v", i, elapsed, result.err)
			}
			t.Logf("replica %d closed upgraded stream %s after persisted revocation", i, elapsed)
		case <-deadline.Done():
			t.Fatalf("replica %d retained the revoked connection past the deadline", i)
		}
		revocationEcho(t, unaffected[i])
		call(i, "GET", bobHost, "/", bobEnv, false, "", 200).Body.Close()
	}
	// Start the close worker only after the disconnect proof, so the test
	// cannot attribute the remote disconnection to upstream shutdown.
	workers, stopWorkers := context.WithCancel(ctx)
	closeDone, retrievalDone := make(chan struct{}), make(chan struct{})
	go func() { defer close(closeDone); services[0].RunCloseOperations(workers) }()
	go func() { defer close(retrievalDone); services[0].RunRetrievalOperations(workers) }()
	defer func() { stopWorkers(); <-closeDone; <-retrievalDone }()
	opsCookies := operator.Jar.Cookies(portal)
	readBody := func(res *http.Response) []byte {
		t.Helper()
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	waitForOperation := func(id string, field []byte) {
		t.Helper()
		limit := time.Now().Add(10 * time.Second)
		for time.Now().Before(limit) {
			res := call(1, "GET", host, "/api/v1/operations/"+id, opsCookies, false, "", 200)
			if bytes.Contains(readBody(res), field) {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("operation did not reach %s", field)
	}
	waitForOperation(receipt.OperationID, []byte(`"workspaceState":"retained"`))
	const reference = `"ticketId":"BEN-01-04","claimantVerificationRef":"fixture-operator"`
	order := call(1, "POST", host, "/api/v1/ops/workspaces/"+aliceSpace+"/retrievals", opsCookies, false,
		`{"relativePath":"original.txt","reason":"isolated retention check",`+reference+`}`, 202)
	var retrieval struct{ OperationID string }
	if err := json.Unmarshal(readBody(order), &retrieval); err != nil || retrieval.OperationID == "" {
		t.Fatalf("invalid retrieval receipt: %v", err)
	}
	waitForOperation(retrieval.OperationID, []byte(`"cleanup":"confirmed"`))
	claim := "/api/v1/ops/retrievals/" + retrieval.OperationID + "/claims"
	call(1, "POST", host, claim, bob.Jar.Cookies(portal), false, "{"+reference+"}", 403).Body.Close()
	file := call(1, "POST", host, claim, opsCookies, false, "{"+reference+"}", 200)
	if got := string(readBody(file)); got != contents {
		t.Fatal("authorized retrieval did not return the original fixture file")
	}
	var storedSpace, volume string
	if err := databases[1].QueryRowContext(ctx, `SELECT w.workspace_id, w.volume
FROM default_workspace w JOIN workspace_member_exit e USING (workspace_id)
WHERE w.member_id = 'revocation-alice' AND NOT w.archived AND e.retain_until > now()`).
		Scan(&storedSpace, &volume); err != nil || storedSpace != aliceSpace || volume != "test-volume" {
		t.Fatalf("original Workspace binding was not retained: id=%q volume=%q err=%v", storedSpace, volume, err)
	}
}

func revocationUpstream(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("token") == "browser-test" {
		http.SetCookie(w, &http.Cookie{Name: "dsh-auth-test", Value: "isolated"})
		w.Header().Set("Location", "./")
		w.WriteHeader(http.StatusSeeOther)
		return
	}
	if r.Header.Get("Upgrade") != "websocket" {
		w.WriteHeader(http.StatusOK)
		return
	}
	conn, wire, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	defer conn.Close()
	_, _ = wire.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
	if wire.Flush() == nil {
		_, _ = io.Copy(conn, wire)
	}
}

func revocationEcho(t *testing.T, stream io.ReadWriteCloser) {
	t.Helper()
	probe := []byte("fixture stream probe")
	if _, err := stream.Write(probe); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(probe))
	if _, err := io.ReadFull(stream, got); err != nil || !bytes.Equal(got, probe) {
		t.Fatalf("upgraded stream failed echo: %q (%v)", got, err)
	}
}

type revocationRetrier struct{ volumePath string }

func (r revocationRetrier) Retrieve(_ context.Context, target environment.RetrievalTarget, out io.Writer) (environment.RetrievalResult, error) {
	if target.RelativePath != "original.txt" || target.Released.Volume != "test-volume" {
		return environment.RetrievalResult{Cleanup: "not_started"}, errors.New("unexpected retained file binding")
	}
	file, err := os.Open(filepath.Join(r.volumePath, target.RelativePath))
	if err != nil {
		return environment.RetrievalResult{Cleanup: "not_started"}, err
	}
	defer file.Close()
	_, err = io.Copy(out, file)
	return environment.RetrievalResult{JobUID: "fixture-read", Cleanup: "confirmed"}, err
}

func (revocationRetrier) CleanRetrieval(context.Context, environment.RetrievalTarget) (string, error) {
	return "fixture-read", nil
}
