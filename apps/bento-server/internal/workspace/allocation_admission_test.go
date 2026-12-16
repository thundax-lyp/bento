package workspace

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/gateway"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/testfixture"
)

type countedAllocationProvider struct {
	environment.Provider
	calls atomic.Int32
}

func (p *countedAllocationProvider) Ensure(ctx context.Context, a environment.Allocation) error {
	p.calls.Add(1)
	return p.Provider.Ensure(ctx, a)
}

func (p *countedAllocationProvider) Inspect(ctx context.Context, a environment.Allocation) (environment.Observation, error) {
	p.calls.Add(1)
	return p.Provider.Inspect(ctx, a)
}

func TestAllocationMaintenanceHTTP(t *testing.T) {
	provider := &openTestProvider{bindings: make(map[environment.Allocation]environment.Observation), visible: true}
	verifyAllocationMaintenance(t, provider, func(int) {})
}

func TestAllocationMaintenanceKubernetesHTTP(t *testing.T) {
	config := os.Getenv("BENTO_MAINTENANCE_TEST_KUBECONFIG")
	if config == "" {
		t.Skip("requires a dedicated BEN-13-03 K3s cluster")
	}
	image := os.Getenv("BENTO_MAINTENANCE_TEST_IMAGE")
	if !strings.HasPrefix(image, testfixture.Name(t, "ben1303")+"-") || os.Getenv("BENTO_WORKSPACE_TEST_DATABASE_URL") == "" {
		t.Fatal("requires a dedicated test image and database")
	}
	namespace := "bento-maintenance-" + strings.ToLower(rand.Text())
	run := func(args ...string) string {
		t.Helper()
		// Cleanup must still run after t.Context() is canceled.
		ctx, cancel := context.WithTimeout(context.Background(), 70*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "kubectl", append([]string{"--kubeconfig", config, "--context", "default",
			"--request-timeout=15s", "-n", namespace}, args...)...)
		data, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("kubectl %s: %v (%s)", args[0], err, data)
		}
		return strings.TrimSpace(string(data))
	}
	if got := run("get", "nodes", "-o", "name"); got != "node/"+testfixture.Name(t, "ben1303") {
		t.Fatalf("wrong test cluster: %q", got)
	}
	run("create", "namespace", namespace)
	t.Cleanup(func() {
		if t.Failed() {
			t.Log(run("get", "events", "--sort-by=.lastTimestamp"))
		}
		run("delete", "namespace", namespace, "--timeout=60s")
	})

	provider := environment.Kubernetes{Kubeconfig: config, Context: "default", Namespace: namespace,
		Template: "maintenance", Image: image, StorageClass: "bento-maintenance-csi",
		Capacity: "1Gi", AppDomain: "example.test", Port: 3080}
	var originalPod string
	verifyAllocationMaintenance(t, provider, func(want int) {
		for _, resource := range []string{"pvc", "sandboxes.agents.x-k8s.io", "pod"} {
			if got := len(strings.Fields(run("get", resource, "-o", "name"))); got != want {
				t.Fatalf("%s count = %d, want %d", resource, got, want)
			}
		}
		const proof = "Workspace data across maintenance"
		if want == 1 {
			originalPod = run("get", "pod", "-o", "name")
			run("exec", originalPod, "-c", "dsh", "--", "sh", "-ec", `printf %s "$1" >/workspace/maintenance-proof`, "sh", proof)
		} else if got := run("exec", originalPod, "-c", "dsh", "--", "cat", "/workspace/maintenance-proof"); got != proof {
			t.Fatalf("existing Workspace data changed: %q", got)
		}
		t.Logf("verified %d PVCs, Sandboxes and Pods in the dedicated Kubernetes namespace", want)
	})
}

func verifyAllocationMaintenance(t *testing.T, backend environment.Provider, checkResources func(int)) {
	t.Helper()
	db, dsn := workspaceTestConnection(t)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	execute := func(sql string) {
		t.Helper()
		if _, err := db.ExecContext(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	execute(Schema + gateway.Schema)
	second, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	provider := &countedAllocationProvider{Provider: backend}
	newReplica := func(pool *sql.DB) *httptest.Server {
		mux := http.NewServeMux()
		server := httptest.NewTLSServer(mux)
		t.Cleanup(server.Close)
		spaces := Service{DB: pool, Provider: provider, Template: "maintenance"}
		identity := func(r *http.Request) (auth.Session, error) {
			member := r.Header.Get("X-Test-Member")
			if member != "active" && member != "pending" && member != "waiting" {
				return auth.Session{}, sql.ErrNoRows
			}
			return auth.Session{MemberID: member}, nil
		}
		spaces.Register(mux, identity)
		proxy := gateway.Gateway{
			PortalOrigin: server.URL, Store: gateway.PostgresStore{DB: pool},
			Identity: func(r *http.Request) (gateway.Identity, bool) {
				session, err := identity(r)
				return gateway.Identity{MemberID: session.MemberID, SessionID: "test-session"}, err == nil
			},
			Active: func(context.Context, gateway.Identity) bool { return true },
			Ready: func(ctx context.Context, member, id string) (gateway.Binding, bool) {
				b, ready := spaces.Ready(ctx, member, id)
				u, err := url.Parse(b.AppURL)
				if err != nil {
					return gateway.Binding{}, false
				}
				return gateway.Binding{Host: u.Host, InstanceID: b.Instance, Version: b.Version,
					BackendURL: b.Target, LaunchToken: b.LaunchToken}, ready
			},
		}
		mux.HandleFunc("POST /api/v1/workspaces/{workspaceId}/access", proxy.Access)
		return server
	}
	replicaA, replicaB := newReplica(db), newReplica(second)
	send := func(replica *httptest.Server, member, method, path, key string, want int, result any) string {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, replica.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Test-Member", member)
		req.Header.Set("Origin", replica.URL)
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		res, err := replica.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != want {
			t.Fatalf("%s %s as %s: %d, want %d: %s (%v)", method, path, member, res.StatusCode, want, body, err)
		}
		if result != nil && json.Unmarshal(body, result) != nil {
			t.Fatalf("invalid response: %s", body)
		}
		return res.Header.Get("Location")
	}
	openPath := openTestPath + "/open"
	open := func(replica *httptest.Server, member, key string) string {
		t.Helper()
		var receipt operation
		location := send(replica, member, "POST", openPath, key, 202, &receipt)
		if receipt.ID == "" || receipt.Kind != "open" || location != openTestOperations+receipt.ID {
			t.Fatalf("invalid open receipt: %+v, %q", receipt, location)
		}
		return location
	}
	waitReady := func(replica *httptest.Server, member, location string) summary {
		t.Helper()
		for {
			var op struct {
				operation
				FailureStage string
			}
			send(replica, member, "GET", location, "", 200, &op)
			if openTestOperations+op.ID != location {
				t.Fatalf("operation changed: %+v", op)
			}
			if op.Status == "succeeded" {
				break
			}
			if op.Status != "pending_confirmation" {
				t.Fatalf("unexpected open state: %+v", op)
			}
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-time.After(time.Second):
			}
		}
		var current summary
		send(replica, member, "GET", openTestPath, "", 200, &current)
		if current.WorkspaceID == "" || current.EnvironmentState != "ready" || current.AppURL == "" {
			t.Fatalf("unexpected Workspace: %+v", current)
		}
		return current
	}

	// Begin with a fresh deployment whose Provider is installed but closed
	// to new allocations. Both replicas must enforce the admission state.
	execute(`UPDATE workspace_allocation_admission SET enabled = false WHERE backend = 'kubernetes'`)
	for _, replica := range []*httptest.Server{replicaA, replicaB} {
		var problem map[string]string
		if receipt := send(replica, "active", "POST", openPath, "active-open", 503, &problem); receipt != "" ||
			problem["code"] != allocationPausedCode {
			t.Fatalf("closed Provider returned an unexpected open result: %q, %v", receipt, problem)
		}
	}
	var initialWorkspaces int
	err = db.QueryRowContext(ctx, `SELECT count(*) FROM default_workspace`).Scan(&initialWorkspaces)
	if err != nil || initialWorkspaces != 0 || provider.calls.Load() != 0 {
		t.Fatalf("closed Provider acquired resources: rows=%d calls=%d err=%v", initialWorkspaces, provider.calls.Load(), err)
	}
	execute(`UPDATE workspace_allocation_admission SET enabled = true WHERE backend = 'kubernetes'`)
	activeReceipt := open(replicaA, "active", "active-open")
	active := waitReady(replicaB, "active", activeReceipt)
	checkResources(1)
	pendingReceipt := open(replicaA, "pending", "pending-open")
	execute(`UPDATE workspace_allocation_admission SET enabled = false WHERE backend = 'kubernetes'`)
	// Re-running startup migration on a different replica must preserve maintenance.
	execute(Schema)
	before := provider.calls.Load()
	for _, replica := range []*httptest.Server{replicaA, replicaB} {
		var paused summary
		send(replica, "waiting", "GET", openTestPath, "", 200, &paused)
		if paused.WorkspaceState != "uninitialized" || paused.EnvironmentState != "allocation_paused" ||
			paused.WorkspaceID != "" || paused.OpenOperationID != "" || paused.AppURL != "" {
			t.Fatalf("unexpected maintenance summary: %+v", paused)
		}
		var problem map[string]string
		if location := send(replica, "waiting", "POST", openPath, "waiting-open", 503, &problem); location != "" ||
			problem["code"] != allocationPausedCode {
			t.Fatalf("rejected open returned a receipt or the wrong reason: %q, %v", location, problem)
		}
	}
	// The previous version uses this same INSERT without consulting an admission setting.
	const previousInsert = `INSERT INTO default_workspace
 (member_id, workspace_id, operation_id, allocation_key, template)
 VALUES ($1, gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), 'maintenance')
 ON CONFLICT (member_id) WHERE NOT archived DO NOTHING`
	if _, err := second.ExecContext(ctx, previousInsert, "waiting"); !allocationPaused(err) {
		t.Fatalf("previous-version insert escaped maintenance: %v", err)
	}
	if _, err := second.ExecContext(ctx, previousInsert, "active"); err != nil {
		t.Fatalf("maintenance blocked existing Workspace replay: %v", err)
	}
	var workspaces, keys int
	err = db.QueryRowContext(ctx, `SELECT count(*), (SELECT count(*) FROM workspace_initial_open_key) FROM default_workspace`).
		Scan(&workspaces, &keys)
	if err != nil || workspaces != 2 || keys != 2 || provider.calls.Load() != before {
		t.Fatalf("rejected opens changed database or reached Provider: rows=%d keys=%d calls=%d/%d err=%v",
			workspaces, keys, provider.calls.Load(), before, err)
	}
	if replay := open(replicaB, "pending", "pending-open"); replay != pendingReceipt {
		t.Fatalf("pending replay changed from %s to %s", pendingReceipt, replay)
	}
	send(replicaB, "waiting", "GET", pendingReceipt, "", 404, nil)
	waitReady(replicaB, "pending", pendingReceipt)
	checkResources(2)
	if after := waitReady(replicaB, "active", activeReceipt); after != active {
		t.Fatalf("active binding changed: %+v -> %+v", active, after)
	}
	var entry map[string]string
	send(replicaA, "active", "POST", "/api/v1/workspaces/"+active.WorkspaceID+"/access", "", 200, &entry)
	if !strings.HasPrefix(entry["entryUrl"], active.AppURL+"/_bento/entry?ticket=") {
		t.Fatal("authorized Workspace access did not issue an entry for the existing binding")
	}
	send(replicaB, "waiting", "POST", "/api/v1/workspaces/"+active.WorkspaceID+"/access", "", 404, nil)

	execute(`UPDATE workspace_allocation_admission SET enabled = true WHERE backend = 'kubernetes'`)
	var restored summary
	send(replicaB, "waiting", "GET", openTestPath, "", 200, &restored)
	if restored.EnvironmentState != "absent" {
		t.Fatalf("re-enabled allocation did not reach the other replica: %+v", restored)
	}
	waitReady(replicaA, "waiting", open(replicaB, "waiting", "waiting-open"))
	checkResources(3)
}
