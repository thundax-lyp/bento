package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/workspace"
)

// The barrier lets the durable worker commit its target before the fixture
// swaps the PVC. Once released, all reconciliation calls reach Kubernetes.
type destructionBindingBarrier struct {
	environment.KubernetesDestroyer
	ready             atomic.Bool
	attempts          atomic.Int32
	bindingRejections atomic.Int32
}

func (b *destructionBindingBarrier) Destroy(ctx context.Context, target environment.DestructionTarget) (environment.DestructionResult, error) {
	if !b.ready.Load() {
		return environment.DestructionResult{}, errors.New("waiting for isolated PVC replacement")
	}
	result, err := b.KubernetesDestroyer.Destroy(ctx, target)
	if err != nil && err.Error() == "original PVC identity changed" {
		b.bindingRejections.Add(1)
	}
	b.attempts.Add(1)
	return result, err
}

func TestDestructionBindingKubernetesHTTPS(t *testing.T) {
	configPath := os.Getenv("BENTO_BEN1002_KUBECONFIG")
	if configPath == "" {
		t.Skip("set BENTO_BEN1002_KUBECONFIG for the disposable BEN-10-02 stack")
	}
	for _, stage := range []string{"before-admission", "after-pin"} {
		t.Run(stage, func(t *testing.T) { testDestructionBindingKubernetesHTTPS(t, configPath, stage) })
	}
}

func testDestructionBindingKubernetesHTTPS(t *testing.T, kubeconfig, stage string) {
	const node = "bento-l3-ben1002"
	dsn := os.Getenv("BENTO_BEN1002_DATABASE_URL")
	if dsn == "" {
		t.Fatal("set BENTO_BEN1002_DATABASE_URL for the disposable BEN-10-02 database")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	namespace := node + "-" + stage + "-" + strings.ToLower(rand.Text()[:8])
	kube := environment.Kubernetes{Kubeconfig: kubeconfig, Context: "default", Namespace: namespace,
		Template: node, Image: node + "-fixture:1", StorageClass: node, Capacity: "1Gi", Port: 3080, AppDomain: "apps.ben1002.test"}
	run := func(input string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, "kubectl", append([]string{"--kubeconfig", kubeconfig, "--context", "default", "-n", namespace}, args...)...)
		cmd.Stdin = strings.NewReader(input)
		out, err := cmd.Output()
		if err != nil {
			var failure *exec.ExitError
			if errors.As(err, &failure) {
				t.Fatalf("kubectl %v: %v: %s", args, err, failure.Stderr)
			}
			t.Fatalf("kubectl %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	if run("", "get", "nodes", "-o", "name") != "node/"+node {
		t.Fatal("explicit disposable BEN-10-02 node required")
	}
	run("", "create", "namespace", namespace)
	const deleterName = "destruction-worker"
	run("", "create", "serviceaccount", deleterName)
	var connection struct{ Clusters []json.RawMessage }
	if err := json.Unmarshal([]byte(run("", "config", "view", "--raw", "--flatten", "--minify", "-o", "json")), &connection); err != nil || len(connection.Clusters) != 1 {
		t.Fatalf("expected one disposable cluster: %v", err)
	}
	deleter := kube
	deleter.Kubeconfig = filepath.Join(t.TempDir(), "deleter.json")
	credential := run("", "create", "token", deleterName)
	credentialConfig, err := json.Marshal(map[string]any{
		"apiVersion": "v1", "kind": "Config", "clusters": connection.Clusters, "current-context": "default",
		"contexts": []any{map[string]any{"name": "default", "context": map[string]string{"cluster": "default", "user": deleterName}}},
		"users":    []any{map[string]any{"name": deleterName, "user": map[string]string{"token": credential}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(deleter.Kubeconfig, credentialConfig, 0600); err != nil {
		t.Fatal(err)
	}
	kube.ProbeFence = func(ctx context.Context, target environment.FenceTarget) (environment.FenceEvidence, error) {
		raw, err := json.Marshal(target.StopTarget)
		if err != nil {
			return environment.FenceEvidence{}, err
		}
		cmd := exec.CommandContext(ctx, "docker", "exec", "-i",
			"-e", "BENTO_KUBECONFIG=/etc/rancher/k3s/k3s.yaml", "-e", "BENTO_KUBE_CONTEXT=default",
			"-e", "BENTO_KUBE_NAMESPACE="+namespace, "-e", "BENTO_FENCE_EVIDENCE_NAMESPACE="+namespace,
			node, "/tmp/ben1002-fence")
		cmd.Stdin = bytes.NewReader(raw)
		if out, err := cmd.CombinedOutput(); err != nil {
			return environment.FenceEvidence{}, fmt.Errorf("fence observer: %w: %s", err, out)
		}
		return kube.ConfigMapFenceProbe(namespace)(ctx, target)
	}
	var observations atomic.Int32
	barrier := &destructionBindingBarrier{KubernetesDestroyer: environment.KubernetesDestroyer{
		Provider: kube, Deleter: deleter, Probe: func(context.Context, environment.DestructionObservation) (environment.DestructionEvidence, error) {
			observations.Add(1)
			return environment.DestructionEvidence{}, errors.New("test expects no deletion")
		},
	}}
	db := isolationDatabase(t, dsn)
	issuer := admissionIssuer(t)
	defer issuer.Close()
	portal := httptest.NewUnstartedServer(nil)
	defer portal.Close()
	host := portal.Listener.Addr().String()
	members := make(map[auth.Identity]string)
	for _, member := range []string{"alice", "bob", "operator"} {
		members[auth.Identity{Issuer: issuer.URL, Subject: member}] = member
	}
	spaces := &workspace.Service{DB: db, Provider: kube, Template: kube.Template, Destroyer: barrier}
	cfg := config{origin: "https://" + host, portalHost: host, issuer: issuer.URL, clientID: "bento", clientSecret: "test",
		members: members, operators: map[string]bool{"operator": true}, retention: time.Hour, kubernetes: kube}
	handler, err := serverHandler(ctx, cfg, spaces)
	if err != nil {
		t.Fatal(err)
	}
	portal.Config.Handler = handler
	portal.StartTLS()
	closeDone, destroyDone := make(chan struct{}), make(chan struct{})
	go func() { defer close(closeDone); spaces.RunCloseOperations(ctx) }()
	go func() { defer close(destroyDone); spaces.RunDestructionOperations(ctx) }()
	defer func() { cancel(); <-closeDone; <-destroyDone }()

	alice := isolationLogin(t, portal, issuer.URL, "alice", "", 200)
	bob := isolationLogin(t, portal, issuer.URL, "bob", "", 200)
	ops := isolationLogin(t, portal, issuer.URL, "operator", "", 200)

	send := func(client *http.Client, method, path, key string, body map[string]string, want int) map[string]any {
		t.Helper()
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, portal.URL+path, bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", portal.URL)
		req.Header.Set("Content-Type", "application/json")
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.TLS == nil || resp.StatusCode != want {
			t.Fatalf("%s %s: HTTPS=%t status=%d, want %d", method, path, resp.TLS != nil, resp.StatusCode, want)
		}
		result := make(map[string]any)
		if want < 300 {
			if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
				t.Fatal(err)
			}
		}
		return result
	}
	wait := func(label string, check func() bool) {
		t.Helper()
		deadline := time.NewTimer(90 * time.Second)
		defer deadline.Stop()
		for !check() {
			select {
			case <-deadline.C:
				t.Fatalf("timed out waiting for %s", label)
			case <-ctx.Done():
				t.Fatalf("%s: %v", label, ctx.Err())
			case <-time.After(time.Second):
			}
		}
	}
	type volume struct{ claim, uid, pv, pvUID, handle string }
	getVolume := func(claim string) volume {
		t.Helper()
		v := volume{claim: claim}
		v.uid = run("", "get", "pvc", claim, "-o", "jsonpath={.metadata.uid}")
		v.pv = run("", "get", "pvc", claim, "-o", "jsonpath={.spec.volumeName}")
		v.pvUID = run("", "get", "pv", v.pv, "-o", "jsonpath={.metadata.uid}")
		v.handle = run("", "get", "pv", v.pv, "-o", "jsonpath={.spec.csi.volumeHandle}")
		if v.uid == "" || v.pvUID == "" || v.handle == "" {
			t.Fatal("missing CSI identity")
		}
		return v
	}
	open := func(client *http.Client, proof string) (string, volume) {
		t.Helper()
		const path = "/api/v1/workspaces/default"
		send(client, "POST", path+"/open", "open", nil, 202)
		var summary map[string]any
		wait("ready Workspace", func() bool {
			summary = send(client, "GET", path, "", nil, 200)
			if summary["environmentState"] != "ready" {
				send(client, "POST", path+"/open", "open", nil, 202)
			}
			return summary["environmentState"] == "ready"
		})
		id := summary["workspaceId"].(string)
		nameHash := sha256.Sum256([]byte(id))
		v := getVolume(fmt.Sprintf("workspace-%x", nameHash[:16]))
		var writerUID string
		if err := db.QueryRowContext(ctx, "SELECT instance FROM default_workspace WHERE workspace_id=$1", id).Scan(&writerUID); err != nil {
			t.Fatal(err)
		}
		pod := run("", "get", "pods", "-o", "jsonpath={.items[?(@.metadata.uid=='"+writerUID+"')].metadata.name}")
		if pod == "" {
			t.Fatal("missing writer")
		}
		run("", "exec", pod, "-c", "dsh", "--", "sh", "-ec", `printf %s "$1" > /workspace/proof`, "sh", proof)
		return id, v
	}
	workspaceID, original := open(alice, "original-proof")
	neighborID, neighbor := open(bob, "neighbor-proof")
	run("", "create", "role", deleterName, "--verb=delete", "--resource=persistentvolumeclaims", "--resource-name="+original.claim)
	run("", "create", "rolebinding", deleterName, "--role="+deleterName, "--serviceaccount="+namespace+":"+deleterName)
	memberPath := "/api/v1/workspaces/" + workspaceID + "/destruction-requests"
	opsPath := "/api/v1/ops/workspaces/" + workspaceID
	request := send(alice, "POST", memberPath, "request", map[string]string{"reason": "disposition"}, 201)
	requestID := request["requestId"].(string)
	send(bob, "GET", memberPath+"/"+requestID, "", nil, 404)
	confirmation := map[string]string{"requestId": requestID, "memberId": "alice", "scope": "workspace_and_dsh", "backupPolicy": "retain_separately"}
	send(alice, "POST", opsPath+"/destruction-confirmations", "", confirmation, 403)
	send(ops, "POST", "/api/v1/ops/workspaces/"+neighborID+"/destruction-confirmations", "", confirmation, 404)
	confirm := func() string {
		return send(ops, "POST", opsPath+"/destruction-confirmations", "", confirmation, 201)["confirmationId"].(string)
	}
	expired, fresh := confirm(), confirm()
	var recorded bool
	if err := db.QueryRowContext(ctx, `SELECT count(*) = 2 AND bool_and(request_id = $1 AND workspace_id = $2 AND
 member_id = 'alice' AND actor_id = 'operator' AND volume = $3) FROM workspace_destruction_confirmation
 WHERE confirmation_id IN ($4, $5)`, requestID, workspaceID, original.uid+"/"+original.pvUID, expired, fresh).Scan(&recorded); err != nil || !recorded {
		t.Fatalf("wrong confirmation target or actor: %v (%v)", recorded, err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE workspace_destruction_confirmation SET expires_at = clock_timestamp() - interval '1 second' WHERE confirmation_id = $1", expired); err != nil {
		t.Fatal(err)
	}
	destroy := func(client *http.Client, key, confirmationID string, want int) map[string]any {
		t.Helper()
		return send(client, "POST", opsPath+"/destroy", key, map[string]string{"confirmationId": confirmationID, "reason": "approved"}, want)
	}
	assertUnlocked := func() {
		t.Helper()
		var count int
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM workspace_destruction_operation").Scan(&count); err != nil || count != 0 {
			t.Fatalf("unexpected durable destruction locks: %d (%v)", count, err)
		}
	}
	destroy(alice, "member", fresh, 403)
	destroy(bob, "member", fresh, 403)
	assertUnlocked()
	exit := send(ops, "POST", "/api/v1/ops/members/alice/exit", "exit", map[string]string{"reason": "exit"}, 202)
	wait("confirmed old writer release", func() bool {
		return send(ops, "GET", "/api/v1/operations/"+exit["operationId"].(string), "", nil, 200)["writeReleased"] == true
	})
	destroy(bob, "retained-member", fresh, 403)
	destroy(ops, "expired", expired, 409)
	assertUnlocked()

	var operation string
	var pinned []byte
	if stage == "after-pin" {
		operation = destroy(ops, "fresh", fresh, 202)["operationId"].(string)
		wait("durably pinned original CSI target", func() bool {
			if err := db.QueryRowContext(ctx, "SELECT target FROM workspace_destruction_operation WHERE operation_id=$1 AND confirmation_id=$2", operation, fresh).Scan(&pinned); err != nil {
				t.Fatal(err)
			}
			return len(pinned) > 0
		})
		var target environment.DestructionTarget
		if err := json.Unmarshal(pinned, &target); err != nil || target.OperationID != operation ||
			target.Released.Volume != original.uid+"/"+original.pvUID || target.VolumeHandle != original.handle {
			t.Fatalf("wrong persisted target: %s (%v)", pinned, err)
		}
	}
	owner := run("", "get", "pvc", original.claim, "-o", "jsonpath={.metadata.labels.bento-owner}")
	// The injection, using the cluster fixture identity, detaches the original
	// claim while retaining its backend. The audit log distinguishes this
	// request from any DELETE attempted by the restricted worker identity.
	run("", "patch", "pv", original.pv, "--type=merge", "-p", `{"spec":{"persistentVolumeReclaimPolicy":"Retain"}}`)
	run("", "delete", "pvc", original.claim, "--timeout=25s")
	run(fmt.Sprintf(`{"apiVersion":"v1","kind":"PersistentVolumeClaim","metadata":{"name":%q,"labels":{"bento-owner":%q}},"spec":{"storageClassName":%q,"accessModes":["ReadWriteOncePod"],"resources":{"requests":{"storage":"1Gi"}}}}`, original.claim, owner, kube.StorageClass), "create", "-f", "-")
	run("", "wait", "--for=jsonpath={.status.phase}=Bound", "pvc/"+original.claim, "--timeout=30s")
	replacement := getVolume(original.claim)
	if replacement.uid == original.uid || replacement.pvUID == original.pvUID || replacement.handle == original.handle {
		t.Fatal("fixture did not replace the original binding")
	}
	disk := func(args ...string) string {
		t.Helper()
		return run("", append([]string{"-n", "default", "exec", "csi-hostpathplugin-0", "-c", "hostpath", "--"}, args...)...)
	}
	disk("sh", "-ec", `printf replacement-proof > "/csi-data-dir/$1/proof"`, "sh", replacement.handle)

	if stage == "before-admission" {
		destroy(ops, "fresh", fresh, 409)
		assertUnlocked()
	} else {
		barrier.ready.Store(true)
		wait("two persistent worker retries after replacement", func() bool { return barrier.attempts.Load() >= 2 })
		if barrier.bindingRejections.Load() < 2 {
			t.Fatalf("worker did not reject the replaced PVC identity: %d of %d", barrier.bindingRejections.Load(), barrier.attempts.Load())
		}
		var intact bool
		if err := db.QueryRowContext(ctx, `SELECT target = $2::jsonb AND online_deleted_at IS NULL AND storage_receipt IS NULL
   FROM workspace_destruction_operation WHERE operation_id=$1`, operation, string(pinned)).Scan(&intact); err != nil || !intact {
			t.Fatalf("original durable operation changed: %v (%v)", intact, err)
		}
		if replay := destroy(ops, "fresh", fresh, 202); replay["operationId"] != operation {
			t.Fatalf("issued operation changed after replacement: %v", replay)
		}
		status := send(ops, "GET", "/api/v1/operations/"+operation, "", nil, 200)
		if status["workspaceState"] != "destruction_locked" || status["onlineDeletion"] != "pending_confirmation" {
			t.Fatalf("unexpected disposition: %v", status)
		}
	}
	if observations.Load() != 0 || getVolume(replacement.claim) != replacement || getVolume(neighbor.claim) != neighbor {
		t.Fatal("replacement, neighbor or disposition evidence changed")
	}
	for v, proof := range map[volume]string{original: "original-proof", replacement: "replacement-proof", neighbor: "neighbor-proof"} {
		if got := disk("cat", "/csi-data-dir/"+v.handle+"/proof"); got != proof {
			t.Fatalf("CSI %s: got %q, want %q", v.handle, got, proof)
		}
	}
	audit, err := exec.CommandContext(ctx, "docker", "exec", node, "cat", "/tmp/ben1002-audit.jsonl").Output()
	if err != nil {
		t.Fatalf("read kube-apiserver audit: %v", err)
	}
	deletes := 0
	for _, line := range bytes.Split(bytes.TrimSpace(audit), []byte("\n")) {
		var event struct {
			User           struct{ Username string }
			ObjectRef      struct{ Namespace, Name string }
			ResponseStatus struct{ Code int }
		}
		if err := json.Unmarshal(line, &event); err != nil {
			t.Fatal(err)
		}
		if event.ObjectRef.Namespace != namespace {
			continue
		}
		deletes++
		if event.User.Username == "system:serviceaccount:"+namespace+":"+deleterName ||
			event.ObjectRef.Name != original.claim || event.ResponseStatus.Code != http.StatusOK && event.ResponseStatus.Code != http.StatusAccepted {
			t.Fatalf("unexpected PVC DELETE audit event: %s", line)
		}
	}
	if deletes != 1 {
		t.Fatalf("expected exactly one fixture DELETE, found %d", deletes)
	}
	t.Logf("Workspace %s, operation %q, original %s/%s, replacement %s/%s, neighbor %s/%s, bytes intact, worker attempts %d, worker DELETE requests 0",
		workspaceID, operation, original.uid, original.pvUID, replacement.uid, replacement.pvUID, neighbor.uid, neighbor.pvUID, barrier.attempts.Load())
}
