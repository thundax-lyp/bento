package environment

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

const longhornDriver = "driver.longhorn.io"

var fenceObjectName = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`)

// ObserveLimaLonghornFence runs on the host that controls the dedicated Lima
// guests. A power-off recovery requires the operator to keep the writer off
// through the handover. A routine stop uses the original guest's CRI and mount.
func (k Kubernetes) ObserveLimaLonghornFence(ctx context.Context, sandboxName, operation, control, writer string, powerOffHeld bool) (FenceEvidence, error) {
	if !fenceObjectName.MatchString(sandboxName) || !fenceObjectName.MatchString(control) ||
		!fenceObjectName.MatchString(writer) || control == writer {
		return FenceEvidence{}, errors.New("invalid Sandbox or Lima instance name")
	}
	cluster, err := k.get(ctx, "namespace", "kube-system")
	controlUID, controlErr := limaOutput(ctx, "shell", control, "--", "sudo", "kubectl",
		"get", "ns", "kube-system", "-o", "jsonpath={.metadata.uid}")
	if err != nil || controlErr != nil || cluster.Metadata.UID == "" || cluster.Metadata.UID != controlUID {
		return FenceEvidence{}, errors.New("Lima control plane identity is unconfirmed")
	}
	sandbox, err := k.get(ctx, sandboxResource, sandboxName)
	if err != nil {
		return FenceEvidence{}, err
	}
	raw := sandbox.Metadata.Annotations[stopAnnotation]
	var checkpoint stopCheckpoint
	if json.Unmarshal([]byte(raw), &checkpoint) != nil || checkpoint.LonghornTarget == nil ||
		operation == "" || checkpoint.Operation != operation || checkpoint.NodeUID == "" || checkpoint.Node != writer ||
		checkpoint.RequestedAt.IsZero() || checkpoint.RequestedAt.After(time.Now()) ||
		checkpoint.Driver != longhornDriver || !fenceObjectName.MatchString(checkpoint.Instance) ||
		!fenceObjectName.MatchString(checkpoint.VolumeHandle) || sandbox.Spec.OperatingMode != "Suspended" {
		return FenceEvidence{}, errors.New("original Longhorn stop checkpoint is unconfirmed")
	}
	original := *checkpoint.LonghornTarget
	if original.OperationID != checkpoint.Operation || original.Instance != checkpoint.Instance ||
		original.BindingVersion == "" || original.BindingVersion != sandbox.bindingVersion() {
		return FenceEvidence{}, errors.New("original Longhorn binding version is unconfirmed")
	}
	claim, name, owner := names(original.Allocation)
	claimUID, pv, err := k.boundVolume(ctx, claim, owner)
	if err != nil || name != sandboxName || pv.Spec.CSI.Driver != checkpoint.Driver ||
		pv.Spec.CSI.VolumeHandle != checkpoint.VolumeHandle || original.Volume != claimUID+"/"+pv.Metadata.UID ||
		!matches(sandbox, owner, claimUID, pv.Metadata.UID) {
		return FenceEvidence{}, errors.New("original Longhorn binding is unconfirmed")
	}
	target := checkpoint.fence(original)
	node, err := k.get(ctx, "node", writer)
	if err != nil || node.Metadata.UID != target.NodeUID || node.Metadata.DeletionTimestamp != nil {
		return FenceEvidence{}, errors.New("original writer node identity changed")
	}
	if powerOffHeld {
		if !limaStopped(ctx, writer) {
			return FenceEvidence{}, errors.New("original VM power-off is unconfirmed")
		}
		if err := k.markLimaOutOfService(ctx, writer, target.NodeUID); err != nil {
			return FenceEvidence{}, err
		}
	}
	if !sandbox.suspended() {
		return FenceEvidence{}, errors.New("original Sandbox has not confirmed Pod termination")
	}
	if _, exists, err := k.lookup(ctx, "pod", sandboxName); err != nil || exists {
		return FenceEvidence{}, errors.New("old Pod absence is unconfirmed")
	}
	storageObservedAt, err := k.longhornDetached(ctx, pv, target)
	if err != nil {
		return FenceEvidence{}, err
	}
	source := "lima-cri/longhorn-v1"
	if powerOffHeld {
		source = "lima-poweroff/longhorn-v1"
		if !limaStopped(ctx, writer) {
			return FenceEvidence{}, errors.New("original VM power-off is no longer confirmed")
		}
	} else if !limaRuntimeStopped(ctx, target, pv.Metadata.Name, node.Status.NodeInfo.BootID) {
		return FenceEvidence{}, errors.New("original guest, CRI or CSI mount cleanup is unconfirmed")
	}
	current, err := k.get(ctx, sandboxResource, sandboxName)
	if err != nil || current.bindingVersion() != target.BindingVersion || !current.suspended() ||
		current.Metadata.Annotations[stopAnnotation] != raw || !matches(current, owner, claimUID, pv.Metadata.UID) {
		return FenceEvidence{}, errors.New("Sandbox changed during fence observation")
	}
	currentNode, err := k.get(ctx, "node", writer)
	if err != nil || currentNode.Metadata.UID != target.NodeUID || currentNode.Metadata.DeletionTimestamp != nil ||
		currentNode.Status.NodeInfo.BootID != node.Status.NodeInfo.BootID {
		return FenceEvidence{}, errors.New("original writer changed during fence observation")
	}
	return FenceEvidence{Target: target, RuntimeStopped: true, StorageFenced: true,
		Source: source, ObservedAt: time.Now().UTC(), StorageObservedAt: storageObservedAt}, nil
}

func (k Kubernetes) longhornDetached(ctx context.Context, pv fields, target FenceTarget) (time.Time, error) {
	raw, err := k.run(ctx, nil, "get", "volumes.longhorn.io", target.VolumeHandle, "-n", "longhorn-system", "-o", "json")
	var volume struct {
		Metadata struct{ DeletionTimestamp *string }
		Spec     struct{ NodeID, DataEngine string }
		Status   struct{ CurrentNodeID, State string }
	}
	if err != nil || json.Unmarshal(raw, &volume) != nil || volume.Metadata.DeletionTimestamp != nil ||
		volume.Spec.DataEngine != "v1" || volume.Spec.NodeID != "" ||
		volume.Status.CurrentNodeID != "" || volume.Status.State != "detached" {
		return time.Time{}, errors.New("Longhorn V1 has not detached the original volume")
	}
	raw, err = k.run(ctx, nil, "get", "volumeattachments.storage.k8s.io", "-o", "json")
	var attachments struct {
		Items []struct {
			Spec struct {
				Source struct{ PersistentVolumeName string }
			}
		}
	}
	if err != nil || json.Unmarshal(raw, &attachments) != nil || attachments.Items == nil {
		return time.Time{}, errors.New("could not verify Kubernetes VolumeAttachments")
	}
	for _, attachment := range attachments.Items {
		if attachment.Spec.Source.PersistentVolumeName == pv.Metadata.Name {
			return time.Time{}, errors.New("original Kubernetes VolumeAttachment remains")
		}
	}
	return time.Now().UTC(), nil
}

func limaOutput(ctx context.Context, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, "limactl", args...).Output()
	return strings.TrimSpace(string(out)), err
}

func limaStopped(ctx context.Context, writer string) bool {
	status, err := limaOutput(ctx, "list", writer, "--format", "{{.Status}}")
	return err == nil && status == "Stopped"
}

func limaRuntimeStopped(ctx context.Context, target FenceTarget, pvName, bootID string) bool {
	if bootID == "" || !fenceObjectName.MatchString(pvName) {
		return false
	}
	guest, err := limaOutput(ctx, "shell", target.Node, "--", "cat", "/proc/sys/kernel/random/boot_id")
	if err != nil || guest != bootID {
		return false
	}
	for _, kind := range []string{"ps", "pods"} {
		raw, err := limaOutput(ctx, "shell", target.Node, "--", "sudo", "k3s", "crictl", kind, "-o", "json")
		if err != nil || runtimeHasWriter([]byte(raw), kind, target.Instance) {
			return false
		}
	}
	mount := "/var/lib/kubelet/pods/" + target.Instance + "/volumes/kubernetes.io~csi/" + pvName + "/mount"
	state, err := limaOutput(ctx, "shell", target.Node, "--", "sudo", "sh", "-ec",
		"if mountpoint -q -- \"$1\"; then exit 1; fi; test ! -e \"$1\" && echo removed", "sh", mount)
	return err == nil && state == "removed"
}

func (k Kubernetes) markLimaOutOfService(ctx context.Context, writer, uid string) error {
	raw, err := k.run(ctx, nil, "get", "node", writer, "-o", "json")
	var node struct {
		Metadata struct {
			UID, ResourceVersion string
			DeletionTimestamp    *string
		}
		Spec struct{ Taints []map[string]any }
	}
	if err != nil || json.Unmarshal(raw, &node) != nil || node.Metadata.UID != uid ||
		node.Metadata.ResourceVersion == "" || node.Metadata.DeletionTimestamp != nil {
		return errors.New("original node cannot be marked out of service")
	}
	const key = "node.kubernetes.io/out-of-service"
	for _, taint := range node.Spec.Taints {
		if taint["key"] == key && taint["effect"] == "NoExecute" {
			return nil
		}
	}
	if !limaStopped(ctx, writer) {
		return errors.New("original VM must be powered off before marking it out of service")
	}
	taints := append(node.Spec.Taints, map[string]any{"key": key, "value": "nodeshutdown", "effect": "NoExecute"})
	patch, err := json.Marshal([]object{
		{"op": "test", "path": "/metadata/uid", "value": uid},
		{"op": "test", "path": "/metadata/resourceVersion", "value": node.Metadata.ResourceVersion},
		{"op": "add", "path": "/spec/taints", "value": taints},
	})
	if err != nil {
		return err
	}
	_, err = k.run(ctx, nil, "patch", "node", writer, "--type=json", "--patch", string(patch))
	return err
}
