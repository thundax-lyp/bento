package server

import (
	"context"
	"encoding/json"
	"errors"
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
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/operations"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/workspace"
)

const privateAlertFixture = "private-file-and-credential-alert-fixture"

type alertProvider struct {
	recoveryProvider
	reject, storageDown atomic.Bool
	pending             atomic.Bool
}

func (p *alertProvider) Ensure(ctx context.Context, a environment.Allocation) error {
	if p.reject.Load() {
		return errors.Join(environment.BackendRejected, errors.New(privateAlertFixture))
	}
	return p.recoveryProvider.Ensure(ctx, a)
}

func (p *alertProvider) Inspect(ctx context.Context, a environment.Allocation) (environment.Observation, error) {
	if p.storageDown.Load() {
		return environment.Observation{}, errors.Join(environment.ErrStorageUnavailable, errors.New(privateAlertFixture))
	}
	if p.pending.Load() {
		return environment.Observation{}, nil
	}
	return p.recoveryProvider.Inspect(ctx, a)
}

func TestOperationsAlerts(t *testing.T) {
	dsn := os.Getenv("BENTO_AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set BENTO_AUTH_TEST_DATABASE_URL to isolated PostgreSQL")
	}
	db := isolationDatabase(t, dsn)
	issuer := admissionIssuer(t)
	t.Cleanup(issuer.Close)
	type delivery struct{ key, body string }
	events := make(chan delivery, 32)
	var rejectDelivery atomic.Bool
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		events <- delivery{r.Header.Get("Idempotency-Key"), string(body)}
		if rejectDelivery.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(receiver.Close)
	var proxyDown atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case !proxyDown.Load() && r.URL.Query().Get("token") == "workspace-launch-"+strings.SplitN(r.Host, ".", 2)[0]:
			http.SetCookie(w, &http.Cookie{Name: "dsh-auth-test", Value: privateAlertFixture, Path: "/"})
			w.Header().Set("Location", "./")
			w.WriteHeader(http.StatusSeeOther)
		case proxyDown.Load():
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				conn.Close()
			}
		case r.Header.Get("Accept") == "text/event-stream":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: test\n\n")
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(upstream.Close)

	provider := &alertProvider{recoveryProvider: recoveryProvider{targets: map[string]string{}}}
	members := map[auth.Identity]string{}
	for _, id := range []string{"member", "other", "pending", "maintainer", "operator"} {
		members[auth.Identity{Issuer: issuer.URL, Subject: id}] = id
		provider.targets[id] = upstream.URL
	}
	first := httptest.NewUnstartedServer(nil)
	t.Cleanup(first.Close)
	host := first.Listener.Addr().String()
	cfg := config.Config{Origin: "https://" + host, PortalHost: host, Issuer: issuer.URL,
		ClientID: "bento", ClientSecret: "test", Members: members, ConnectionLimit: 5,
		Operators: map[string]bool{"operator": true}, AlertAllocationThreshold: 2, AlertWebhook: receiver.URL,
		Kubernetes: config.Kubernetes{AppDomain: "env.test"}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	spaces := &workspace.Service{DB: db, Provider: provider, Template: "test"}
	handler, err := serverHandler(ctx, cfg, spaces)
	if err != nil {
		t.Fatal(err)
	}
	// A second replica shares the same durable alert and notification state.
	if _, err := serverHandler(ctx, cfg, &workspace.Service{DB: db, Provider: provider, Template: "test"}); err != nil {
		t.Fatal(err)
	}
	go spaces.RunConfirmationCases(ctx)
	first.Config.Handler = handler
	first.StartTLS()
	if _, err := db.Exec("INSERT INTO bento_member_roles (member_id, role) VALUES ('maintainer','maintainer')"); err != nil {
		t.Fatal(err)
	}
	clients := map[string]*http.Client{}
	for _, id := range []string{"member", "other", "pending", "maintainer", "operator"} {
		clients[id] = isolationLogin(t, first, issuer.URL, id, "", http.StatusOK)
	}

	const feed = "/api/v1/maintenance/alerts"
	isolationRequest(t, clients["member"], first, "GET", feed, nil, 403)
	isolationRequest(t, clients["operator"], first, "GET", feed, nil, 403)

	next := func(kind string, resolved bool) delivery {
		t.Helper()
		select {
		case event := <-events:
			if event.key == "" || !strings.Contains(event.body, kind) ||
				strings.Contains(event.body, "resolvedAt") != resolved ||
				strings.Contains(event.body, privateAlertFixture) || strings.Contains(event.body, "workspace-launch-") {
				t.Fatalf("unexpected notification for %s: %s", kind, event.body)
			}
			return event
		case <-time.After(10 * time.Second):
			t.Fatalf("timed out waiting for %s, resolved=%v", kind, resolved)
			return delivery{}
		}
	}
	readback := func(event delivery, scope, state string) {
		t.Helper()
		var record struct {
			ID                             json.Number
			Kind, WorkspaceID, OperationID string
		}
		if err := json.Unmarshal([]byte(event.body), &record); err != nil || record.ID == "" {
			t.Fatalf("invalid alert identifier: %v", err)
		}
		path := feed + "?id=" + record.ID.String()
		isolationRequest(t, clients["member"], first, "GET", path, nil, 403)
		body := string(isolationRequest(t, clients["maintainer"], first, "GET", path, nil, 200))
		var detail struct {
			ID                       json.Number
			WorkspaceID, OperationID string
			Operation                *struct{ Kind string }
		}
		wantKind := "initial_open"
		if strings.HasPrefix(record.OperationID, "binding:") {
			wantKind = "binding_check"
		}
		if err := json.Unmarshal([]byte(body), &detail); err != nil || detail.ID != record.ID ||
			detail.WorkspaceID == "" || detail.WorkspaceID != record.WorkspaceID || detail.OperationID == "" ||
			detail.OperationID != record.OperationID || detail.Operation == nil || detail.Operation.Kind != wantKind {
			t.Fatalf("%s: missing or mismatched original operation", record.Kind)
		}
		if !strings.Contains(body, scope) || !strings.Contains(body, state) || strings.Contains(body, privateAlertFixture) ||
			strings.Contains(body, "workspace-launch-") || strings.Contains(body, upstream.URL) {
			t.Fatalf("unexpected alert detail for %s", state)
		}
	}
	const open = "/api/v1/workspaces/default/open"
	const summary = "/api/v1/workspaces/default"
	provider.reject.Store(true)
	rejectDelivery.Store(true)
	for _, id := range []string{"member", "other"} {
		isolationRequest(t, clients[id], first, "POST", open, nil, 202)
	}
	firstFailure := next("allocation_errors", false)
	rejectDelivery.Store(false)
	if retry := next("allocation_errors", false); retry != firstFailure {
		t.Fatal("receiver retry changed idempotency key or content")
	}
	secondFailure := next("allocation_errors", false)
	readback(firstFailure, "operationId", "initial_open")
	readback(secondFailure, "operationId", "initial_open")
	provider.reject.Store(false)
	for _, id := range []string{"member", "other"} {
		isolationRequest(t, clients[id], first, "POST", open, nil, 202)
		isolationRequest(t, clients[id], first, "GET", summary, nil, 200)
	}
	readback(next("allocation_errors", true), "operationId", "resolvedAt")
	readback(next("allocation_errors", true), "operationId", "resolvedAt")

	var space, original string
	if err := db.QueryRow("SELECT workspace_id, operation_id FROM default_workspace WHERE member_id = 'member'").Scan(&space, &original); err != nil {
		t.Fatal(err)
	}
	var grant struct{ EntryURL string }
	data := isolationRequest(t, clients["member"], first, "POST", "/api/v1/workspaces/"+space+"/access", nil, 200)
	if err := json.Unmarshal(data, &grant); err != nil {
		t.Fatal(err)
	}
	entry, err := url.Parse(grant.EntryURL)
	if err != nil {
		t.Fatal(err)
	}
	gateway := first.Client()
	gateway.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	request := func(path, accept string, cookies []*http.Cookie, status int) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, "GET", first.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = entry.Host
		req.Header.Set("Accept", accept)
		for _, cookie := range cookies {
			req.AddCookie(cookie)
		}
		res, err := gateway.Do(req)
		if err != nil || res.StatusCode != status {
			t.Fatalf("Gateway request: response %v, error %v, want %d", res, err, status)
		}
		t.Cleanup(func() { res.Body.Close() })
		return res
	}
	exchange := request(entry.RequestURI(), "", nil, 303)
	cookies := exchange.Cookies()
	exchange.Body.Close()

	proxyDown.Store(true)
	request("/", "", cookies, 502).Body.Close()
	readback(next("proxy_unavailable", false), space, "initial_open")
	proxyDown.Store(false)
	request("/", "", cookies, 204).Body.Close()
	readback(next("proxy_unavailable", true), space, "healthy_observed")

	provider.storageDown.Store(true)
	isolationRequest(t, clients["member"], first, "GET", summary, nil, 200)
	readback(next("storage_unavailable", false), space, "initial_open")
	provider.storageDown.Store(false)
	isolationRequest(t, clients["member"], first, "GET", summary, nil, 200)
	readback(next("storage_unavailable", true), space, "healthy_observed")

	var streams []*http.Response
	for range 4 {
		streams = append(streams, request("/", "text/event-stream", cookies, 200))
	}
	readback(next("connection_capacity", false), space, original)
	// Simulate an alert opened by the previous release, then let the
	// collector reconcile it on the same pass as (or before) closure.
	res, err := db.Exec("UPDATE bento_operations_alert SET operation_id='' WHERE kind='connection_capacity' AND resolved_at IS NULL")
	if err != nil {
		t.Fatal(err)
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		t.Fatalf("legacy capacity fixture: %d, %v", n, err)
	}
	for _, stream := range streams {
		stream.Body.Close()
	}
	closedCapacity := next("connection_capacity", true)
	readback(closedCapacity, space, "below_capacity_threshold")
	readback(closedCapacity, space, original)

	provider.pending.Store(true)
	isolationRequest(t, clients["pending"], first, "POST", open, nil, 202)
	if _, err := db.Exec("UPDATE default_workspace SET open_accepted_at = now() - interval '16 minutes' WHERE member_id = 'pending'"); err != nil {
		t.Fatal(err)
	}
	readback(next("confirmation_overdue", false), "operationId", `"pending":true`)
	provider.pending.Store(false)
	isolationRequest(t, clients["pending"], first, "GET", summary, nil, 200)
	readback(next("confirmation_overdue", true), "confirmation_case_closed", "initial_binding_recorded")

	// A previously successful allocation develops a separate incident.
	if _, err := db.Exec("UPDATE default_workspace SET binding_mismatch_at=now()-interval '16 minutes' WHERE workspace_id=$1", space); err != nil {
		t.Fatal(err)
	}
	readback(next("confirmation_overdue", false), "binding:"+original+":", `"pending":true`)
	isolationRequest(t, clients["member"], first, "GET", summary, nil, 200)
	readback(next("confirmation_overdue", true), "binding:"+original+":", "binding_rechecked")

	if _, err := db.Exec("UPDATE bento_member_roles SET role = 'member' WHERE member_id = 'maintainer'"); err != nil {
		t.Fatal(err)
	}
	isolationRequest(t, clients["maintainer"], first, "GET", feed, nil, 403)
}

func TestOperationsAlertsKeepNewestObservation(t *testing.T) {
	dsn := os.Getenv("BENTO_AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set BENTO_AUTH_TEST_DATABASE_URL to isolated PostgreSQL")
	}
	db := isolationDatabase(t, dsn)
	if err := initSchema(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO default_workspace (member_id, workspace_id, operation_id, allocation_key, template, version)
 VALUES ('member', 'workspace', 'operation', 'allocation', 'test', 'v1')`); err != nil {
		t.Fatal(err)
	}
	monitor := operations.Monitor{DB: db}
	start := time.Now().Truncate(time.Second)
	monitor.Observe(t.Context(), "proxy_unavailable", "workspace", "v1", false, start)
	monitor.Observe(t.Context(), "proxy_unavailable", "workspace", "v1", false, start.Add(2*time.Second))
	monitor.Observe(t.Context(), "proxy_unavailable", "workspace", "v1", true, start.Add(time.Second))
	var failing bool
	var observed time.Time
	if err := db.QueryRow(`SELECT failing, observed_at FROM bento_dependency_observation
 WHERE kind = 'proxy_unavailable' AND workspace_id = 'workspace'`).Scan(&failing, &observed); err != nil {
		t.Fatal(err)
	}
	if failing || !observed.Equal(start.Add(2*time.Second)) {
		t.Fatalf("delayed failure replaced the latest healthy observation: failing=%v at %s", failing, observed)
	}
}
