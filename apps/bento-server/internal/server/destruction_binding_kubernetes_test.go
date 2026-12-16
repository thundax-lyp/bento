package server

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
	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/testfixture"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/workspace"
)

// The barrier holds the worker after it commits the target, and pauses
// destructive retries while the test reads each fault checkpoint.
type destructionBindingBarrier struct {
	environment.KubernetesDestroyer
	ready             atomic.Bool
	pause             func() bool
	attempts          atomic.Int32
	bindingRejections atomic.Int32
}

func (b *destructionBindingBarrier) Destroy(ctx context.Context, target environment.DestructionTarget) (environment.DestructionResult, error) {
	if !b.ready.Load() || (b.pause != nil && b.pause()) {
		return environment.DestructionResult{}, errors.New("waiting for isolated destruction fixture")
	}
	result, err := b.KubernetesDestroyer.Destroy(ctx, target)
	if err != nil && err.Error() == "original PVC identity changed" {
		b.bindingRejections.Add(1)
	}
	b.attempts.Add(1)
	return result, err
}

type destructionStopBarrier struct {
	environment.Kubernetes
	allowStop atomic.Bool
}

func (b *destructionStopBarrier) Stop(ctx context.Context, target environment.StopTarget) (environment.StopState, error) {
	if !b.allowStop.Load() {
		return environment.StopPending, nil
	}
	return b.Kubernetes.Stop(ctx, target)
}

func TestDestructionBindingKubernetesHTTPS(t *testing.T) {
	configPath := os.Getenv("BENTO_BEN1002_KUBECONFIG")
	if configPath == "" {
		t.Skip("set BENTO_BEN1002_KUBECONFIG for the disposable BEN-10-02 stack")
	}
	for _, stage := range []string{"before-admission", "after-pin"} {
		t.Run(stage, func(t *testing.T) {
			testDestructionKubernetesHTTPS(t, configPath, testfixture.Name(t, "ben1002"), os.Getenv("BENTO_BEN1002_DATABASE_URL"), "ben1002", stage)
		})
	}
}

func TestDestructionWriteReleaseKubernetesHTTPS(t *testing.T) {
	kubeconfig := os.Getenv("BENTO_BEN1003_KUBECONFIG")
	if kubeconfig == "" {
		t.Skip("set BENTO_BEN1003_KUBECONFIG for the disposable BEN-10-03 stack")
	}
	testDestructionKubernetesHTTPS(t, kubeconfig, testfixture.Name(t, "ben1003"), os.Getenv("BENTO_BEN1003_DATABASE_URL"), "ben1003", "write-release")
}

func TestDestructionReconciliationKubernetesHTTPS(t *testing.T) {
	kubeconfig := os.Getenv("BENTO_BEN1004_KUBECONFIG")
	if kubeconfig == "" {
		t.Skip("set BENTO_BEN1004_KUBECONFIG for the disposable BEN-10-04 stack")
	}
	testDestructionKubernetesHTTPS(t, kubeconfig, testfixture.Name(t, "ben1004"), os.Getenv("BENTO_BEN1004_DATABASE_URL"), "ben1004", "reconciliation")
}

func TestDestructionRBDKubernetesHTTPS(t *testing.T) {
	kubeconfig := os.Getenv("BENTO_BEN1004_RBD_KUBECONFIG")
	if kubeconfig == "" {
		t.Skip("set BENTO_BEN1004_RBD_KUBECONFIG for the disposable RBD stack")
	}
	testDestructionKubernetesHTTPS(t, kubeconfig, testfixture.Name(t, "ben1004-rbd"), os.Getenv("BENTO_BEN1004_RBD_DATABASE_URL"), "ben1004", "rbd")
}

func testDestructionKubernetesHTTPS(t *testing.T, kubeconfig, node, dsn, fixture, stage string) {
	t.Helper()
	if dsn == "" {
		t.Fatal("configure the disposable destruction database")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	namespace := node + "-" + stage + "-" + strings.ToLower(rand.Text()[:8])
	kube := environment.Kubernetes{Kubeconfig: kubeconfig, Context: "default", Namespace: namespace,
		Template: node, Image: node + "-fixture:1", StorageClass: node, Capacity: "1Gi", Port: 3080, AppDomain: "apps." + fixture + ".test"}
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
		t.Fatal("explicit disposable node required")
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
			node, "/tmp/"+fixture+"-fence")
		cmd.Stdin = bytes.NewReader(raw)
		if out, err := cmd.CombinedOutput(); err != nil {
			return environment.FenceEvidence{}, fmt.Errorf("fence observer: %w: %s", err, out)
		}
		return kube.ConfigMapFenceProbe(namespace)(ctx, target)
	}
	if stage == "rbd" {
		kube.ProbeFence = func(ctx context.Context, target environment.FenceTarget) (environment.FenceEvidence, error) {
			return observeRBDTestFence(ctx, kubeconfig, namespace, node, target)
		}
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
	stopBarrier := &destructionStopBarrier{Kubernetes: kube}
	if stage == "write-release" {
		spaces.Provider = stopBarrier
	}
	cfg := config.Config{Origin: "https://" + host, PortalHost: host, Issuer: issuer.URL, ClientID: "bento", ClientSecret: "test",
		Members: members, Operators: map[string]bool{"operator": true}, Retention: time.Hour, Kubernetes: testKubernetesConfig(kube)}
	handler, err := serverHandler(ctx, cfg, spaces)
	if err != nil {
		t.Fatal(err)
	}
	portal.Config.Handler = handler
	portal.StartTLS()
	closeDone, destroyDone := make(chan struct{}), make(chan struct{})
	startDestroyWorker := make(chan struct{})
	go func() { defer close(closeDone); spaces.RunCloseOperations(ctx) }()
	go func() {
		defer close(destroyDone)
		select {
		case <-ctx.Done():
		case <-startDestroyWorker:
			spaces.RunDestructionOperations(ctx)
		}
	}()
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
		if want == http.StatusAccepted && strings.HasSuffix(path, "/destroy") &&
			resp.Header.Get("Location") != "/api/v1/operations/"+fmt.Sprint(result["operationId"]) {
			t.Fatalf("unexpected destruction Location: %q", resp.Header.Get("Location"))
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
	type volume struct{ claim, uid, pv, pvUID, handle, image string }
	getVolume := func(claim string) volume {
		t.Helper()
		v := volume{claim: claim}
		v.uid = run("", "get", "pvc", claim, "-o", "jsonpath={.metadata.uid}")
		v.pv = run("", "get", "pvc", claim, "-o", "jsonpath={.spec.volumeName}")
		v.pvUID = run("", "get", "pv", v.pv, "-o", "jsonpath={.metadata.uid}")
		v.handle = run("", "get", "pv", v.pv, "-o", "jsonpath={.spec.csi.volumeHandle}")
		if stage == "rbd" {
			v.image = run("", "get", "pv", v.pv, "-o", "jsonpath={.spec.csi.volumeAttributes.imageName}")
		}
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
	disk := func(args ...string) string {
		t.Helper()
		return run("", append([]string{"-n", "default", "exec", "csi-hostpathplugin-0", "-c", "hostpath", "--"}, args...)...)
	}
	if stage == "write-release" {
		exitID := exit["operationId"].(string)
		exitPath := "/api/v1/operations/" + exitID
		destroy(ops, "expired", expired, 409)
		assertUnlocked()
		execSQL := func(query string, args ...any) {
			t.Helper()
			if _, err := db.ExecContext(ctx, query, args...); err != nil {
				t.Fatal(err)
			}
		}
		owner := run("", "get", "pvc", original.claim, "-o", "jsonpath={.metadata.labels.bento-owner}")
		run("", "label", "pvc", original.claim, "bento-owner=wrong-owner", "--overwrite")
		destroy(ops, "wrong-owner", fresh, 409)
		assertUnlocked()
		run("", "label", "pvc", original.claim, "bento-owner="+owner, "--overwrite")

		// Seed an already-extracted, unpublished copy to exercise the drain gate.
		execSQL(`INSERT INTO workspace_retrieval_operation
 (operation_id, workspace_id, exit_operation_id, close_operation_id, volume, actor_id, idempotency_key,
 ticket_id, claimant_verification_ref, relative_path, reason, accepted_at, execution_status, cleanup_status,
 finished_at, staging_bytes)
 SELECT 'old-copy', c.workspace_id, e.operation_id, c.operation_id, c.volume, 'operator', 'staged',
 'ticket', 'claimant', 'proof', 'fixture', now(), 'extracted', 'confirmed', now(), decode('01','hex')
 FROM workspace_member_exit e JOIN workspace_close_operation c ON c.operation_id=e.close_operation_id
 WHERE e.operation_id=$1`, exitID)
		barrier.ready.Store(true)
		close(startDestroyWorker)
		accepted := destroy(ops, "fresh", fresh, 202)
		operation := accepted["operationId"].(string)
		checkPending := func(got map[string]any) {
			t.Helper()
			if got["workspaceState"] != "destruction_locked" || fmt.Sprint(got["pendingChecks"]) != "[write_release]" {
				t.Fatalf("expected durable lock waiting for write release: %v", got)
			}
		}
		checkPending(accepted)
		replay := destroy(ops, "fresh", fresh, 202)
		checkPending(replay)
		if replay["operationId"] != operation {
			t.Fatalf("replay changed operation: %v", replay)
		}
		operationPath := "/api/v1/operations/" + operation
		checkPending(send(ops, "GET", operationPath, "", nil, 200))
		checkPending(send(ops, "GET", opsPath+"/disposition", "", nil, 200)["destruction"].(map[string]any))
		waitingExit := send(ops, "GET", exitPath, "", nil, 200)
		checkPending(waitingExit)
		if waitingExit["status"] != "pending_confirmation" || waitingExit["writeReleased"] != false {
			t.Fatalf("exit reported release before evidence: %v", waitingExit)
		}
		send(ops, "POST", "/api/v1/ops/member-exits/"+exitID+"/restore", "",
			map[string]string{"issuer": issuer.URL, "subject": "alice", "reason": "verify durable destruction lock"}, 200)
		restored := isolationLogin(t, portal, issuer.URL, "alice", "", 200)
		send(restored, "POST", "/api/v1/workspaces/default/open", "locked", nil, 409)
		send(ops, "POST", opsPath+"/retrievals", "blocked",
			map[string]string{"ticketId": "new", "claimantVerificationRef": "claimant", "relativePath": "proof", "reason": "test lock"}, 409)
		claim := func(key string) {
			send(ops, "POST", "/api/v1/ops/retrievals/old-copy/claims", key,
				map[string]string{"ticketId": "ticket", "claimantVerificationRef": "claimant"}, 409)
		}
		claim("awaiting-release")
		assertBlockedWorker := func() {
			t.Helper()
			execSQL("UPDATE workspace_destruction_operation SET next_attempt_at=now() WHERE operation_id=$1", operation)
			wait("destruction worker retry without target pin or deletion", func() bool {
				var retried, pinned bool
				if err := db.QueryRowContext(ctx, `SELECT next_attempt_at > now(), target IS NOT NULL
 FROM workspace_destruction_operation WHERE operation_id=$1`, operation).Scan(&retried, &pinned); err != nil {
					t.Fatal(err)
				}
				if pinned || barrier.attempts.Load() != 0 {
					t.Fatal("destruction reached Provider deletion before its gates passed")
				}
				return retried
			})
			if getVolume(original.claim) != original || run("", "get", "pvc", original.claim, "-o", "jsonpath={.metadata.deletionTimestamp}") != "" ||
				disk("cat", "/csi-data-dir/"+original.handle+"/proof") != "original-proof" {
				t.Fatal("locked Workspace lost its original PVC")
			}
		}
		assertBlockedWorker()
		var originalWriter string
		if err := db.QueryRowContext(ctx, "SELECT instance FROM default_workspace WHERE workspace_id=$1", workspaceID).Scan(&originalWriter); err != nil {
			t.Fatal(err)
		}
		pod := run("", "get", "pods", "-o", "jsonpath={.items[?(@.metadata.uid=='"+originalWriter+"')].metadata.name}")
		run("", "exec", pod, "-c", "dsh", "--", "sh", "-ec", "printf still-writable > /workspace/after-lock")
		if disk("cat", "/csi-data-dir/"+original.handle+"/after-lock") != "still-writable" {
			t.Fatal("the old writer did not retain access while stop was pending")
		}
		t.Log("original Pod still wrote to the CSI volume: one durable lock, same HTTPS operation, reopen/retrieval/claim refused, zero delete calls")

		stopBarrier.allowStop.Store(true)
		wait("matching writer release", func() bool {
			return send(ops, "GET", exitPath, "", nil, 200)["writeReleased"] == true
		})
		if status := send(ops, "GET", operationPath, "", nil, 200); status["pendingChecks"] != nil || status["workspaceState"] != "destruction_locked" {
			t.Fatalf("matching release should clear only the wait check: %v", status)
		}
		claim("released-but-locked")
		assertBlockedWorker()
		t.Log("confirmed original CRI/CSI fence: still zero delete calls while retrieval staging remains")

		retrievalCtx, stopRetrieval := context.WithCancel(ctx)
		retrievalDone := make(chan struct{})
		go func() { defer close(retrievalDone); spaces.RunRetrievalOperations(retrievalCtx) }()
		defer func() { stopRetrieval(); <-retrievalDone }()
		wait("real Provider to delete after staging cleanup", func() bool {
			return run("", "get", "pvc", original.claim, "--ignore-not-found", "-o", "name") == "" &&
				run("", "get", "pv", original.pv, "--ignore-not-found", "-o", "name") == ""
		})
		disk("sh", "-ec", `test -d /csi-data-dir && test ! -e "/csi-data-dir/$1"`, "sh", original.handle)
		send(restored, "POST", "/api/v1/workspaces/default/open", "still-locked", nil, 409)
		var stable bool
		if err := db.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM workspace_destruction_operation) = 1
 AND (SELECT count(*) FROM workspace_retrieval_operation WHERE staging_bytes IS NULL) = 1
 AND NOT EXISTS (SELECT 1 FROM workspace_reopen_operation)
 AND EXISTS (SELECT 1 FROM workspace_destruction_operation WHERE operation_id=$1
 AND target->>'VolumeHandle'=$2 AND target->'Released'->>'Volume'=$3)`,
			operation, original.handle, original.uid+"/"+original.pvUID).Scan(&stable); err != nil || !stable {
			t.Fatalf("cleanup, pinned target or Workspace changed unexpectedly: %v (%v)", stable, err)
		}
		if barrier.attempts.Load() == 0 || getVolume(neighbor.claim) != neighbor ||
			disk("cat", "/csi-data-dir/"+neighbor.handle+"/proof") != "neighbor-proof" {
			t.Fatal("missing deletion attempt or neighboring binding changed")
		}
		t.Log("retrieval worker cleared staging; Kubernetes deleted the pinned original PVC and preserved the neighboring binding")
		return
	}
	wait("confirmed old writer release", func() bool {
		return send(ops, "GET", "/api/v1/operations/"+exit["operationId"].(string), "", nil, 200)["writeReleased"] == true
	})
	destroy(bob, "retained-member", fresh, 403)
	destroy(ops, "expired", expired, 409)
	assertUnlocked()

	var operation string
	var pinned []byte
	if stage == "after-pin" {
		close(startDestroyWorker)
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
	createReplacement := func() volume {
		t.Helper()
		run(fmt.Sprintf(`{"apiVersion":"v1","kind":"PersistentVolumeClaim","metadata":{"name":%q,"labels":{"bento-owner":%q}},"spec":{"storageClassName":%q,"accessModes":["ReadWriteOncePod"],"resources":{"requests":{"storage":"1Gi"}}}}`, original.claim, owner, kube.StorageClass), "create", "-f", "-")
		run("", "wait", "--for=jsonpath={.status.phase}=Bound", "pvc/"+original.claim, "--timeout=30s")
		replacement := getVolume(original.claim)
		if replacement.uid == original.uid || replacement.pvUID == original.pvUID || replacement.handle == original.handle {
			t.Fatal("fixture did not replace the original binding")
		}
		if stage != "rbd" {
			disk("sh", "-ec", `printf replacement-proof > "/csi-data-dir/$1/proof"`, "sh", replacement.handle)
		}
		return replacement
	}
	assertAudit := func(actor string) {
		t.Helper()
		audit, err := exec.CommandContext(ctx, "docker", "exec", node, "cat", "/tmp/"+fixture+"-audit.jsonl").Output()
		if err != nil {
			t.Fatalf("read kube-apiserver audit: %v", err)
		}
		deletes := 0
		for _, line := range bytes.Split(bytes.TrimSpace(audit), []byte("\n")) {
			var event struct {
				Verb           string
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
			worker := "system:serviceaccount:" + namespace + ":" + deleterName
			if (event.User.Username == worker) != (actor == deleterName) || event.Verb != "delete" ||
				event.ObjectRef.Name != original.claim || event.ResponseStatus.Code != http.StatusOK && event.ResponseStatus.Code != http.StatusAccepted {
				t.Fatalf("unexpected PVC DELETE audit event: %s", line)
			}
		}
		if deletes != 1 {
			t.Fatalf("expected exactly one PVC DELETE by %s, found %d", actor, deletes)
		}
	}
	if stage == "rbd" {
		role := namespace + "-original-pv"
		run("", "create", "clusterrole", role, "--verb=get,patch", "--resource=persistentvolumes", "--resource-name="+original.pv)
		run("", "create", "clusterrolebinding", role, "--clusterrole="+role, "--serviceaccount="+namespace+":"+deleterName)
		var observation atomic.Pointer[environment.DestructionObservation]
		probe := kube.ConfigMapDestructionProbe(namespace)
		barrier.Probe = func(ctx context.Context, request environment.DestructionObservation) (environment.DestructionEvidence, error) {
			observation.Store(&request)
			return probe(ctx, request)
		}
		cephExec := func(input []byte, args ...string) ([]byte, error) {
			cmd := exec.CommandContext(ctx, "docker", append([]string{"exec", "-i", node + "-ceph"}, args...)...)
			cmd.Stdin = bytes.NewReader(input)
			return cmd.CombinedOutput()
		}
		keyPath := "/tmp/" + namespace + "-observer.json"
		run("", "create", "serviceaccount", "rbd-observer")
		run("", "create", "role", "rbd-evidence", "--verb=get,create", "--resource=configmaps")
		run("", "create", "rolebinding", "rbd-evidence", "--role=rbd-evidence", "--serviceaccount="+namespace+":rbd-observer")
		run("", "create", "clusterrole", namespace+"-read-pv", "--verb=get", "--resource=persistentvolumes", "--resource-name="+original.pv)
		run("", "create", "clusterrolebinding", namespace+"-read-pv", "--clusterrole="+namespace+"-read-pv", "--serviceaccount="+namespace+":rbd-observer")
		configText := strings.Replace(string(credentialConfig), credential, run("", "create", "token", "rbd-observer"), 1)
		var observerConfig map[string]any
		if err := json.Unmarshal([]byte(configText), &observerConfig); err != nil {
			t.Fatal(err)
		}
		observerConfig["clusters"].([]any)[0].(map[string]any)["cluster"].(map[string]any)["server"] = "https://" + node + ":6443"
		configBytes, err := json.Marshal(observerConfig)
		if err != nil {
			t.Fatal(err)
		}
		if out, err := cephExec(configBytes, "sh", "-ec", `umask 077; cat > "$1"`, "sh", keyPath); err != nil {
			t.Fatalf("install observer config: %v (%s)", err, out)
		}
		publish := func() error {
			request := observation.Load()
			raw, err := json.Marshal(request)
			if err != nil {
				return err
			}
			out, err := cephExec(raw, "env", "CEPH_ARGS=--id bento-observer",
				"BENTO_KUBECONFIG="+keyPath, "BENTO_KUBE_CONTEXT=default", "BENTO_KUBE_NAMESPACE="+namespace,
				"BENTO_DESTRUCTION_EVIDENCE_NAMESPACE="+namespace, "BENTO_RBD_CLUSTER_ID="+request.Target.RBD.ClusterID,
				"BENTO_RBD_FSID="+request.Target.RBD.ClusterID, "BENTO_RBD_POOL=bento", "/tmp/rbd-destruction")
			if err != nil {
				return fmt.Errorf("RBD observer: %w (%s)", err, out)
			}
			return nil
		}

		operation = destroy(ops, "fresh", fresh, 202)["operationId"].(string)
		path := "/api/v1/operations/" + operation
		const pending = "pending_confirmation"
		barrier.ready.Store(true)
		close(startDestroyWorker)
		wait("original RBD checkpoint with missing allocation evidence", func() bool { return observation.Load() != nil })
		if run("", "get", "pv", original.pv, "-o", "jsonpath={.spec.persistentVolumeReclaimPolicy}") != "Retain" ||
			send(ops, "GET", path, "", nil, 200)["capacityRecovery"] != pending {
			t.Fatal("operation advanced without RBD allocation evidence")
		}
		barrier.ready.Store(false)
		if err := publish(); err != nil {
			t.Fatal(err)
		}
		if err := publish(); err == nil || !strings.Contains(err.Error(), "original RBD PV removal is unconfirmed") {
			t.Fatalf("original RBD volume still bound but publication was not blocked: %v", err)
		}
		barrier.ready.Store(true)
		wait("real DeleteVolume for original RBD allocation", func() bool {
			return run("", "get", "pvc", original.claim, "--ignore-not-found", "-o", "name") == "" &&
				run("", "get", "pv", original.pv, "--ignore-not-found", "-o", "name") == ""
		})
		assertAudit(deleterName)
		replacement := createReplacement()
		if out, err := cephExec(nil, "rbd", "image-meta", "set", "bento/"+replacement.image, "bento-fixture-proof", "replacement-proof"); err != nil {
			t.Fatalf("mark replacement RBD image: %v (%s)", err, out)
		}
		if send(ops, "GET", path, "", nil, 200)["onlineDeletion"] != pending {
			t.Fatal("original PV absence alone completed online deletion")
		}
		wait("original RBD allocation absent from active and trash pools", func() bool {
			if err := publish(); err != nil {
				t.Log(err)
				return false
			}
			return true
		})
		wait("real RBD capacity credit", func() bool {
			return send(ops, "GET", path, "", nil, 200)["capacityRecovery"] == "confirmed"
		})
		got := send(ops, "GET", path, "", nil, 200)
		reported := send(ops, "GET", opsPath+"/disposition", "", nil, 200)["destruction"].(map[string]any)
		for _, state := range []map[string]any{got, reported, destroy(ops, "fresh", fresh, 202)} {
			if state["operationId"] != operation || state["onlineDeletion"] != "confirmed" ||
				state["storageReclamation"] != "confirmed" || state["capacityRecovery"] != "confirmed" ||
				state["capacityRecoveryBasis"] != environment.RBDAllocationReleased ||
				state["capacityRecoveredBytes"] != float64(1<<30) || state["backupState"] != pending ||
				state["capacityRecoveredAt"] != got["capacityRecoveredAt"] {
				t.Fatalf("incorrect original RBD disposition: %v", state)
			}
		}
		var credits int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM workspace_destruction_operation
 WHERE capacity_receipt->'CSI'->>'PVUID' = $1
 AND capacity_receipt->'CSI'->>'VolumeHandle' = $2 AND operation_id = $3`,
			original.pvUID, original.handle, operation).Scan(&credits); err != nil || credits != 1 {
			t.Fatalf("original RBD allocation was not credited once: %d (%v)", credits, err)
		}
		if err := publish(); err != nil {
			t.Fatal(err)
		}
		if getVolume(original.claim) != replacement || getVolume(neighbor.claim) != neighbor {
			t.Fatal("original operation changed replacement or neighboring binding")
		}
		for _, image := range []string{replacement.image, neighbor.image} {
			if out, err := cephExec(nil, "rbd", "info", "bento/"+image); err != nil {
				t.Fatalf("replacement or neighbor image missing: %v (%s)", err, out)
			}
		}
		if out, err := cephExec(nil, "rbd", "image-meta", "get", "bento/"+replacement.image, "bento-fixture-proof"); err != nil ||
			strings.TrimSpace(string(out)) != "replacement-proof" {
			t.Fatalf("replacement RBD image changed: %v (%s)", err, out)
		}
		var neighborWriter string
		if err := db.QueryRowContext(ctx, "SELECT instance FROM default_workspace WHERE workspace_id=$1", neighborID).Scan(&neighborWriter); err != nil {
			t.Fatal(err)
		}
		neighborPod := run("", "get", "pods", "-o", "jsonpath={.items[?(@.metadata.uid=='"+neighborWriter+"')].metadata.name}")
		if neighborPod == "" {
			t.Fatal("neighbor writer is unavailable")
		}
		if got := run("", "exec", neighborPod, "-c", "dsh", "--", "cat", "/workspace/proof"); got != "neighbor-proof" {
			t.Fatal("neighbor RBD data changed")
		}
		assertAudit(deleterName)
		t.Logf("operation %s original PV %s; 1 GiB credited once after same-name replacement %s", operation, original.pvUID, replacement.pvUID)
		return
	}
	if stage == "reconciliation" {
		// The worker cannot reach the fixture until ready is published. Pin the
		// test scope and install the transport and evidence gates before admission.
		scoped, submissions := testfixture.DeleteFaultProxy(t, deleter.Kubeconfig, namespace, original.claim, original.uid+"/"+original.pvUID)
		var allowSecond atomic.Bool
		var evidenceStage atomic.Int32
		barrier.pause = func() bool { return submissions.Load() == 1 && !allowSecond.Load() }
		barrier.Deleter.Kubeconfig = scoped
		barrier.Probe = func(ctx context.Context, request environment.DestructionObservation) (environment.DestructionEvidence, error) {
			if request.Target.Driver != "hostpath.csi.k8s.io" || request.Target.VolumeHandle != original.handle {
				return environment.DestructionEvidence{}, errors.New("unexpected original CSI target")
			}
			observations.Add(1)
			stage := evidenceStage.Load()
			if stage == 0 {
				return environment.DestructionEvidence{}, context.DeadlineExceeded
			}
			if stage == 3 {
				return kube.ObserveHostPathDestruction(ctx, request)
			}
			cmd := exec.CommandContext(ctx, "kubectl", "--kubeconfig", kubeconfig, "--context", kube.Context,
				"-n", "default", "exec", "csi-hostpathplugin-0", "-c", "hostpath", "--", "sh", "-ec",
				`test -d /csi-data-dir && test ! -e "/csi-data-dir/$1"`, "sh", request.Target.VolumeHandle)
			if out, err := cmd.CombinedOutput(); err != nil {
				return environment.DestructionEvidence{}, fmt.Errorf("original online data not confirmed: %w (%s)", err, out)
			}
			evidence := environment.DestructionEvidence{Target: request.Target, OnlineDeleted: true}
			if stage == 2 {
				receipt, err := kube.ObserveHostPathReclamation(ctx, request)
				if err != nil {
					return environment.DestructionEvidence{}, err
				}
				evidence.StorageReceipt = receipt
			}
			evidence.ObservedAt = time.Now()
			return evidence, nil
		}
		run("", "patch", "pvc", original.claim, "--type=json", "-p",
			`[{"op":"add","path":"/metadata/finalizers/-","value":"bento.so/test-delay"}]`)
		if got := disk("cat", "/csi-data-dir/"+original.handle+"/proof"); got != "original-proof" {
			t.Fatal("original CSI proof missing before deletion")
		}
		close(startDestroyWorker)
		operation = destroy(ops, "fresh", fresh, 202)["operationId"].(string)
		assertDisposition := func(wantState, online, storage, capacity string) {
			t.Helper()
			disposition := send(ops, "GET", opsPath+"/disposition", "", nil, 200)
			status := send(ops, "GET", "/api/v1/operations/"+operation, "", nil, 200)
			reported := disposition["destruction"].(map[string]any)
			binding := disposition["binding"].(map[string]any)
			operations := disposition["operations"].([]any)
			if disposition["workspaceState"] != wantState || binding["volume"] != original.uid+"/"+original.pvUID ||
				disposition["workspaceId"] != workspaceID || len(operations) != 2 {
				t.Fatalf("wrong disposition or original binding: %v", disposition)
			}
			op := operations[1].(map[string]any)
			if op["kind"] != "destroy" || op["operationId"] != operation || op["actorId"] != "operator" {
				t.Fatalf("wrong operation index: %v", operations)
			}
			operationStatus := "accepted"
			if online == "confirmed" {
				operationStatus = "succeeded"
			}
			for field, want := range map[string]string{
				"operationId": operation, "workspaceState": wantState, "onlineDeletion": online, "storageReclamation": storage,
				"status": operationStatus, "capacityRecovery": capacity, "backupState": "pending_confirmation",
			} {
				if status[field] != want || reported[field] != want {
					t.Fatalf("%s: operation=%v disposition=%v want=%q", field, status[field], reported[field], want)
				}
			}
			if replay := destroy(ops, "fresh", fresh, 202); replay["operationId"] != operation {
				t.Fatalf("idempotent admission did not return original operation: %v", replay)
			}
		}
		const pending = "pending_confirmation"
		const locked = "destruction_locked"
		send(bob, "GET", opsPath+"/disposition", "", nil, 403)
		send(bob, "GET", "/api/v1/operations/"+operation, "", nil, 404)
		assertDisposition(locked, pending, pending, pending)
		barrier.ready.Store(true)
		wait("DELETE dropped before forwarding", func() bool { return submissions.Load() == 1 && barrier.attempts.Load() >= 1 })
		if run("", "get", "pvc", original.claim, "-o", "jsonpath={.metadata.deletionTimestamp}") != "" || getVolume(original.claim) != original {
			t.Fatal("unforwarded request changed the original PVC")
		}
		assertDisposition(locked, pending, pending, pending)
		send(ops, "POST", "/api/v1/ops/member-exits/"+exit["operationId"].(string)+"/restore", "",
			map[string]string{"issuer": issuer.URL, "subject": "alice", "reason": "check destruction lock"}, 200)
		restored := isolationLogin(t, portal, issuer.URL, "alice", "", 200)
		send(restored, "POST", "/api/v1/workspaces/default/open", "open-while-locked", nil, 409)
		t.Log("unforwarded DELETE left original PVC bound; HTTPS reopen refused after restoring login eligibility")
		allowSecond.Store(true)
		wait("real DELETE accepted with response lost", func() bool { return submissions.Load() == 2 && barrier.attempts.Load() >= 2 })
		if run("", "get", "pvc", original.claim, "-o", "jsonpath={.metadata.deletionTimestamp}") == "" || getVolume(original.claim) != original {
			t.Fatal("original PVC is not terminating after the accepted DELETE")
		}
		assertAudit(deleterName)
		assertDisposition(locked, pending, pending, pending)
		wait("durable retry while original PVC is terminating", func() bool { return barrier.attempts.Load() >= 3 })
		if observations.Load() != 0 {
			t.Fatal("attempted to confirm online deletion while the original PVC was terminating")
		}
		t.Log("Kubernetes accepted exactly one DELETE; lost response and terminating PVC left both receipts pending")
		finalizers := strings.Fields(run("", "get", "pvc", original.claim, "-o", "jsonpath={.metadata.finalizers[*]}"))
		for i, finalizer := range finalizers {
			if finalizer == "bento.so/test-delay" {
				path := fmt.Sprintf("/metadata/finalizers/%d", i)
				run("", "patch", "pvc", original.claim, "--type=json", "-p", fmt.Sprintf(
					`[{"op":"test","path":%q,"value":"bento.so/test-delay"},{"op":"remove","path":%q}]`, path, path))
			}
		}
		wait("missing PVC/PV with observation timeout", func() bool { return observations.Load() > 0 })
		assertDisposition(locked, pending, pending, pending)
		t.Log("observation timeout after PVC and PV disappeared left online deletion pending")
		evidenceStage.Store(1)
		wait("online deletion confirmed by original backend path", func() bool {
			return send(ops, "GET", "/api/v1/operations/"+operation, "", nil, 200)["onlineDeletion"] == "confirmed"
		})
		assertDisposition("destroyed", "confirmed", pending, pending)
		var onlineDeletedAt time.Time
		if err := db.QueryRowContext(ctx, "SELECT online_deleted_at FROM workspace_destruction_operation WHERE operation_id=$1",
			operation).Scan(&onlineDeletedAt); err != nil {
			t.Fatal(err)
		}
		evidenceStage.Store(2)
		wait("separate original CSI receipt recorded", func() bool {
			return send(ops, "GET", "/api/v1/operations/"+operation, "", nil, 200)["storageReclamation"] == "confirmed"
		})
		assertDisposition("destroyed", "confirmed", "confirmed", pending)
		var pinnedTarget, storageReceipt []byte
		var stable bool
		if err := db.QueryRowContext(ctx, `SELECT target, storage_receipt, online_deleted_at = $2
   AND (SELECT count(*) FROM default_workspace) = 2
   AND (SELECT count(*) FROM workspace_initial_open_key) = 2
   AND NOT EXISTS (SELECT FROM workspace_reopen_operation)
   AND (SELECT count(*) FROM workspace_destruction_operation) = 1
   FROM workspace_destruction_operation WHERE operation_id=$1`, operation, onlineDeletedAt).Scan(&pinnedTarget, &storageReceipt, &stable); err != nil || !stable {
			t.Fatalf("operation or allocation was duplicated: %v (%v)", stable, err)
		}
		var target environment.DestructionTarget
		var receipt environment.CSIReclamationReceipt
		if json.Unmarshal(pinnedTarget, &target) != nil || json.Unmarshal(storageReceipt, &receipt) != nil ||
			target.OperationID != operation || target.Released.Volume != original.uid+"/"+original.pvUID ||
			target.VolumeHandle != original.handle || receipt.VolumeHandle != original.handle || receipt.PVUID != original.pvUID {
			t.Fatal("persisted target or receipt did not identify original CSI volume")
		}
		replacement := createReplacement()
		assertDisposition("destroyed", "confirmed", "confirmed", pending)
		evidenceStage.Store(3)
		wait("late original allocation release after same-name replacement", func() bool {
			status := send(ops, "GET", "/api/v1/operations/"+operation, "", nil, 200)
			return status["capacityRecovery"] == "confirmed" &&
				status["capacityRecoveryBasis"] == environment.HostPathAllocationReleased
		})
		assertDisposition("destroyed", "confirmed", "confirmed", "confirmed")
		var credited bool
		if err := db.QueryRowContext(ctx, `SELECT CASE WHEN capacity_receipt IS NULL THEN false ELSE
 capacity_receipt->>'Key' = $2 AND capacity_receipt->'CSI' = storage_receipt
 AND storage_receipt = $3::jsonb AND online_deleted_at = $4
 AND (SELECT count(*) FROM workspace_destruction_operation WHERE capacity_receipt IS NOT NULL) = 1 END
 FROM workspace_destruction_operation WHERE operation_id=$1`, operation, fmt.Sprintf("%x", sha256.Sum256([]byte(original.pvUID))),
			string(storageReceipt), onlineDeletedAt).Scan(&credited); err != nil || !credited {
			t.Fatalf("late capacity credit did not match the original CSI receipt exactly once: %v (%v)", credited, err)
		}
		if submissions.Load() != 2 || getVolume(original.claim) != replacement || getVolume(neighbor.claim) != neighbor ||
			disk("cat", "/csi-data-dir/"+replacement.handle+"/proof") != "replacement-proof" ||
			disk("cat", "/csi-data-dir/"+neighbor.handle+"/proof") != "neighbor-proof" {
			t.Fatal("replay submitted another DELETE or damaged the replacement or neighbor")
		}
		assertAudit(deleterName)
		t.Logf("Workspace %s, operation %s, original %s/%s, replacement %s/%s; 2 submissions, 1 API DELETE; online, CSI and capacity confirmed separately, backup pending",
			workspaceID, operation, original.uid, original.pvUID, replacement.uid, replacement.pvUID)
		return
	}
	// Rebind the fixture's original claim without removing its retained backend.
	run("", "patch", "pv", original.pv, "--type=merge", "-p", `{"spec":{"persistentVolumeReclaimPolicy":"Retain"}}`)
	run("", "delete", "pvc", original.claim, "--timeout=25s")
	replacement := createReplacement()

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
	assertAudit("fixture administrator")
	t.Logf("Workspace %s, operation %q, original %s/%s, replacement %s/%s, neighbor %s/%s, bytes intact, worker attempts %d, worker DELETE requests 0",
		workspaceID, operation, original.uid, original.pvUID, replacement.uid, replacement.pvUID, neighbor.uid, neighbor.pvUID, barrier.attempts.Load())
}

// The disposable single-node fixture checks the real container runtime and RBD
// watchers. Production release continues to require its configured observer.
func observeRBDTestFence(ctx context.Context, kubeconfig, namespace, node string, target environment.FenceTarget) (environment.FenceEvidence, error) {
	_, pvUID, _ := strings.Cut(target.Volume, "/")
	cmd := exec.CommandContext(ctx, "kubectl", "--kubeconfig", kubeconfig, "-n", namespace,
		"get", "pv", "-o", "jsonpath={.items[?(@.metadata.uid=='"+pvUID+"')].spec.csi.volumeAttributes.imageName}")
	image, err := cmd.Output()
	if err != nil || len(image) == 0 {
		return environment.FenceEvidence{}, errors.New("original RBD image is unavailable")
	}
	cmd = exec.CommandContext(ctx, "docker", "exec", node, "crictl", "--runtime-endpoint", "unix:///run/k3s/containerd/containerd.sock", "pods", "-q")
	active, err := cmd.Output()
	if err != nil {
		return environment.FenceEvidence{}, err
	}
	for _, id := range strings.Fields(string(active)) {
		inspect, err := exec.CommandContext(ctx, "docker", "exec", node, "crictl", "--runtime-endpoint",
			"unix:///run/k3s/containerd/containerd.sock", "inspectp", id).Output()
		if err != nil {
			return environment.FenceEvidence{}, err
		}
		var pod struct {
			Status struct {
				State    string
				Metadata struct{ UID string }
			}
		}
		if json.Unmarshal(inspect, &pod) != nil || (pod.Status.Metadata.UID == target.Instance && pod.Status.State != "SANDBOX_NOTREADY") {
			return environment.FenceEvidence{}, errors.New("original runtime still owns the RBD image")
		}
	}
	out, err := exec.CommandContext(ctx, "docker", "exec", node+"-ceph", "rbd", "--format", "json", "status", "bento/"+string(image)).Output()
	var status struct{ Watchers []json.RawMessage }
	if err != nil || json.Unmarshal(out, &status) != nil || status.Watchers == nil || len(status.Watchers) != 0 {
		return environment.FenceEvidence{}, errors.New("original RBD image has not finished unmapping")
	}
	now := time.Now()
	return environment.FenceEvidence{Target: target, ObservedAt: now, StorageObservedAt: now,
		RuntimeStopped: true, StorageFenced: true, Source: "fixture-cri/ceph-rbd"}, nil
}
