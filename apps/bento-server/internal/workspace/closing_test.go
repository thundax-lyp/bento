package workspace

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/lib/pq"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

func workspaceTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, _ := workspaceTestConnection(t)
	return db
}

func workspaceTestConnection(t *testing.T) (*sql.DB, string) {
	t.Helper()
	dsn := os.Getenv("BENTO_WORKSPACE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set BENTO_WORKSPACE_TEST_DATABASE_URL to an isolated PostgreSQL connection URL")
	}
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	schema := "workspace_test_" + strings.ToLower(rand.Text())
	if _, err := admin.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec("DROP SCHEMA " + schema + " CASCADE") })
	database, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	query := database.Query()
	query.Set("search_path", schema)
	database.RawQuery = query.Encode()
	db, err := sql.Open("postgres", database.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(auth.Schema); err != nil {
		t.Fatal(err)
	}
	return db, database.String()
}

type releaseOnlyProvider struct {
	environment.Provider
}

func (releaseOnlyProvider) CloseCapabilities() environment.CloseCapabilities {
	return environment.CloseCapabilities{Release: true}
}

func TestCloseWorkspaceOperations(t *testing.T) {
	db := workspaceTestDB(t)
	if _, err := db.Exec(`CREATE TABLE default_workspace (
 member_id text PRIMARY KEY, workspace_id text UNIQUE NOT NULL,
 operation_id text UNIQUE NOT NULL, allocation_key text UNIQUE NOT NULL,
 template text NOT NULL, volume text, instance text, version text, target text
)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO default_workspace
 (member_id, workspace_id, operation_id, allocation_key, template, volume, instance, version, target)
 VALUES ('alice','alice-work','alice-open','alice-key','v1','original','pod','version','target'),
        ('bob','bob-work','bob-open','bob-key','v1','other','pod-b','version','target-b')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(Schema); err != nil {
		t.Fatal(err)
	}
	var notifications atomic.Int64
	service := Service{DB: db, CloseWorkspace: func(id string) {
		var closing bool
		err := db.QueryRow("SELECT closing FROM default_workspace WHERE workspace_id = $1", id).Scan(&closing)
		if err != nil || !closing {
			t.Errorf("notification before commit for %s: %v", id, err)
		}
		notifications.Add(1)
	}}
	mux := http.NewServeMux()
	service.Register(mux, func(r *http.Request) (auth.Session, error) {
		return auth.Session{MemberID: r.Header.Get("X-Test-Identity")}, nil
	})
	request := func(method, path, member, key, origin string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "https://portal.example"+path, nil)
		req.Header.Set("X-Test-Identity", member)
		req.Header.Set("Idempotency-Key", key)
		req.Header.Set("Origin", origin)
		out := httptest.NewRecorder()
		mux.ServeHTTP(out, req)
		return out
	}
	const portal = "https://portal.example"
	const base = "/api/v1/workspaces/"
	for _, tc := range []struct {
		member, path, key, origin string
		want                      int
	}{
		{"", "alice-work/stop", "retry", portal, 401},
		{"bob", "alice-work/stop", "retry", portal, 404},
		{"alice", "missing/stop", "retry", portal, 404},
		{"alice", "alice-work/stop", "", portal, 400},
		{"alice", "alice-work/stop", "retry", "https://foreign.example", 403},
	} {
		if got := request("POST", base+tc.path, tc.member, tc.key, tc.origin).Code; got != tc.want {
			t.Errorf("%+v returned %d", tc, got)
		}
	}
	limited := service
	limited.Provider = releaseOnlyProvider{}
	limitedMux := http.NewServeMux()
	limited.Register(limitedMux, func(r *http.Request) (auth.Session, error) {
		return auth.Session{MemberID: r.Header.Get("X-Test-Identity")}, nil
	})
	for member, want := range map[string]int{"alice": 409, "bob": 404} {
		req := httptest.NewRequest("POST", portal+base+"alice-work/stop", nil)
		req.Header.Set("X-Test-Identity", member)
		req.Header.Set("Idempotency-Key", "retry")
		out := httptest.NewRecorder()
		limitedMux.ServeHTTP(out, req)
		if out.Code != want || (member == "alice" && !strings.Contains(out.Body.String(), "provider_operation_unsupported")) ||
			out.Header().Get("Location") != "" {
			t.Fatalf("unsupported stop returned %d %s to %s", out.Code, out.Body, member)
		}
	}
	var changed bool
	if err := db.QueryRow(`SELECT closing OR released OR EXISTS (SELECT 1 FROM workspace_close_operation)
 FROM default_workspace WHERE workspace_id = 'alice-work'`).Scan(&changed); err != nil || changed || notifications.Load() != 0 {
		t.Fatalf("unsupported stop changed Workspace state: %t, %v", changed, err)
	}
	results := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() { results <- request("POST", base+"alice-work/stop", "alice", "retry", portal) }()
	}
	first, second := <-results, <-results
	location := first.Header().Get("Location")
	if first.Code != 202 || second.Code != 202 || location == "" || second.Header().Get("Location") != location || first.Body.String() != second.Body.String() {
		t.Fatalf("same-key concurrent stop did not replay: %d %d", first.Code, second.Code)
	}
	for path, key := range map[string]string{"alice-work/release": "retry", "alice-work/stop": "different", "default/open": "reopen"} {
		if got := request("POST", base+path, "alice", key, portal).Code; got != 409 {
			t.Errorf("%s during close returned %d", path, got)
		}
	}
	if got := request("GET", location, "bob", "", "").Code; got != 404 {
		t.Fatalf("cross-owner operation lookup returned %d", got)
	}
	lookup := request("GET", location, "alice", "", "")
	var op operation
	if lookup.Code != 200 || json.Unmarshal(lookup.Body.Bytes(), &op) != nil || op.Kind != "stop" || op.Status != "accepted" {
		t.Fatalf("unexpected persisted operation: %s", lookup.Body)
	}
	summary := request("GET", base+"default", "alice", "", "")
	if summary.Code != 200 || !strings.Contains(summary.Body.String(), `"environmentState":"closing"`) || strings.Contains(summary.Body.String(), "appUrl") {
		t.Fatalf("closing workspace advertised access: %s", summary.Body)
	}
	if _, ok := service.Ready(context.Background(), "alice", "alice-work"); ok {
		t.Fatal("closing workspace is still ready")
	}
	if got := request("POST", base+"bob-work/release", "bob", "retry", portal); got.Code != 202 || !strings.Contains(got.Body.String(), `"kind":"release","status":"accepted"`) {
		t.Fatalf("independent release: %d %s", got.Code, got.Body)
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM workspace_close_operation").Scan(&count); err != nil || count != 2 {
		t.Fatalf("unexpected operation count %d: %v", count, err)
	}
	var volume string
	if err := db.QueryRow("SELECT volume FROM default_workspace WHERE workspace_id = 'alice-work'").Scan(&volume); err != nil || volume != "original" || notifications.Load() != 3 {
		t.Fatalf("volume or notifications incorrect: %q, %d, %v", volume, notifications.Load(), err)
	}

	if _, err := db.Exec(`INSERT INTO default_workspace (member_id, workspace_id, operation_id, allocation_key, template)
 VALUES ('charlie','charlie-work','charlie-open','charlie-key','v1')`); err != nil {
		t.Fatal(err)
	}
	started, resume := make(chan struct{}), make(chan struct{})
	var ready bool
	done := make(chan struct{})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	service.Provider = delayedObservation{started, resume}
	go func() {
		_, ready = service.Ready(ctx, "charlie", "charlie-work")
		close(done)
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("provider observation did not start")
	}
	_, err := service.close(ctx, "charlie", "charlie-work", "late-binding", "stop")
	close(resume)
	<-done
	if err != nil || ready {
		t.Fatalf("an observation in flight reopened a closing environment: ready=%t err=%v", ready, err)
	}
}

type delayedObservation struct{ started, resume chan struct{} }

func (delayedObservation) Ensure(context.Context, environment.Allocation) error { return nil }

func (d delayedObservation) Inspect(ctx context.Context, allocation environment.Allocation) (environment.Observation, error) {
	close(d.started)
	select {
	case <-d.resume:
		return environment.Observation{
			Allocation: allocation, Volume: "original", MountedVolume: "original", DSHReady: true,
			Binding: environment.Binding{Instance: "pod", Version: "sandbox", Target: "http://10.0.0.1", AppURL: "https://app.example"},
		}, nil
	case <-ctx.Done():
		return environment.Observation{}, ctx.Err()
	}
}

func TestOpenOperationPollDoesNotRetryAfterClose(t *testing.T) {
	for _, kind := range []string{"stop", "release"} {
		t.Run(kind, func(t *testing.T) {
			db := workspaceTestDB(t)
			if _, err := db.Exec(Schema + `
 INSERT INTO default_workspace (member_id, workspace_id, operation_id, allocation_key, template)
 VALUES ('alice','workspace','open','allocation','dsh');`); err != nil {
				t.Fatal(err)
			}
			mux := http.NewServeMux()
			provider := &pollCloseProvider{inspect: func() {
				// Accept close after the poll loaded the unbound row but before Inspect returns.
				req := httptest.NewRequest(http.MethodPost, "/api/v1/workspaces/workspace/"+kind, nil)
				req.Header.Set("Idempotency-Key", "close")
				out := httptest.NewRecorder()
				mux.ServeHTTP(out, req)
				if out.Code != http.StatusAccepted {
					t.Fatalf("close returned %d: %s", out.Code, out.Body.String())
				}
			}}
			Service{DB: db, Provider: provider}.Register(mux, func(*http.Request) (auth.Session, error) {
				return auth.Session{MemberID: "alice"}, nil
			})
			out := httptest.NewRecorder()
			mux.ServeHTTP(out, httptest.NewRequest(http.MethodGet, "/api/v1/operations/open", nil))
			var got operation
			if err := json.Unmarshal(out.Body.Bytes(), &got); err != nil || out.Code != http.StatusOK ||
				got != (operation{ID: "open", Kind: "open", Status: "pending_confirmation"}) {
				t.Fatalf("unexpected poll response: %d %s", out.Code, out.Body.String())
			}
			if provider.ensures != 0 {
				t.Fatalf("poll called Ensure %d times after close was accepted", provider.ensures)
			}
		})
	}
}

type pollCloseProvider struct {
	exitInitialProvider
	inspect func()
}

func (p *pollCloseProvider) Inspect(context.Context, environment.Allocation) (environment.Observation, error) {
	p.inspect()
	return environment.Observation{}, nil
}
