package environment

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestKubernetesStopWithLocalCSI(t *testing.T) {
	config, nodeContainer := os.Getenv("BENTO_STOP_TEST_KUBECONFIG"), os.Getenv("BENTO_STOP_TEST_NODE")
	if config == "" || nodeContainer == "" {
		t.Skip("requires a disposable K3s cluster with Agent Sandbox and HostPath CSI")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	k := Kubernetes{Kubeconfig: config, Context: "default", Namespace: "bento-sandbox",
		Template: "stop-test", Image: "bento-l2-kube-fixture:1", StorageClass: "bento-stop-rwop",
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
	target := StopTarget{a, "test-stop", running.Instance, running.Version, running.Volume}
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
