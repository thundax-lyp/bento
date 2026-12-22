package environment

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
)

const stopAnnotation = "bento.so/stop"

type StopTarget struct {
	Allocation
	OperationID, Instance, BindingVersion, Volume string
}

type StopState string

const (
	StopPending  StopState = "pending_confirmation"
	StopReleased StopState = "released"
)

// StopProvider advances an already accepted stop or release for the persisted binding.
// The caller closes access before calling Stop and retries with the same target.
type StopProvider interface {
	Stop(context.Context, StopTarget) (StopState, error)
}

// FenceTarget pins the node and CSI device to the control plane's original binding.
type FenceTarget struct {
	StopTarget
	Node, NodeUID, Driver, VolumeHandle string
	RequestedAt                         time.Time
}

type FenceEvidence struct {
	Target            FenceTarget
	ObservedAt        time.Time
	RuntimeStopped    bool
	StorageFenced     bool
	Source            string
	StorageObservedAt time.Time
	Quarantine        *RBDQuarantine `json:",omitempty"`
}

// FenceProbe is a trusted node/runtime and CSI-specific observer. It must verify
// the original execution is gone and the original volume can no longer be
// written by it. API object deletion or access mode alone is insufficient.
type FenceProbe func(context.Context, FenceTarget) (FenceEvidence, error)

type stopCheckpoint struct {
	Operation, Instance, Node, NodeUID, Driver, VolumeHandle string
	RequestedAt                                              time.Time
	HostPathTarget                                           *StopTarget `json:",omitempty"`
	LonghornTarget                                           *StopTarget `json:",omitempty"`
}

func (c stopCheckpoint) fence(target StopTarget) FenceTarget {
	return FenceTarget{target, c.Node, c.NodeUID, c.Driver, c.VolumeHandle, c.RequestedAt}
}

func (k Kubernetes) Stop(ctx context.Context, target StopTarget) (StopState, error) {
	if target.OperationID == "" || target.Instance == "" || target.BindingVersion == "" ||
		target.Volume == "" || target.Template == "" || target.Template != k.Template {
		return StopPending, errors.New("incomplete original environment binding")
	}
	claim, name, owner := names(target.Allocation)
	claimUID, pv, err := k.boundVolume(ctx, claim, owner)
	if err != nil {
		return StopPending, err
	}
	volumeUID := pv.Metadata.UID
	if claimUID+"/"+volumeUID != target.Volume {
		return StopPending, errors.New("original Workspace volume changed")
	}
	sandbox, err := k.get(ctx, sandboxResource, name)
	if err != nil {
		return StopPending, err
	}
	if sandbox.bindingVersion() != target.BindingVersion || !matches(sandbox, owner, claimUID, volumeUID) {
		return StopPending, errors.New("original Sandbox binding changed")
	}
	raw := sandbox.Metadata.Annotations[stopAnnotation]
	if raw == "" {
		if sandbox.Spec.OperatingMode != "Running" {
			return StopPending, errors.New("original Sandbox has no trusted stop checkpoint")
		}
		if err := k.suspend(ctx, target, claim, name, sandbox, pv); err != nil {
			return StopPending, err
		}
		return StopPending, nil
	}
	var checkpoint stopCheckpoint
	if err := json.Unmarshal([]byte(raw), &checkpoint); err != nil {
		return StopPending, err
	}
	if checkpoint.Operation != target.OperationID || checkpoint.Instance != target.Instance ||
		(checkpoint.HostPathTarget != nil && *checkpoint.HostPathTarget != target) ||
		(checkpoint.LonghornTarget != nil && *checkpoint.LonghornTarget != target) ||
		checkpoint.Driver != pv.Spec.CSI.Driver || checkpoint.VolumeHandle != pv.Spec.CSI.VolumeHandle ||
		checkpoint.Node == "" || checkpoint.NodeUID == "" || checkpoint.RequestedAt.IsZero() {
		return StopPending, errors.New("stop checkpoint does not match the original execution and volume")
	}
	if !sandbox.suspended() || checkpoint.Driver == "" || checkpoint.VolumeHandle == "" {
		return StopPending, nil
	}
	release := bindingDigest([]byte(raw))
	if recorded := sandbox.Metadata.Annotations[releasedAnnotation]; recorded != "" {
		if recorded != release {
			return StopPending, errors.New("release confirmation does not match the stop checkpoint")
		}
		return StopReleased, nil
	}
	if k.ProbeFence == nil {
		return StopPending, nil
	}
	fence := checkpoint.fence(target)
	evidence, err := k.ProbeFence(ctx, fence)
	if err != nil {
		return StopPending, err
	}
	if !evidence.confirms(fence, time.Now(), k.Timeouts.Get(config.FenceAge)) {
		return StopPending, nil
	}
	// The observer may finish after the caller or another controller changes state.
	current, err := k.get(ctx, sandboxResource, name)
	if err != nil {
		return StopPending, err
	}
	if current.Metadata.UID != sandbox.Metadata.UID || current.Metadata.Generation != sandbox.Metadata.Generation ||
		current.Metadata.Annotations[stopAnnotation] != raw || !current.suspended() ||
		!matches(current, owner, claimUID, volumeUID) {
		return StopPending, errors.New("Sandbox changed during fence verification")
	}
	currentClaimUID, currentPV, err := k.boundVolume(ctx, claim, owner)
	if err != nil {
		return StopPending, err
	}
	if currentClaimUID != claimUID || currentPV.Metadata.UID != volumeUID || currentPV.Spec.CSI != pv.Spec.CSI {
		return StopPending, errors.New("volume changed during fence verification")
	}
	err = k.patchSandbox(ctx, name, current,
		object{"op": "add", "path": "/metadata/annotations/bento.so~1released", "value": release})
	if err != nil {
		return StopPending, err
	}
	return StopReleased, nil
}

func (e FenceEvidence) confirms(target FenceTarget, now time.Time, maxAge time.Duration) bool {
	return e.Target == target && (e.RuntimeStopped || e.hasQuarantine(target)) && e.StorageFenced &&
		!e.ObservedAt.Before(target.RequestedAt) && !e.ObservedAt.After(now) && now.Sub(e.ObservedAt) <= maxAge
}

func (f fields) suspended() bool {
	if f.Spec.OperatingMode != "Suspended" || f.Metadata.Generation == 0 {
		return false
	}
	for _, c := range f.Status.Conditions {
		if c.Type == "Suspended" && c.Status == "True" && c.Reason == "PodTerminated" &&
			c.ObservedGeneration == f.Metadata.Generation {
			return true
		}
	}
	return false
}

type exitMountDeadlineKey struct{}

// WithExitMountDeadline bounds the wait for a late writer's startup probe.
// The deadline is attempt metadata, never part of the persisted fence identity.
func WithExitMountDeadline(ctx context.Context, until time.Time) context.Context {
	return context.WithValue(ctx, exitMountDeadlineKey{}, until)
}

func (pod fields) waitForExitMount(ctx context.Context, now time.Time) bool {
	until, _ := ctx.Value(exitMountDeadlineKey{}).(time.Time)
	if !now.Before(until) {
		return false
	}
	for _, c := range pod.Status.ContainerStatuses {
		if c.Name == "dsh" && c.Started != nil && *c.Started {
			return false
		}
	}
	return true
}

func (k Kubernetes) suspend(ctx context.Context, target StopTarget, claim, name string, sandbox, pv fields) error {
	pod, err := k.get(ctx, "pod", name)
	if err != nil {
		return err
	}
	owned := false
	for _, ref := range pod.Metadata.OwnerReferences {
		owned = owned || ref.Controller && ref.UID == sandbox.Metadata.UID
	}
	if !owned || pod.Metadata.UID != target.Instance || pod.Metadata.DeletionTimestamp != nil ||
		pod.Spec.NodeName == "" || !pod.mounted(claim, k.Image) {
		return errors.New("live Pod does not match the original write binding")
	}
	// The startup probe checks /workspace. Yield to the worker instead of
	// holding its transaction open. Only the subsequent fence can release.
	if pod.waitForExitMount(ctx, time.Now()) {
		return nil
	}
	node, err := k.get(ctx, "node", pod.Spec.NodeName)
	if err != nil {
		return err
	}
	if node.Metadata.UID == "" || node.Metadata.DeletionTimestamp != nil {
		return errors.New("original writer node identity is unavailable")
	}
	checkpointState := stopCheckpoint{
		Operation: target.OperationID, Instance: target.Instance, Node: pod.Spec.NodeName, NodeUID: node.Metadata.UID,
		Driver: pv.Spec.CSI.Driver, VolumeHandle: pv.Spec.CSI.VolumeHandle, RequestedAt: time.Now().UTC(),
	}
	if k.WatchHostPathFence && checkpointState.Driver == hostPathDriver {
		checkpointState.HostPathTarget = &target
	}
	if checkpointState.Driver == longhornDriver {
		checkpointState.LonghornTarget = &target
	}
	checkpoint, err := json.Marshal(checkpointState)
	if err != nil {
		return err
	}
	stamp := object{"op": "add", "path": "/metadata/annotations/bento.so~1stop", "value": string(checkpoint)}
	if sandbox.Metadata.Annotations == nil {
		stamp = object{"op": "add", "path": "/metadata/annotations", "value": map[string]string{stopAnnotation: string(checkpoint)}}
	}
	if err := k.patchSandbox(ctx, name, sandbox, stamp,
		object{"op": "replace", "path": "/spec/operatingMode", "value": "Suspended"}); err != nil {
		return fmt.Errorf("Sandbox suspension outcome unconfirmed: %w", err)
	}
	return nil
}

func (k Kubernetes) patchSandbox(ctx context.Context, name string, sandbox fields, changes ...object) error {
	guard := []object{
		{"op": "test", "path": "/metadata/uid", "value": sandbox.Metadata.UID},
		{"op": "test", "path": "/metadata/resourceVersion", "value": sandbox.Metadata.ResourceVersion},
	}
	patch, err := json.Marshal(append(guard, changes...))
	if err != nil {
		return err
	}
	_, err = k.run(ctx, nil, "patch", sandboxResource, name, "--type=json", "-p", string(patch))
	return err
}
