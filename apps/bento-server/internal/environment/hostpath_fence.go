package environment

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"
)

const hostPathDriver = "hostpath.csi.k8s.io"

// ObserveHostPathFence is a node-local observer for the isolated K3s HostPath fixture.
// It requires only read-side CRI commands and a matching successful CSI unpublish.
func (k Kubernetes) ObserveHostPathFence(ctx context.Context, stop StopTarget) (FenceEvidence, error) {
	claim, name, owner := names(stop.Allocation)
	claimUID, pv, err := k.boundVolume(ctx, claim, owner)
	if err != nil || claimUID+"/"+pv.Metadata.UID != stop.Volume || pv.Spec.CSI.Driver != hostPathDriver {
		return FenceEvidence{}, errors.New("original HostPath volume is unconfirmed")
	}
	sandbox, err := k.get(ctx, sandboxResource, name)
	if err != nil || sandbox.bindingVersion() != stop.BindingVersion ||
		!matches(sandbox, owner, claimUID, pv.Metadata.UID) || !sandbox.suspended() {
		return FenceEvidence{}, errors.New("original Sandbox is not suspended")
	}
	var checkpoint stopCheckpoint
	if json.Unmarshal([]byte(sandbox.Metadata.Annotations[stopAnnotation]), &checkpoint) != nil ||
		checkpoint.Operation != stop.OperationID || checkpoint.Instance != stop.Instance ||
		checkpoint.Driver != hostPathDriver || checkpoint.VolumeHandle != pv.Spec.CSI.VolumeHandle ||
		checkpoint.VolumeHandle == "" || checkpoint.RequestedAt.IsZero() {
		return FenceEvidence{}, errors.New("stop checkpoint does not match the original writer")
	}
	target := checkpoint.fence(stop)
	if !k.isWriterNode(ctx, target) || !criStopped(ctx, target.Instance) {
		return FenceEvidence{}, errors.New("writer runtime is unconfirmed")
	}
	csi := k
	csi.Namespace = "default"
	driver, err := csi.get(ctx, "pod", "csi-hostpathplugin-0")
	if err != nil || driver.Spec.NodeName != target.Node || driver.Metadata.DeletionTimestamp != nil {
		return FenceEvidence{}, errors.New("CSI observer is not on the original node")
	}
	logs, err := csi.run(ctx, nil, "logs", "csi-hostpathplugin-0", "-c", "hostpath",
		"--timestamps", "--since-time="+target.RequestedAt.UTC().Format(time.RFC3339Nano))
	unpublishedAt := hostPathUnpublished(logs, target)
	if err != nil || unpublishedAt.IsZero() {
		return FenceEvidence{}, errors.New("original CSI unpublish is unconfirmed")
	}
	return FenceEvidence{Target: target, ObservedAt: time.Now().UTC(), RuntimeStopped: true, StorageFenced: true,
		Source: "k3s-cri/hostpath-csi", StorageObservedAt: unpublishedAt}, nil
}

func (k Kubernetes) isWriterNode(ctx context.Context, target FenceTarget) bool {
	host, hostErr := os.Hostname()
	boot, bootErr := os.ReadFile("/proc/sys/kernel/random/boot_id")
	node, err := k.get(ctx, "node", target.Node)
	return hostErr == nil && bootErr == nil && err == nil && host == target.Node &&
		target.NodeUID != "" && node.Metadata.UID == target.NodeUID && node.Metadata.DeletionTimestamp == nil &&
		node.Status.NodeInfo.BootID != "" && node.Status.NodeInfo.BootID == strings.TrimSpace(string(boot))
}

func criStopped(ctx context.Context, podUID string) bool {
	socket := "unix:///run/k3s/containerd/containerd.sock"
	for _, args := range [][]string{{"ps", "-a", "-o", "json"}, {"pods", "-o", "json"}} {
		data, err := exec.CommandContext(ctx, "crictl", append([]string{"--runtime-endpoint", socket}, args...)...).Output()
		if err != nil || runtimeHasWriter(data, args[0], podUID) {
			return false
		}
	}
	return true
}

func runtimeHasWriter(data []byte, kind, podUID string) bool {
	var result struct {
		Containers []struct {
			State  string
			Labels map[string]string
		}
		Items []struct {
			State    string
			Metadata struct{ UID string }
		}
	}
	if json.Unmarshal(data, &result) != nil || podUID == "" {
		return true
	}
	switch kind {
	case "ps":
		if result.Containers == nil {
			return true
		}
		for _, c := range result.Containers {
			if c.Labels["io.kubernetes.pod.uid"] == podUID && c.State != "CONTAINER_EXITED" {
				return true
			}
		}
	case "pods":
		if result.Items == nil {
			return true
		}
		for _, p := range result.Items {
			if p.Metadata.UID == podUID && p.State != "SANDBOX_NOTREADY" {
				return true
			}
		}
	default:
		return true
	}
	return false
}

func hostPathUnpublished(data []byte, target FenceTarget) time.Time {
	for _, line := range strings.Split(string(data), "\n") {
		stamp, _, _ := strings.Cut(line, " ")
		at, err := time.Parse(time.RFC3339Nano, stamp)
		_, payload, ok := strings.Cut(line, "gRPCCall: ")
		if err != nil || at.Before(target.RequestedAt) || !ok {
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
			event.Request.VolumeID == target.VolumeHandle && strings.HasPrefix(event.Request.TargetPath, "/var/lib/kubelet/pods/"+target.Instance+"/volumes/kubernetes.io~csi/") &&
			string(event.Error) == `""` && string(event.Response) == "{}" {
			return at
		}
	}
	return time.Time{}
}

// ObserveHostPathStops discovers pending checkpoints on a dedicated HostPath
// node. The existing node, runtime and CSI checks still decide every receipt.
func (k Kubernetes) ObserveHostPathStops(ctx context.Context, namespace string) error {
	data, err := k.run(ctx, nil, "get", sandboxResource, "-o", "json")
	if err != nil {
		return err
	}
	var list struct{ Items []fields }
	if err = json.Unmarshal(data, &list); err != nil {
		return err
	}
	var failures []error
	for _, s := range list.Items {
		var c stopCheckpoint
		if !s.suspended() || s.Metadata.Annotations[releasedAnnotation] != "" || json.Unmarshal([]byte(s.Metadata.Annotations[stopAnnotation]), &c) != nil || c.HostPathTarget == nil || c.Driver != hostPathDriver {
			continue
		}
		_, name, _ := names(c.HostPathTarget.Allocation)
		if name != s.Metadata.Name {
			continue
		}
		evidence, err := k.ObserveHostPathFence(ctx, *c.HostPathTarget)
		if err == nil {
			err = k.PublishFenceEvidence(ctx, namespace, evidence)
		}
		if err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
