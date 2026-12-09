package environment

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"
)

// DestructionTarget comes from a durable, authorized destruction operation.
// The caller holds the Workspace destruction lock throughout reconciliation,
// blocks new readers and writers, and verifies cleanup of every retrieval Job.
type DestructionTarget struct {
	Released                                           StopTarget
	OperationID, PVName, Driver, VolumeHandle, DSHHome string
	RetrievalsDrained                                  bool
}

type DestructionResult struct {
	OnlineDeletion, CapacityRecovery, BackupStatus DestructionState
}

type DestructionState string

const (
	DestructionPending    DestructionState = "pending_confirmation"
	DestructionConfirmed  DestructionState = "confirmed"
	DestructionUnobserved DestructionState = "unobserved"
)

type DestructionEvidence struct {
	Target                           DestructionTarget
	ObservedAt                       time.Time
	OnlineDeleted, CapacityRecovered bool
}

// DestructionProbe observes the exact backend volume and its storage accounting.
// API object absence alone does not establish either result.
type DestructionProbe func(context.Context, DestructionTarget) (DestructionEvidence, error)

type KubernetesDestroyer struct {
	Provider, Deleter Kubernetes
	Probe             DestructionProbe
}

func (d KubernetesDestroyer) Destroy(ctx context.Context, target DestructionTarget) (DestructionResult, error) {
	result := DestructionResult{DestructionPending, DestructionPending, DestructionUnobserved}
	stopped := target.Released
	claimUID, pvUID, ok := strings.Cut(stopped.Volume, "/")
	if !ok || claimUID == "" || pvUID == "" || strings.Contains(pvUID, "/") ||
		target.OperationID == "" || target.OperationID == stopped.OperationID ||
		stopped.OperationID == "" || stopped.Instance == "" || stopped.BindingVersion == "" ||
		stopped.WorkspaceID == "" || stopped.MemberID == "" || stopped.Key == "" ||
		stopped.Template == "" || stopped.Template != d.Provider.Template ||
		target.PVName == "" || target.Driver == "" || target.VolumeHandle == "" ||
		target.DSHHome != dshWorkspaceHome || !target.RetrievalsDrained ||
		d.Provider.Namespace == "" || d.Provider.Namespace != d.Deleter.Namespace || d.Probe == nil {
		return result, errors.New("destruction prerequisites are incomplete")
	}
	k := d.Provider
	claim, name, owner := names(stopped.Allocation)
	sandbox, err := k.get(ctx, sandboxResource, name)
	if err != nil || !matches(sandbox, owner, claimUID, pvUID) ||
		!sandbox.suspended() || sandbox.bindingVersion() != stopped.BindingVersion {
		return result, errors.New("original released Sandbox could not be verified")
	}
	raw := sandbox.Metadata.Annotations[stopAnnotation]
	var checkpoint stopCheckpoint
	if json.Unmarshal([]byte(raw), &checkpoint) != nil ||
		checkpoint.Operation != stopped.OperationID || checkpoint.Instance != stopped.Instance ||
		checkpoint.Driver != target.Driver || checkpoint.VolumeHandle != target.VolumeHandle ||
		checkpoint.NodeUID == "" || checkpoint.RequestedAt.IsZero() ||
		sandbox.Metadata.Annotations[releasedAnnotation] != bindingDigest([]byte(raw)) {
		return result, errors.New("original writer release could not be verified")
	}

	pvc, err := k.destructionObject(ctx, "pvc", claim)
	if err != nil {
		return result, err
	}
	pv, err := k.destructionObject(ctx, "pv", target.PVName)
	if err != nil {
		return result, err
	}
	if pvc != nil && (pvc.Metadata.UID != claimUID || pvc.Metadata.Labels["bento-owner"] != owner ||
		pvc.Spec.VolumeName != target.PVName) {
		return result, errors.New("original PVC identity changed")
	}
	if pv != nil {
		ref := pv.Spec.ClaimRef
		if pv.Metadata.UID != pvUID || ref.UID != claimUID || ref.Name != claim || ref.Namespace != k.Namespace ||
			pv.Spec.CSI.Driver != target.Driver || pv.Spec.CSI.VolumeHandle != target.VolumeHandle ||
			pv.Spec.PersistentVolumeReclaimPolicy != "Delete" ||
			pv.Metadata.Annotations["pv.kubernetes.io/provisioned-by"] != target.Driver {
			return result, errors.New("original PV identity or reclaim policy changed")
		}
	}
	if pvc != nil && pvc.Metadata.DeletionTimestamp == nil {
		if pv == nil || pv.Metadata.DeletionTimestamp != nil || pv.Status.Phase != "Bound" ||
			pvc.Status.Phase != "Bound" || !slices.Contains(pv.Metadata.Finalizers, "external-provisioner.volume.kubernetes.io/finalizer") {
			return result, errors.New("original binding is not ready for CSI reclamation")
		}
		if err := k.confirmNoConsumers(ctx, claim); err != nil {
			return result, err
		}
		path := "/api/v1/namespaces/" + url.PathEscape(k.Namespace) + "/persistentvolumeclaims/" + url.PathEscape(claim)
		if pvc.Metadata.ResourceVersion == "" {
			return result, errors.New("original PVC resource version is unavailable")
		}
		options, _ := json.Marshal(object{"preconditions": object{"uid": claimUID, "resourceVersion": pvc.Metadata.ResourceVersion}})
		_, err := d.Deleter.run(ctx, options, "delete", "--raw", path, "-f", "-")
		return result, err
	}
	if pvc != nil || pv != nil {
		return result, nil
	}
	observingSince := time.Now()
	evidence, err := d.Probe(ctx, target)
	if err != nil {
		return result, err
	}
	if evidence.Target != target || evidence.ObservedAt.Before(observingSince) || evidence.ObservedAt.After(time.Now()) {
		return result, errors.New("destruction evidence does not match the current observation")
	}
	if evidence.OnlineDeleted {
		result.OnlineDeletion = DestructionConfirmed
	}
	if evidence.CapacityRecovered {
		result.CapacityRecovery = DestructionConfirmed
	}
	return result, nil
}

func (k Kubernetes) destructionObject(ctx context.Context, resource, name string) (*fields, error) {
	if strings.HasPrefix(name, "-") || strings.ContainsAny(name, "/ \t\r\n") {
		return nil, errors.New("invalid destruction object name")
	}
	data, err := k.run(ctx, nil, "get", resource, name, "--ignore-not-found", "-o", "json")
	if err != nil || len(data) == 0 {
		return nil, err
	}
	var f fields
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	return &f, nil
}

func (k Kubernetes) confirmNoConsumers(ctx context.Context, claim string) error {
	data, err := k.run(ctx, nil, "get", "pods", "-o", "json")
	if err != nil {
		return err
	}
	var result struct{ Items []fields }
	if err := json.Unmarshal(data, &result); err != nil {
		return err
	}
	if result.Items == nil {
		return errors.New("volume consumer list is unavailable")
	}
	for _, pod := range result.Items {
		for _, volume := range pod.Spec.Volumes {
			if volume.PersistentVolumeClaim.ClaimName == claim {
				return errors.New("a Pod still references the original PVC")
			}
		}
	}
	return nil
}
