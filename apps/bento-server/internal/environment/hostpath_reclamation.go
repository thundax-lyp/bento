package environment

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// ObserveHostPathReclamation reads the pinned HostPath CSI fixture only.
func (k Kubernetes) ObserveHostPathReclamation(ctx context.Context, request DestructionObservation) (CSIReclamationReceipt, error) {
	const controllerName = "csi-hostpathplugin-0"
	const image = "registry.k8s.io/sig-storage/hostpathplugin:v1.17.1"
	k.Namespace = "default"
	controller, err := k.get(ctx, "pod", controllerName)
	if err != nil || controller.Metadata.UID == "" {
		return CSIReclamationReceipt{}, errors.New("fixture CSI controller identity unavailable")
	}
	var fixtureImage bool
	for _, container := range controller.Spec.Containers {
		fixtureImage = fixtureImage || (container.Name == "hostpath" && container.Image == image)
	}
	if !fixtureImage {
		return CSIReclamationReceipt{}, errors.New("fixture CSI image changed")
	}
	logs, err := k.run(ctx, nil, "logs", controllerName, "-c", "hostpath", "--timestamps",
		"--since-time="+request.StartedAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return CSIReclamationReceipt{}, err
	}
	current, err := k.get(ctx, "pod", controllerName)
	if err != nil || current.Metadata.UID != controller.Metadata.UID {
		return CSIReclamationReceipt{}, errors.New("fixture CSI controller changed while reading the receipt")
	}
	source := "default/" + controllerName + "/hostpath/" + controller.Metadata.UID
	return hostPathReclamationReceipt(string(logs), source, request), nil
}

// hostPathReclamationReceipt reads the pinned fixture driver's timestamped logs.
// Require the actual removal log plus the successful DeleteVolume result:
// an idempotent DeleteVolume on an absent volume can also return success.
func hostPathReclamationReceipt(logs, source string, request DestructionObservation) CSIReclamationReceipt {
	if request.Target.Driver != "hostpath.csi.k8s.io" {
		return CSIReclamationReceipt{}
	}
	var removedAt time.Time
	for _, line := range strings.Split(logs, "\n") {
		stamp, body, ok := strings.Cut(line, " ")
		at, err := time.Parse(time.RFC3339Nano, stamp)
		if !ok || err != nil || at.Before(request.StartedAt) {
			continue
		}
		if strings.HasSuffix(body, " volume "+request.Target.VolumeHandle+" successfully deleted") {
			removedAt = at
		}
		if removedAt.IsZero() || at.Before(removedAt) {
			continue
		}
		_, payload, ok := strings.Cut(body, "gRPCCall: ")
		var event struct {
			Method  string
			Request struct {
				VolumeID string `json:"volume_id"`
			}
			Error, Response json.RawMessage
		}
		if ok && json.Unmarshal([]byte(payload), &event) == nil && event.Method == "/csi.v1.Controller/DeleteVolume" &&
			event.Request.VolumeID == request.Target.VolumeHandle && string(event.Error) == `""` && string(event.Response) == "{}" {
			_, pvUID, _ := strings.Cut(request.Target.Released.Volume, "/")
			return CSIReclamationReceipt{
				OperationID: request.Target.OperationID, PVUID: pvUID, Driver: request.Target.Driver,
				VolumeHandle: event.Request.VolumeID, Source: source, EventID: bindingDigest([]byte(line)), CompletedAt: at,
			}
		}
	}
	return CSIReclamationReceipt{}
}

// ObserveHostPathDestruction inspects the directory-backed HostPath fixture.
// The pinned driver removes the volume path and deletes its allocation from
// driver state before emitting the non-idempotent success log. The successful
// RPC confirms that transition; the directory check ties it to online data.
func (k Kubernetes) ObserveHostPathDestruction(ctx context.Context, request DestructionObservation) (DestructionEvidence, error) {
	handle := request.Target.VolumeHandle
	if request.Target.Driver != "hostpath.csi.k8s.io" || handle == "" ||
		handle == "." || handle == ".." || strings.Contains(handle, "/") {
		return DestructionEvidence{}, errors.New("expected a HostPath CSI volume handle")
	}
	k.Namespace = "default"
	const controllerName = "csi-hostpathplugin-0"
	controller, err := k.get(ctx, "pod", controllerName)
	if err != nil || controller.Metadata.UID == "" {
		return DestructionEvidence{}, errors.New("HostPath CSI controller identity unavailable")
	}
	receipt, err := k.ObserveHostPathReclamation(ctx, request)
	if err != nil {
		return DestructionEvidence{}, err
	}
	if _, err := k.run(ctx, nil, "exec", controllerName, "-c", "hostpath", "--", "sh", "-ec",
		`test -d /csi-data-dir && test ! -e "/csi-data-dir/$1" && test ! -L "/csi-data-dir/$1"`, "sh", handle); err != nil {
		return DestructionEvidence{}, err
	}
	current, err := k.get(ctx, "pod", controllerName)
	if err != nil || current.Metadata.UID != controller.Metadata.UID {
		return DestructionEvidence{}, errors.New("HostPath CSI controller changed during destruction observation")
	}
	at := time.Now().UTC()
	evidence := DestructionEvidence{
		Target: request.Target, ObservedAt: at, OnlineDeleted: true, StorageReceipt: receipt,
	}
	if receipt.confirms(request, at) {
		evidence.CapacityReceipt = CapacityRecoveryReceipt{
			Basis: HostPathAllocationReleased, CSIEventID: receipt.EventID, ObservedAt: at,
		}
	}
	return evidence, nil
}
