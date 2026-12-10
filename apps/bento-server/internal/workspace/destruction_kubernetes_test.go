package workspace

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/auth"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

func TestDestructionWorkerKubernetesHTTP(t *testing.T) {
	config := os.Getenv("BENTO_DESTRUCTION_TEST_KUBECONFIG")
	node := os.Getenv("BENTO_STOP_TEST_NODE")
	namespace := os.Getenv("BENTO_DESTRUCTION_TEST_NAMESPACE")
	if config == "" || node == "" {
		t.Skip("requires disposable K3s and HostPath CSI")
	}
	if !strings.HasPrefix(namespace, "bento-destruction-test-") || !strings.HasPrefix(node, "bento-l2-ben1001") {
		t.Fatal("explicit BEN-10-01 test namespace and node are required")
	}
	db := workspaceTestDB(t)
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	kube := environment.Kubernetes{Kubeconfig: config, Context: "default", Namespace: namespace,
		Template: "destroy-test", Image: "bento-l2-ben1001-fixture:1", StorageClass: "bento-destroy-rwop",
		Capacity: "1Gi", AppDomain: "apps.example", Port: 3080}
	observerNamespace := namespace + "-evidence"
	kube.ProbeFence = func(ctx context.Context, target environment.FenceTarget) (environment.FenceEvidence, error) {
		raw, err := json.Marshal(target.StopTarget)
		if err != nil {
			return environment.FenceEvidence{}, err
		}
		cmd := exec.CommandContext(ctx, "docker", "exec", "-i",
			"-e", "BENTO_KUBECONFIG=/etc/rancher/k3s/k3s.yaml", "-e", "BENTO_KUBE_CONTEXT=default",
			"-e", "BENTO_KUBE_NAMESPACE="+namespace, "-e", "BENTO_FENCE_EVIDENCE_NAMESPACE="+observerNamespace,
			node, "/tmp/bento-l2-ben1001-fence")
		cmd.Stdin = bytes.NewReader(raw)
		if data, err := cmd.CombinedOutput(); err != nil {
			return environment.FenceEvidence{}, fmt.Errorf("fence observer: %w (%s)", err, data)
		}
		return kube.ConfigMapFenceProbe(observerNamespace)(ctx, target)
	}
	invoke := func(input []byte, args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, "kubectl", append([]string{"--kubeconfig", config, "-n", namespace}, args...)...)
		cmd.Stdin = bytes.NewReader(input)
		data, err := cmd.Output()
		var failure *exec.ExitError
		if errors.As(err, &failure) {
			return string(failure.Stderr), err
		}
		return string(data), err
	}
	run := func(args ...string) string {
		t.Helper()
		data, err := invoke(nil, args...)
		if err != nil {
			t.Fatalf("kubectl %v: %s (%v)", args, data, err)
		}
		return data
	}
	wait := func(check func() bool) {
		t.Helper()
		for !check() {
			select {
			case <-ctx.Done():
				t.Fatal("isolated K3s validation timed out")
			case <-time.After(time.Second):
			}
		}
	}
	prepare := func(member string) (environment.Allocation, environment.Observation, string) {
		t.Helper()
		allocation := environment.Allocation{WorkspaceID: member + "-workspace", Key: member + "-key",
			MemberID: member, Template: kube.Template}
		var observed environment.Observation
		wait(func() bool {
			_ = kube.Ensure(ctx, allocation)
			observed, _ = kube.Inspect(ctx, allocation)
			return observed.Confirms(allocation)
		})
		pod := run("get", "pods", "-o", "jsonpath={.items[?(@.metadata.uid=='"+observed.Instance+"')].metadata.name}")
		if pod == "" {
			t.Fatal("missing original writer Pod")
		}
		return allocation, observed, pod
	}
	target, original, writer := prepare("alice")
	_, _, control := prepare("bob")
	files := []string{"document", ".dsh/history", ".dsh/attachments/file", ".dsh/config"}
	run("exec", writer, "--", "sh", "-ec", `mkdir -p /workspace/.dsh/attachments
for file in "$@"; do printf '%s' original-proof > "/workspace/$file"; done`, "sh", files[0], files[1], files[2], files[3])
	run("exec", control, "--", "sh", "-ec", "printf %s control-proof > /workspace/document")

	stop := environment.StopTarget{Allocation: target, OperationID: "original-stop",
		Instance: original.Instance, BindingVersion: original.Version, Volume: original.Volume}
	wait(func() bool {
		state, err := kube.Stop(ctx, stop)
		if err != nil {
			t.Logf("writer release pending: %v", err)
		}
		return state == environment.StopReleased && err == nil
	})
	if run("get", "pod", writer, "--ignore-not-found", "-o", "name") != "" {
		t.Fatal("writer Pod still exists")
	}

	execute := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	execute(Schema)
	execute(`INSERT INTO default_workspace
 (member_id,workspace_id,operation_id,allocation_key,template,instance,version,volume,released)
 VALUES ($1,$2,'original-open',$3,$4,$5,$6,$7,true)`, target.MemberID, target.WorkspaceID,
		target.Key, target.Template, original.Instance, original.Version, original.Volume)
	execute(`INSERT INTO workspace_close_operation
 (operation_id,workspace_id,idempotency_key,kind,status,member_id,allocation_key,template,instance,binding_version,volume)
 SELECT 'original-stop',workspace_id,'stop','stop','succeeded',member_id,allocation_key,template,instance,version,volume
 FROM default_workspace;
 INSERT INTO bento_member_revocations (member_id,revoked_at) VALUES ('alice',now());
 INSERT INTO workspace_member_exit (operation_id,member_id,actor_id,reason,idempotency_key,workspace_id,close_operation_id)
 VALUES ('original-exit','alice','operator','test','exit','alice-workspace','original-stop');
 INSERT INTO workspace_destruction_request (request_id,workspace_id,applicant_id,reason,idempotency_key)
 VALUES ('original-request','alice-workspace','alice','test','request');
 INSERT INTO workspace_destruction_confirmation
 (confirmation_id,request_id,workspace_id,member_id,actor_id,allocation_key,template,instance,binding_version,volume,
 scope,backup_policy,created_at,expires_at)
 SELECT 'original-confirmation','original-request',workspace_id,member_id,'operator',allocation_key,template,instance,
 version,volume,'workspace_and_dsh','retain_separately',now(),now() + interval '5 minutes'
 FROM default_workspace;
 INSERT INTO workspace_destruction_operation (operation_id,workspace_id,confirmation_id,actor_id,idempotency_key,reason)
 VALUES ('original-destruction','alice-workspace','original-confirmation','operator','destroy','test')`)

	deleter := kube
	deleter.Kubeconfig = os.Getenv("BENTO_DESTRUCTION_TEST_DELETER_KUBECONFIG")
	if deleter.Kubeconfig == "" || deleter.Kubeconfig == kube.Kubeconfig {
		t.Fatal("requires an independent, restricted delete identity")
	}
	destroyer := environment.KubernetesDestroyer{Provider: kube, Deleter: deleter}
	binding, err := destroyer.PrepareDestruction(ctx, stop, "original-destruction")
	if err != nil || binding.VolumeHandle == "" || strings.Contains(binding.VolumeHandle, "/") ||
		binding.VolumeHandle == "." || binding.VolumeHandle == ".." {
		t.Fatalf("unexpected original CSI binding: %v", err)
	}
	path := "/csi-data-dir/" + binding.VolumeHandle
	csi := []string{"-n", "default", "exec", "csi-hostpathplugin-0", "-c", "hostpath", "--"}
	for _, file := range files {
		if run(append(csi, "cat", path+"/"+file)...) != "original-proof" {
			t.Fatalf("original backend file missing: %s", file)
		}
	}
	var includeCSI atomic.Bool
	destroyer.Probe = func(ctx context.Context, observation environment.DestructionObservation) (evidence environment.DestructionEvidence, err error) {
		defer func() {
			if err != nil && ctx.Err() == nil {
				t.Logf("destruction observation pending: %v", err)
			}
		}()
		if observation.Target != binding {
			return environment.DestructionEvidence{}, fmt.Errorf("probe changed original binding")
		}
		if data, err := invoke(nil, append(csi, "test", "!", "-e", path)...); err != nil {
			return environment.DestructionEvidence{}, fmt.Errorf("observe original backend path: %w (%s)", err, data)
		}
		var storage environment.CSIReclamationReceipt
		if includeCSI.Load() {
			var err error
			storage, err = kube.ObserveHostPathReclamation(ctx, observation)
			if err != nil {
				return environment.DestructionEvidence{}, err
			}
		}
		receipt, err := json.Marshal(map[string]any{
			"Observation": observation, "ObservedAt": time.Now().UTC(), "StorageReceipt": storage,
			"Source": "isolated CSI backend path observation", "OnlineDeleted": true,
		})
		if err != nil {
			return environment.DestructionEvidence{}, err
		}
		configMap, err := json.Marshal(map[string]any{
			"apiVersion": "v1", "kind": "ConfigMap",
			"metadata": map[string]string{"name": environment.DestructionReceiptName(observation), "namespace": observerNamespace},
			"data":     map[string]string{"evidence": string(receipt)},
		})
		if err != nil {
			return environment.DestructionEvidence{}, err
		}
		if data, err := invoke(configMap, "-n", observerNamespace, "apply", "-f", "-"); err != nil {
			return environment.DestructionEvidence{}, fmt.Errorf("publish test receipt: %w (%s)", err, data)
		}
		return kube.ConfigMapDestructionProbe(observerNamespace)(ctx, observation)
	}
	service := Service{DB: db, Provider: kube, Destroyer: destroyer, Operators: map[string]bool{"operator": true},
		ExitSession: func(*http.Request) (auth.Session, bool) { return auth.Session{MemberID: "operator"}, true }}
	mux := http.NewServeMux()
	service.Register(mux, func(*http.Request) (string, bool) { return "operator", true })
	portal := httptest.NewTLSServer(mux)
	defer portal.Close()
	read := func() destructionResult {
		t.Helper()
		response, err := portal.Client().Get(portal.URL + "/api/v1/operations/original-destruction")
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var got destructionResult
		if err := json.NewDecoder(response.Body).Decode(&got); err != nil || response.StatusCode != 200 ||
			got.ID != binding.OperationID ||
			got.CapacityRecovery != "pending_confirmation" ||
			got.BackupState != "pending_confirmation" {
			t.Fatalf("unexpected operation: %+v, HTTP %d: %v", got, response.StatusCode, err)
		}
		return got
	}
	if before := read(); before.OnlineDeletion != "pending_confirmation" || before.WorkspaceState != "destruction_locked" {
		t.Fatalf("operation completed before worker: %+v", before)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		service.RunDestructionOperations(ctx)
	}()
	defer func() {
		cancel()
		<-done
	}()
	wait(func() bool { return read().OnlineDeletion == "confirmed" })
	if after := read(); after.Status != "succeeded" || after.WorkspaceState != "destroyed" || after.StorageReclamation != "pending_confirmation" {
		t.Fatalf("online deletion not reflected in operation status: %+v", after)
	}
	includeCSI.Store(true)
	wait(func() bool { return read().StorageReclamation == "confirmed" })
	if run("exec", control, "--", "cat", "/workspace/document") != "control-proof" {
		t.Fatal("second account's data changed")
	}
	t.Log("Original writer released, PVC/PV and backend path absent, HTTPS confirms online deletion then CSI reclamation, control file unchanged")
}
