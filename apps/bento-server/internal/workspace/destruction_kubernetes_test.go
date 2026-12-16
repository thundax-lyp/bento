package workspace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	"github.com/thundax-lyp/bento/apps/bento-server/internal/testfixture"
)

func TestDestructionWorkerKubernetesHTTP(t *testing.T) {
	config := os.Getenv("BENTO_DESTRUCTION_TEST_KUBECONFIG")
	node := os.Getenv("BENTO_STOP_TEST_NODE")
	namespace := os.Getenv("BENTO_DESTRUCTION_TEST_NAMESPACE")
	physical := os.Getenv("BENTO_HOSTPATH_PHYSICAL_RECOVERY") == "true"
	if config == "" || node == "" {
		t.Skip("requires disposable K3s and HostPath CSI")
	}
	base := testfixture.Name(t, "ben1001")
	rejoin := testfixture.Name(t, "ben0905")
	if physical {
		if node != base+"-capacity" || !strings.HasPrefix(namespace, "bento-destruction-test-capacity-") {
			t.Fatal("dedicated capacity node and namespace required")
		}
	} else if !strings.HasPrefix(namespace, "bento-destruction-test-") || (node != rejoin && node != base) {
		t.Fatal("explicit isolated BEN-10-01 or BEN-09-05 node required")
	}
	db := workspaceTestDB(t)
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Minute)
	defer cancel()
	kube := environment.Kubernetes{Kubeconfig: config, Context: "default", Namespace: namespace,
		Template: "destroy-test", Image: base + "-fixture:1", StorageClass: "bento-destroy-rwop",
		Capacity: "1Gi", AppDomain: "apps.example", Port: 3080}
	if physical {
		kube.Image = os.Getenv("BENTO_CAPACITY_TEST_IMAGE")
		if kube.Image == "" {
			t.Fatal("set BENTO_CAPACITY_TEST_IMAGE to the prepared DSH image")
		}
	}
	if image := os.Getenv("BENTO_REJOIN_TEST_IMAGE"); image != "" {
		if !strings.HasPrefix(image, rejoin+"-") || node != rejoin {
			t.Fatal("explicit isolated BEN-09-05 test image and node are required")
		}
		kube.Image = image
	}
	observerNamespace := namespace + "-evidence"
	kube.ProbeFence = func(ctx context.Context, target environment.FenceTarget) (environment.FenceEvidence, error) {
		raw, err := json.Marshal(target.StopTarget)
		if err != nil {
			return environment.FenceEvidence{}, err
		}
		cmd := exec.CommandContext(ctx, "docker", "exec", "-i",
			"-e", "BENTO_KUBECONFIG=/etc/rancher/k3s/k3s.yaml", "-e", "BENTO_KUBE_CONTEXT=default",
			"-e", "BENTO_KUBE_NAMESPACE="+namespace, "-e", "BENTO_FENCE_EVIDENCE_NAMESPACE="+observerNamespace,
			node, "/tmp/"+base+"-fence")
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
	if physical {
		run("exec", writer, "--", "dd", "if=/dev/urandom", "of=/workspace/allocated.bin", "bs=1048576", "count=8")
	}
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
 FROM default_workspace`)

	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		issuerURL := "http://" + r.Host
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"issuer": issuerURL, "authorization_endpoint": issuerURL + "/authorize",
			"token_endpoint": issuerURL + "/token", "jwks_uri": issuerURL + "/jwks",
		})
	}))
	defer issuer.Close()
	issuerURL := issuer.URL
	portal := httptest.NewUnstartedServer(nil)
	defer portal.Close()
	identity, err := auth.New(ctx, issuerURL, "bento", "test", "https://"+portal.Listener.Addr().String(), map[auth.Identity]string{
		{Issuer: issuerURL, Subject: "alice-sub"}:    "alice",
		{Issuer: issuerURL, Subject: "carol-sub"}:    "carol",
		{Issuer: issuerURL, Subject: "operator-sub"}: "operator",
	}, db, nil)
	if err != nil {
		t.Fatal(err)
	}
	session := func(member, token string) {
		t.Helper()
		execute(`INSERT INTO bento_login_sessions (session_id, member_id, expires_at) VALUES ($1,$2,now() + interval '1 hour')`,
			fmt.Sprintf("%x", sha256.Sum256([]byte(token))), member)
	}
	session("operator", "ops-cookie")
	session("alice", "alice-old")
	session("carol", "carol-old")
	service := Service{DB: db, Provider: kube, Template: kube.Template, Retention: time.Hour,
		KnownMember: identity.KnowsMember, Operators: map[string]bool{"operator": true}, ExitSession: identity.FromRequest}
	mux := http.NewServeMux()
	identity.RegisterAdmission(mux, func(_ context.Context, member string) (auth.Role, error) {
		if service.Operators[member] {
			return auth.Operator, nil
		}
		return auth.Member, nil
	}, service.RequireOperator, service.RestoreMember)
	service.Register(mux, identity.ReadSession)
	portal.Config.Handler = mux
	portal.StartTLS()
	send := func(method, path, token, key, body string, want int) string {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, portal.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.AddCookie(&http.Cookie{Name: "__Host-bento-session", Value: token})
		req.Header.Set("Origin", portal.URL)
		req.Header.Set("Idempotency-Key", key)
		resp, err := portal.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != want || resp.TLS == nil {
			t.Fatalf("%s %s: status %d, want %d, body %s, err %v", method, path, resp.StatusCode, want, data, err)
		}
		return string(data)
	}
	exit := func(member string) exitResult {
		t.Helper()
		path := "/api/v1/ops/members/" + member + "/exit"
		first := send("POST", path, "ops-cookie", "exit", `{"reason":"test"}`, 202)
		retry := send("POST", path, "ops-cookie", "exit", `{"reason":"test"}`, 202)
		var original, replay exitResult
		if json.Unmarshal([]byte(first), &original) != nil || json.Unmarshal([]byte(retry), &replay) != nil ||
			original.ID == "" || original.ID != replay.ID {
			t.Fatalf("exit replay changed operation: %s / %s", first, retry)
		}
		return original
	}
	restore := func(member, exitID string) {
		t.Helper()
		input, _ := json.Marshal(map[string]string{"issuer": issuerURL, "subject": member + "-sub", "reason": "approved"})
		data := send("POST", "/api/v1/ops/member-exits/"+exitID+"/restore", "ops-cookie", "", string(input), 200)
		if !strings.Contains(data, `"memberId":"`+member+`"`) {
			t.Fatalf("restoration changed membership: %s", data)
		}
		// The signed OIDC callback is covered by TestAdmissionHTTP. This fixture
		// provisions a fresh DB-backed cookie after the operator restores access.
		session(member, member+"-new")
	}
	const defaultWorkspace = "/api/v1/workspaces/default"
	const operations = "/api/v1/operations/"
	memberPath := "/api/v1/workspaces/" + target.WorkspaceID + "/destruction-requests"
	var request destructionRequest
	if err := json.Unmarshal([]byte(send("POST", memberPath, "alice-old", "request", `{"reason":"test"}`, 201)), &request); err != nil {
		t.Fatal(err)
	}
	aliceExit := exit("alice")
	opsPath := "/api/v1/ops/workspaces/" + target.WorkspaceID
	input, _ := json.Marshal(destructionConfirmationInput{RequestID: request.ID, MemberID: "alice",
		Scope: destructionOnlineScope, BackupPolicy: destructionBackupPolicy})
	var confirmation destructionConfirmation
	if err := json.Unmarshal([]byte(send("POST", opsPath+"/destruction-confirmations", "ops-cookie", "", string(input), 201)), &confirmation); err != nil {
		t.Fatal(err)
	}
	var accepted destructionResult
	if err := json.Unmarshal([]byte(send("POST", opsPath+"/destroy", "ops-cookie", "destroy",
		`{"confirmationId":"`+confirmation.ID+`","reason":"test"}`, 202)), &accepted); err != nil {
		t.Fatal(err)
	}
	restore("alice", aliceExit.ID)
	send("GET", defaultWorkspace, "alice-old", "", "", 401)
	send("POST", defaultWorkspace+"/open", "alice-new", "replacement", "", 409)

	deleter := kube
	deleter.Kubeconfig = os.Getenv("BENTO_DESTRUCTION_TEST_DELETER_KUBECONFIG")
	if deleter.Kubeconfig == "" || deleter.Kubeconfig == kube.Kubeconfig {
		t.Fatal("requires an independent, restricted delete identity")
	}
	destroyer := environment.KubernetesDestroyer{Provider: kube, Deleter: deleter}
	binding, err := destroyer.PrepareDestruction(ctx, stop, accepted.ID)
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
	if physical {
		destroyer.Provider.Kubeconfig = os.Getenv("BENTO_DESTRUCTION_TEST_PROVIDER_KUBECONFIG")
		if destroyer.Provider.Kubeconfig == "" || destroyer.Provider.Kubeconfig == config || destroyer.Provider.Kubeconfig == deleter.Kubeconfig {
			t.Fatal("requires separate read-only evidence access")
		}
		destroyer.HostPathMeterNamespace = observerNamespace
		destroyer.Probe = destroyer.Provider.ConfigMapDestructionProbe(observerNamespace)
	} else {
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
	}
	service.Destroyer = destroyer
	read := func() destructionResult {
		t.Helper()
		var got destructionResult
		data := send("GET", operations+accepted.ID, "ops-cookie", "", "", 200)
		if err := json.Unmarshal([]byte(data), &got); err != nil || got.ID != binding.OperationID ||
			(!physical && got.CapacityRecovery != "pending_confirmation") || got.BackupState != "pending_confirmation" {
			t.Fatalf("unexpected operation: %s (%v)", data, err)
		}
		return got
	}
	if before := read(); before.CapacityRecovery != "pending_confirmation" || before.OnlineDeletion != "pending_confirmation" || before.WorkspaceState != "destruction_locked" {
		t.Fatalf("operation completed before worker: %+v", before)
	}
	if physical {
		t.Logf("operation %s capacityRecovery=pending_confirmation", binding.OperationID)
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
	if after := read(); after.Status != "succeeded" || after.WorkspaceState != "destroyed" || (!physical && after.StorageReclamation != "pending_confirmation") {
		t.Fatalf("online deletion not reflected in operation status: %+v", after)
	}
	if physical {
		wait(func() bool {
			got := read()
			if got.CapacityRecovery == "pending_confirmation" {
				if got.CapacityRecoveredBytes != nil || got.CapacityRecoveredAt != nil {
					t.Fatal("premature physical credit")
				}
				t.Logf("operation %s storageReclamation=%s capacityRecovery=pending_confirmation at=%s", got.ID, got.StorageReclamation, time.Now().UTC())
				return false
			}
			if got.CapacityRecovery != "confirmed" || got.StorageReclamation != "confirmed" || got.CapacityRecoveryBasis != environment.HostPathAllocationReleased || got.CapacityRecoveredBytes == nil || *got.CapacityRecoveredBytes < 8<<20 || got.CapacityRecoveredAt == nil {
				t.Fatalf("physical confirmation invalid %+v", got)
			}
			t.Logf("operation %s capacityRecovery=confirmed bytes=%d at=%s", got.ID, *got.CapacityRecoveredBytes, got.CapacityRecoveredAt.UTC())
			return true
		})
	} else {
		includeCSI.Store(true)
	}
	wait(func() bool { return read().StorageReclamation == "confirmed" })
	if run("exec", control, "--", "cat", "/workspace/document") != "control-proof" {
		t.Fatal("second account's data changed")
	}
	workspace := func(token string) summary {
		t.Helper()
		var current summary
		if err := json.Unmarshal([]byte(send("GET", defaultWorkspace, token, "", "", 200)), &current); err != nil {
			t.Fatal(err)
		}
		return current
	}
	writerFor := func(current summary) (string, string) {
		t.Helper()
		var pod, volume string
		if err := db.QueryRowContext(ctx, "SELECT instance, volume FROM default_workspace WHERE workspace_id = $1",
			current.WorkspaceID).Scan(&pod, &volume); err != nil {
			t.Fatal(err)
		}
		return pod, volume
	}
	podName := func(uid string) string {
		return run("get", "pods", "-o", "jsonpath={.items[?(@.metadata.uid=='"+uid+"')].metadata.name}")
	}
	initialOpen := func(token, key string) summary {
		t.Helper()
		var accepted operation
		data := send("POST", defaultWorkspace+"/open", token, key, "", 202)
		if json.Unmarshal([]byte(data), &accepted) != nil || accepted.ID == "" {
			t.Fatalf("missing initial operation: %s", data)
		}
		var current summary
		wait(func() bool {
			send("GET", operations+accepted.ID, token, "", "", 200)
			current = workspace(token)
			return current.EnvironmentState == "ready"
		})
		return current
	}
	replacement := initialOpen("alice-new", "replacement")
	pod, volume := writerFor(replacement)
	if replacement.WorkspaceID == target.WorkspaceID || volume == original.Volume || pod == original.Instance {
		t.Fatal("replacement reused the original Workspace, volume or writer")
	}
	run("exec", podName(pod), "--", "sh", "-ec", `for file in "$@"; do test ! -e "/workspace/$file"; done`,
		"sh", files[0], files[1], files[2], files[3])
	send("GET", defaultWorkspace, "alice-old", "", "", 401)
	send("GET", operations+aliceExit.ID, "ops-cookie", "", "", 200)
	if got := read(); physical && got.CapacityRecovery != "confirmed" {
		t.Fatal("lost capacity receipt")
	}

	retained := initialOpen("carol-old", "initial")
	oldPod, oldVolume := writerFor(retained)
	run("exec", podName(oldPod), "--", "sh", "-ec", "printf %s retained-proof > /workspace/document")
	carolExit := exit("carol")
	restore("carol", carolExit.ID)
	send("GET", defaultWorkspace, "carol-old", "", "", 401)
	send("POST", defaultWorkspace+"/open", "carol-new", "rejoin", "", 409)
	workers := make(chan struct{}, 2)
	go func() { defer func() { workers <- struct{}{} }(); service.RunCloseOperations(ctx) }()
	go func() { defer func() { workers <- struct{}{} }(); service.RunReopenOperations(ctx) }()
	defer func() { cancel(); <-workers; <-workers }()
	wait(func() bool {
		data := send("GET", operations+carolExit.ID, "ops-cookie", "", "", 200)
		return strings.Contains(data, `"writeReleased":true`)
	})
	send("POST", defaultWorkspace+"/open", "carol-new", "rejoin", "", 202)
	var rejoined summary
	wait(func() bool { rejoined = workspace("carol-new"); return rejoined.EnvironmentState == "ready" })
	newPod, newVolume := writerFor(rejoined)
	if rejoined.WorkspaceID != retained.WorkspaceID || newVolume != oldVolume || newPod == oldPod ||
		run("exec", podName(newPod), "--", "cat", "/workspace/document") != "retained-proof" {
		t.Fatal("retained reopen did not preserve Workspace, volume and file under a new writer")
	}
	t.Log("Explicit HTTPS restoration checked both retained and destroyed Workspaces with real PVC/PV and file reads")

	t.Log("Original writer released, PVC/PV and backend path absent, HTTPS confirms online deletion then CSI reclamation, control file unchanged")
}
