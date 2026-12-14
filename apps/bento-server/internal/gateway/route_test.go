package gateway

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func TestRemoteRouteRefreshClosesStream(t *testing.T) {
	dsn := os.Getenv("BENTO_GATEWAY_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set BENTO_GATEWAY_TEST_DATABASE_URL")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TEMP TABLE bento_login_sessions (session_id text,member_id text,expires_at timestamptz);
 CREATE TEMP TABLE bento_member_revocations(member_id text);
 CREATE TEMP TABLE default_workspace(workspace_id text,target text,instance text,version text,binding_mismatch_at timestamptz);
 INSERT INTO bento_login_sessions VALUES ('login','alice',now()+interval '1 hour')`)
	closed := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(closed)
	}))
	defer upstream.Close()
	exec("INSERT INTO default_workspace VALUES('alice-workspace',$1,'alice-instance','1',NULL)", upstream.URL)
	store := &memoryStore{}
	a, b := quotaGateway(db, upstream.URL), quotaGateway(db, upstream.URL)
	a.Store, b.Store, b.Quota = store, store, nil
	server := httptest.NewServer(b)
	defer server.Close()
	binding := quotaBinding("alice", upstream.URL)
	key, err := a.Store.put(t.Context(), false, binding.Host, grant{user: Identity{"alice", "login"}, workspace: "alice-workspace", binding: bindingHash(binding)}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), "GET", server.URL+"/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = binding.Host
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: key})
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatal(res.StatusCode)
	}
	check := func() {
		t.Helper()
		if err := b.checkConnections(t.Context(), db); err != nil {
			t.Fatal(err)
		}
	}
	check()
	exec("UPDATE default_workspace SET target='http://127.0.0.1:3000' WHERE workspace_id='alice-workspace'")
	a.CloseWorkspace("alice-workspace")
	select {
	case <-closed:
		t.Fatal("unchanged route closed or local cancellation crossed replicas")
	case <-time.After(50 * time.Millisecond):
	}
	check()
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("old route stream survived remote refresh")
	}
}
