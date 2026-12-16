package environment

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/testfixture"
)

func TestKubernetesStopWithLocalCSI(t *testing.T) {
	config, nodeContainer := os.Getenv("BENTO_STOP_TEST_KUBECONFIG"), os.Getenv("BENTO_STOP_TEST_NODE")
	if config == "" || nodeContainer == "" {
		t.Skip("requires a disposable K3s cluster with Agent Sandbox and HostPath CSI")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 220*time.Second)
	defer cancel()
	image := os.Getenv("BENTO_STOP_TEST_IMAGE")
	if image == "" {
		image = testfixture.Name(t, "kube-fixture") + ":1"
	}
	k := Kubernetes{Kubeconfig: config, Context: "default", Namespace: "bento-sandbox",
		Template: "stop-test", Image: image, StorageClass: "bento-stop-rwop",
		Capacity: "1Gi", AppDomain: "apps.example", Port: 3080}
	id := fmt.Sprint(time.Now().UnixNano())
	a := Allocation{WorkspaceID: id, MemberID: "stop-test", Key: id, Template: k.Template}
	claim, sandboxName, owner := names(a)
	wait := func(step func() bool) {
		t.Helper()
		for !step() {
			select {
			case <-ctx.Done():
				t.Fatal("timed out waiting for the isolated Kubernetes test")
			case <-time.After(time.Second):
			}
		}
	}
	var running Observation
	wait(func() bool {
		_ = k.Ensure(ctx, a)
		running, _ = k.Inspect(ctx, a)
		return running.Confirms(a)
	})
	payload := []byte("retained workspace data across a verified release")
	if _, err := k.run(ctx, payload, "exec", "-i", sandboxName, "-c", "dsh", "--",
		"sh", "-c", "cat > /workspace/reopen-proof.txt"); err != nil {
		t.Fatal(err)
	}
	target := StopTarget{a, "test-stop", running.Instance, running.Version, running.Volume}
	reopen := ReopenTarget{Released: target, OperationID: "test-reopen", Generation: "2"}
	runnerConfig := os.Getenv("BENTO_RETRIEVAL_TEST_KUBECONFIG")
	ret := KubernetesRetrier{Provider: k, Runner: k, Image: k.Image}
	ret.Runner.Kubeconfig = runnerConfig
	fetch := RetrievalTarget{Released: target, OperationID: "test-retrieval-" + id,
		RelativePath: "reopen-proof.txt", RetainUntil: time.Now().Add(10 * time.Minute)}
	if runnerConfig != "" {
		if _, err := k.run(ctx, nil, "exec", sandboxName, "-c", "dsh", "--",
			"ln", "-s", "reopen-proof.txt", "/workspace/retrieval-alias.txt"); err != nil {
			t.Fatal(err)
		}
		assertRetrievalRejected(t, ctx, ret, fetch)
	}
	wrong := target
	wrong.Instance = "different-pod"
	if state, err := k.Stop(ctx, wrong); state != StopPending || err == nil {
		t.Fatalf("stop accepted a different Pod: %s, %v", state, err)
	}
	if state, err := k.Stop(ctx, target); state != StopPending || err != nil {
		t.Fatalf("suspension did not enter confirmation: %s, %v", state, err)
	}
	wait(func() bool {
		sandbox, err := k.get(ctx, sandboxResource, sandboxName)
		return err == nil && sandbox.suspended()
	})
	if state, err := k.Stop(ctx, target); state != StopPending || err != nil {
		t.Fatalf("Sandbox suspension alone completed the stop: %s, %v", state, err)
	}
	if runnerConfig != "" {
		assertRetrievalRejected(t, ctx, ret, fetch)
	}
	if _, err := k.Reopen(ctx, reopen); err == nil {
		t.Fatal("reopen resumed a Sandbox without verified write-right recovery")
	}
	if _, err := k.Inspect(ctx, a); err == nil {
		t.Fatal("suspended environment remained ready")
	}
	k.ProbeFence = func(context.Context, FenceTarget) (FenceEvidence, error) {
		return FenceEvidence{}, context.DeadlineExceeded
	}
	if state, err := k.Stop(ctx, target); state != StopPending || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("observer timeout completed the stop: %s, %v", state, err)
	}
	conflict := target
	conflict.OperationID = "different-stop"
	if state, err := k.Stop(ctx, conflict); state != StopPending || err == nil {
		t.Fatalf("another operation reused the stop checkpoint: %s, %v", state, err)
	}
	k.ProbeFence = func(ctx context.Context, target FenceTarget) (FenceEvidence, error) {
		return localFence(ctx, k, nodeContainer, target)
	}
	if binary := os.Getenv("BENTO_STOP_TEST_FENCE_BIN"); binary != "" {
		observer := os.Getenv("BENTO_STOP_TEST_FENCE_KUBECONFIG")
		reader := k
		reader.Kubeconfig = os.Getenv("BENTO_STOP_TEST_FENCE_READER")
		probe := reader.ConfigMapFenceProbe("bento-fence")
		k.ProbeFence = probe
		if state, err := k.Stop(ctx, target); state != StopPending || err == nil {
			t.Fatalf("missing configured receipt completed the stop: %s, %v", state, err)
		}
		k.ProbeFence = func(ctx context.Context, target FenceTarget) (FenceEvidence, error) {
			input, err := json.Marshal(target.StopTarget)
			if err != nil {
				return FenceEvidence{}, err
			}
			cmd := exec.CommandContext(ctx, "docker", "exec", "-i", "-e", "BENTO_KUBECONFIG="+observer,
				"-e", "BENTO_KUBE_CONTEXT=default", "-e", "BENTO_KUBE_NAMESPACE=bento-sandbox",
				"-e", "BENTO_FENCE_EVIDENCE_NAMESPACE=bento-fence", nodeContainer, binary)
			cmd.Stdin = strings.NewReader(string(input))
			if out, err := cmd.CombinedOutput(); err != nil {
				return FenceEvidence{}, fmt.Errorf("node observer: %w: %s", err, out)
			}
			return probe(ctx, target)
		}
	}
	wait(func() bool {
		state, err := k.Stop(ctx, target)
		if err != nil {
			t.Logf("fence verification: %v", err)
		}
		return state == StopReleased && err == nil
	})
	claimUID, volumeUID, err := k.volume(ctx, claim, owner)
	if err != nil || claimUID+"/"+volumeUID != target.Volume {
		t.Fatalf("original PVC/PV not retained: %v", err)
	}
	t.Log("Sandbox suspended; original CRI process stopped and CSI NodeUnpublish succeeded; original PVC/PV retained")
	if runnerConfig != "" {
		exerciseRetrieval(t, ctx, ret, fetch, payload)
		if os.Getenv("BENTO_WORKSPACE_TEST_DATABASE_URL") != "" {
			fixture, err := json.Marshal(fetch)
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(ctx, "go", "test", "../workspace", "-run", "^TestRetrievalKubernetesHTTP$", "-count=1", "-v")
			cmd.Env = append(os.Environ(), "BENTO_RETRIEVAL_HTTP_TEST_TARGET="+string(fixture))
			output, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("HTTPS and Kubernetes retrieval: %v\n%s", err, output)
			}
			t.Logf("HTTPS and Kubernetes retrieval:\n%s", output)
		}
	}

	for _, mutate := range []func(*ReopenTarget){
		func(r *ReopenTarget) { r.Released.OperationID = "stale-stop" },
		func(r *ReopenTarget) { r.Released.Instance = "stale-writer" },
		func(r *ReopenTarget) { r.Released.Volume = "replaced-volume" },
	} {
		invalid := reopen
		mutate(&invalid)
		if _, err := k.Reopen(ctx, invalid); err == nil {
			t.Fatal("mismatched stop evidence or volume allowed reopen")
		}
	}
	var reopened Observation
	wait(func() bool {
		reopened, _ = k.Reopen(ctx, reopen)
		return reopened.Confirms(a)
	})
	if reopened.Instance == running.Instance || reopened.Version == running.Version || reopened.Volume != running.Volume {
		t.Fatal("reopen did not rotate the writer and retain the exact volume identity")
	}
	replayed, err := k.Reopen(ctx, reopen)
	if err != nil || replayed.Instance != reopened.Instance || replayed.Version != reopened.Version {
		t.Fatalf("reopen replay changed the binding: %v", err)
	}
	another := reopen
	another.OperationID = "another-reopen"
	if _, err := k.Reopen(ctx, another); err == nil {
		t.Fatal("another reopen consumed the same old stop checkpoint")
	}
	if state, err := k.Stop(ctx, target); state != StopPending || err == nil {
		t.Fatal("the old stop was able to act on the new binding")
	}
	content, err := k.run(ctx, nil, "exec", sandboxName, "-c", "dsh", "--", "cat", "/workspace/reopen-proof.txt")
	if err != nil || sha256.Sum256(content) != sha256.Sum256(payload) {
		t.Fatalf("reopened Pod did not read the original file checksum: %v", err)
	}
	t.Log("reopen retained file SHA-256 on the original PVC/PV, rotated Pod UID and binding, and reused the reservation")

	secondStop := StopTarget{a, "second-stop", reopened.Instance, reopened.Version, reopened.Volume}
	wait(func() bool {
		state, _ := k.Stop(ctx, secondStop)
		return state == StopReleased
	})
	if _, err := k.run(ctx, nil, "delete", "pvc", claim); err != nil {
		t.Fatal(err)
	}
	next := ReopenTarget{Released: secondStop, OperationID: "second-reopen", Generation: "3"}
	if _, err := k.Reopen(ctx, next); err == nil {
		t.Fatal("missing claim allowed reopen")
	}
	if err := k.create(ctx, "v1", "PersistentVolumeClaim", claim, map[string]string{"bento-owner": owner}, object{
		"storageClassName": k.StorageClass, "accessModes": []string{"ReadWriteOncePod"},
		"resources": object{"requests": object{"storage": k.Capacity}},
	}); err != nil {
		t.Fatal(err)
	}
	wait(func() bool {
		currentClaim, currentPV, err := k.volume(ctx, claim, owner)
		return err == nil && currentClaim != claimUID && currentPV != volumeUID
	})
	if _, err := k.Reopen(ctx, next); err == nil {
		t.Fatal("replacement claim with the same name allowed reopen")
	}
	state, err := k.get(ctx, sandboxResource, sandboxName)
	if err != nil || !state.suspended() {
		t.Fatalf("missing or replaced volume resumed the Sandbox: %v", err)
	}
	t.Log("same-name replacement PVC/PV leaves the Sandbox suspended")
}

// localFence is only an observer for a trusted, single-node test fixture.
func localFence(ctx context.Context, k Kubernetes, nodeContainer string, target FenceTarget) (FenceEvidence, error) {
	e := FenceEvidence{Target: target}
	node, err := k.get(ctx, "node", target.Node)
	if err != nil || node.Metadata.UID != target.NodeUID {
		return e, errors.New("test node UID mismatch")
	}
	host, err := exec.CommandContext(ctx, "docker", "exec", nodeContainer, "hostname").Output()
	if err != nil || strings.TrimSpace(string(host)) != target.Node {
		return e, errors.New("test runtime node mismatch")
	}
	socket := "unix:///run/k3s/containerd/containerd.sock"
	data, err := exec.CommandContext(ctx, "docker", "exec", nodeContainer, "crictl", "--runtime-endpoint", socket,
		"ps", "-a", "-o", "json").Output()
	if err != nil {
		return e, err
	}
	var runtime struct {
		Containers []struct {
			State  string
			Labels map[string]string
		}
	}
	if err := json.Unmarshal(data, &runtime); err != nil || runtime.Containers == nil {
		return e, errors.New("test runtime did not return container states")
	}
	e.RuntimeStopped = true
	for _, c := range runtime.Containers {
		if c.Labels["io.kubernetes.pod.uid"] == target.Instance && c.State != "CONTAINER_EXITED" {
			e.RuntimeStopped = false
		}
	}
	logs, err := k.run(ctx, nil, "logs", "-n", "default", "csi-hostpathplugin-0", "-c", "hostpath",
		"--since-time="+target.RequestedAt.Format(time.RFC3339Nano))
	if err != nil {
		return e, err
	}
	for _, line := range strings.Split(string(logs), "\n") {
		_, payload, ok := strings.Cut(line, "gRPCCall: ")
		if !ok {
			continue
		}
		var event struct {
			Method  string
			Request struct {
				VolumeID   string `json:"volume_id"`
				TargetPath string `json:"target_path"`
			}
			Error, Response json.RawMessage
		}
		if json.Unmarshal([]byte(payload), &event) == nil && event.Method == "/csi.v1.Node/NodeUnpublishVolume" &&
			event.Request.VolumeID == target.VolumeHandle && strings.Contains(event.Request.TargetPath, "/pods/"+target.Instance+"/") &&
			string(event.Error) == `""` && string(event.Response) == "{}" {
			e.StorageFenced = true
		}
	}
	e.ObservedAt = time.Now().UTC()
	return e, nil
}

func exerciseRetrieval(t *testing.T, ctx context.Context, r KubernetesRetrier, target RetrievalTarget, want []byte) {
	t.Helper()
	for _, change := range []func(*RetrievalTarget){
		func(x *RetrievalTarget) { x.RetainUntil = time.Now().Add(-time.Second) },
		func(x *RetrievalTarget) { x.Released.Volume = "different-pvc/different-pv" },
		func(x *RetrievalTarget) { x.RelativePath = "../reopen-proof.txt" },
	} {
		modified := target
		change(&modified)
		assertRetrievalRejected(t, ctx, r, modified)
	}
	var out bytes.Buffer
	result, err := r.Retrieve(ctx, target, &out)
	if err != nil || result.Cleanup != "confirmed" || result.JobUID == "" || !bytes.Equal(out.Bytes(), want) {
		t.Fatalf("authorized retrieval did not return exact bytes with confirmed cleanup: %v (%+v)", err, result)
	}
	alias := target
	alias.OperationID += "-alias"
	alias.RelativePath = "retrieval-alias.txt"
	out.Reset()
	result, err = r.Retrieve(ctx, alias, &out)
	if err == nil || out.Len() != 0 || result.Cleanup != "confirmed" || result.JobUID == "" {
		t.Fatalf("symlink was not rejected with confirmed cleanup: %v (%+v)", err, result)
	}
	t.Log("retrieved the authorized original file; invalid states and symlink refused; both Jobs cleaned")
}

func assertRetrievalRejected(t *testing.T, ctx context.Context, r KubernetesRetrier, target RetrievalTarget) {
	t.Helper()
	var out bytes.Buffer
	result, err := r.Retrieve(ctx, target, &out)
	if err == nil || out.Len() != 0 || result.Cleanup != "not_started" || result.JobUID != "" {
		t.Fatalf("invalid retrieval started a Job or returned data: %v (%+v)", err, result)
	}
}
