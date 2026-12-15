package environment

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
)

const (
	destructionAnnotation        = "bento.so/destruction"
	destructionStartedAnnotation = "bento.so/destruction-started-at"
)

// ErrDestructionSubmissionUnconfirmed leaves the durable operation pending.
// Retry the same target and reconcile current objects before submitting again.
var ErrDestructionSubmissionUnconfirmed = errors.New("PVC deletion submission is unconfirmed")

// DestructionTarget comes from a durable, authorized destruction operation.
// The caller holds the Workspace destruction lock throughout reconciliation,
// blocks new readers and writers, and verifies cleanup of every retrieval Job.
type DestructionTarget struct {
	Released                                           StopTarget
	OperationID, PVName, Driver, VolumeHandle, DSHHome string
	RetrievalsDrained                                  bool
	RBD                                                RBDVolume `json:",omitzero"`
}

type DestructionResult struct {
	OnlineDeletion, StorageReclamation, CapacityRecovery, BackupStatus DestructionState
	// StorageReceipt and StorageReclamationKey identify the confirmed CSI
	// reclamation independently of platform capacity accounting.
	StorageReceipt        CSIReclamationReceipt
	StorageReclamationKey string
	// CapacityRecoveryKey identifies a single capacity credit for the original
	// volume. Persist it once when applying confirmed accounting evidence.
	CapacityRecoveryKey string
	CapacityReceipt     CapacityRecoveryReceipt
}

type DestructionState string

const (
	DestructionPending    DestructionState = "pending_confirmation"
	DestructionConfirmed  DestructionState = "confirmed"
	DestructionUnobserved DestructionState = "unobserved"
)

type DestructionObservation struct {
	Target    DestructionTarget
	StartedAt time.Time
}

type CSIReclamationReceipt struct {
	OperationID, PVUID, Driver, VolumeHandle string
	Source, EventID                          string
	CompletedAt                              time.Time
}

func (r CSIReclamationReceipt) confirms(request DestructionObservation, observedAt time.Time) bool {
	_, pvUID, _ := strings.Cut(request.Target.Released.Volume, "/")
	return r.OperationID == request.Target.OperationID && r.PVUID == pvUID &&
		r.Driver == request.Target.Driver && r.VolumeHandle == request.Target.VolumeHandle &&
		r.Source != "" && r.EventID != "" && !r.CompletedAt.Before(request.StartedAt) &&
		!r.CompletedAt.After(observedAt)
}

// CapacityRecoveryReceipt identifies the backend accounting observation.
type CapacityRecoveryReceipt struct {
	Basis, CSIEventID string
	ObservedAt        time.Time
	PhysicalBytes     int64 `json:",omitempty"`
	LogicalBytes      int64 `json:",omitempty"`
}

const HostPathAllocationReleased = "hostpath_allocation_released"
const RBDAllocationReleased = "rbd_logical_allocation_released"

func (r CapacityRecoveryReceipt) confirms(csi CSIReclamationReceipt, observedAt time.Time) bool {
	if csi.EventID == "" || r.CSIEventID != csi.EventID ||
		r.ObservedAt.Before(csi.CompletedAt) || r.ObservedAt.After(observedAt) {
		return false
	}
	return r.Basis == HostPathAllocationReleased && csi.Driver == "hostpath.csi.k8s.io" && r.LogicalBytes == 0 && r.PhysicalBytes >= 0 ||
		r.Basis == RBDAllocationReleased && isRBDDriver(csi.Driver) && r.LogicalBytes > 0 && r.PhysicalBytes == 0
}

type DestructionEvidence struct {
	Target          DestructionTarget
	ObservedAt      time.Time
	OnlineDeleted   bool
	StorageReceipt  CSIReclamationReceipt
	CapacityReceipt CapacityRecoveryReceipt
	RBDAllocation   RBDAllocation
}

// DestructionProbe observes the exact backend volume and its storage accounting.
// API object absence alone does not establish either result.
type DestructionProbe func(context.Context, DestructionObservation) (DestructionEvidence, error)

type KubernetesDestroyer struct {
	HostPathMeterNamespace string
	Provider, Deleter      Kubernetes
	Probe                  DestructionProbe
}

func (d KubernetesDestroyer) Destroy(ctx context.Context, target DestructionTarget) (DestructionResult, error) {
	result := DestructionResult{
		OnlineDeletion: DestructionPending, StorageReclamation: DestructionPending,
		CapacityRecovery: DestructionPending, BackupStatus: DestructionUnobserved,
	}
	stopped := target.Released
	claimUID, pvUID, ok := strings.Cut(stopped.Volume, "/")
	if !ok || claimUID == "" || pvUID == "" || strings.Contains(pvUID, "/") ||
		target.OperationID == "" || target.OperationID == stopped.OperationID ||
		stopped.OperationID == "" || stopped.Instance == "" || stopped.BindingVersion == "" ||
		stopped.WorkspaceID == "" || stopped.MemberID == "" || stopped.Key == "" ||
		stopped.Template == "" || stopped.Template != d.Provider.Template ||
		target.PVName == "" || target.Driver == "" || target.VolumeHandle == "" ||
		(target.RBD != (RBDVolume{}) && (!isRBDDriver(target.Driver) || !target.RBD.valid())) ||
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

	targetJSON, err := json.Marshal(target)
	if err != nil {
		return result, err
	}
	marker := bindingDigest(targetJSON)
	recorded, marked := sandbox.Metadata.Annotations[destructionAnnotation]
	if marked && recorded != marker {
		return result, errors.New("original Sandbox is pinned to a different destruction target")
	}

	metered := target.Driver == "hostpath.csi.k8s.io" && d.HostPathMeterNamespace != ""
	if _, pinned := sandbox.Metadata.Annotations[meterAnnotation]; pinned && !metered {
		return result, errors.New("physical metering required by existing destruction checkpoint")
	}
	var startedAt time.Time
	if raw := sandbox.Metadata.Annotations[destructionStartedAnnotation]; raw != "" {
		startedAt, err = time.Parse(time.RFC3339Nano, raw)
		if err != nil || !marked || startedAt.After(time.Now()) || startedAt.Before(checkpoint.RequestedAt) {
			return result, errors.New("destruction checkpoint time is invalid")
		}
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
		if startedAt.IsZero() || pv != nil || pvc.Metadata.UID == claimUID ||
			pvc.Spec.VolumeName == "" || pvc.Spec.VolumeName == target.PVName {
			return result, errors.New("original PVC identity changed")
		}
		// The original submission was checkpointed and its PV is gone.
		// Only observe the pinned backend volume. Never delete the new claim.
		pvc = nil
	}
	if pv != nil {
		ref := pv.Spec.ClaimRef
		if pv.Metadata.UID != pvUID || ref.UID != claimUID || ref.Name != claim || ref.Namespace != k.Namespace ||
			pv.Spec.CSI.Driver != target.Driver || pv.Spec.CSI.VolumeHandle != target.VolumeHandle ||
			(pv.Spec.PersistentVolumeReclaimPolicy != "Delete" &&
				(pv.Spec.PersistentVolumeReclaimPolicy != "Retain" || !target.RBD.valid())) ||
			pv.Metadata.Annotations["pv.kubernetes.io/provisioned-by"] != target.Driver {
			return result, errors.New("original PV identity or reclaim policy changed")
		}
	}
	if pvc != nil && pvc.Metadata.DeletionTimestamp == nil {
		if pv == nil || pv.Metadata.DeletionTimestamp != nil || pv.Status.Phase != "Bound" ||
			pvc.Status.Phase != "Bound" {
			return result, errors.New("original binding is not ready for CSI reclamation")
		}
		protected := slices.Contains(pv.Metadata.Finalizers, "external-provisioner.volume.kubernetes.io/finalizer")
		if pv.Spec.PersistentVolumeReclaimPolicy == "Delete" && !protected {
			return result, errors.New("original PV is missing CSI deletion protection")
		}
		if target.RBD.valid() && rbdVolumeFromPV(*pv) != target.RBD {
			return result, errors.New("original RBD volume attributes changed")
		}
		if err := k.confirmNoRetrievalJobs(ctx, claim); err != nil {
			return result, err
		}
		if err := k.confirmNoConsumers(ctx, claim); err != nil {
			return result, err
		}
		path := "/api/v1/namespaces/" + url.PathEscape(k.Namespace) + "/persistentvolumeclaims/" + url.PathEscape(claim)
		if pvc.Metadata.ResourceVersion == "" {
			return result, errors.New("original PVC resource version is unavailable")
		}
		if startedAt.IsZero() {
			// Record the evidence window before any potentially ambiguous PVC DELETE.
			err := k.patchSandbox(ctx, name, sandbox,
				object{"op": "add", "path": "/metadata/annotations/bento.so~1destruction", "value": marker},
				object{"op": "add", "path": "/metadata/annotations/bento.so~1destruction-started-at", "value": time.Now().UTC().Format(time.RFC3339Nano)},
			)
			if err != nil {
				return result, err
			}
			if metered || target.RBD.valid() {
				return result, nil
			}
		}
		if target.RBD.valid() {
			request := DestructionObservation{Target: target, StartedAt: startedAt}
			evidence, err := d.Probe(ctx, request)
			if err != nil || evidence.Target != target || !evidence.RBDAllocation.confirms(request) {
				return result, errors.New("original RBD allocation is unconfirmed")
			}
			if pv.Spec.PersistentVolumeReclaimPolicy == "Retain" {
				err := d.authorizeRBDReclamation(ctx, *pv)
				return result, err
			}
		}
		if metered {
			job := meterJob(DestructionObservation{Target: target, StartedAt: startedAt})
			encoded, _ := json.Marshal(job)
			if old := sandbox.Metadata.Annotations[meterAnnotation]; old == "" {
				return result, k.patchSandbox(ctx, name, sandbox, object{"op": "add", "path": "/metadata/annotations/bento.so~1hostpath-meter", "value": string(encoded)})
			} else if old != string(encoded) {
				return result, errors.New("hostpath meter binding changed")
			}
			if _, err := k.meterBaseline(ctx, d.HostPathMeterNamespace, job); err != nil {
				return result, err
			}
		}
		options, _ := json.Marshal(object{"preconditions": object{"uid": claimUID, "resourceVersion": pvc.Metadata.ResourceVersion}})
		if _, err := d.Deleter.run(ctx, options, "delete", "--raw", path, "-f", "-"); err != nil {
			return result, fmt.Errorf("%w: %w", ErrDestructionSubmissionUnconfirmed, err)
		}
		return result, nil
	}
	if startedAt.IsZero() {
		return result, errors.New("no timed destruction checkpoint for the original binding")
	}
	if pvc != nil || pv != nil {
		return result, nil
	}
	observingSince := time.Now()
	request := DestructionObservation{Target: target, StartedAt: startedAt}
	probe := d.Probe
	if metered {
		probe = k.physicalHostPathProbe(d.HostPathMeterNamespace)
	}
	evidence, err := probe(ctx, request)
	if err != nil {
		return result, err
	}
	if evidence.Target != target || evidence.ObservedAt.Before(observingSince) || evidence.ObservedAt.After(time.Now()) {
		return result, errors.New("destruction evidence does not match the current observation")
	}
	if evidence.OnlineDeleted {
		result.OnlineDeletion = DestructionConfirmed
	}
	if receipt := evidence.StorageReceipt; receipt != (CSIReclamationReceipt{}) {
		if !receipt.confirms(request, evidence.ObservedAt) {
			return result, errors.New("CSI reclamation receipt does not match the original operation")
		}
		result.StorageReceipt = receipt
		result.StorageReclamation = DestructionConfirmed
		result.StorageReclamationKey = bindingDigest([]byte(stopped.Volume))
		if evidence.OnlineDeleted && evidence.CapacityReceipt.confirms(receipt, evidence.ObservedAt) &&
			(!isRBDDriver(target.Driver) || (evidence.RBDAllocation.confirms(request) &&
				evidence.RBDAllocation.LogicalBytes == evidence.CapacityReceipt.LogicalBytes)) {
			result.CapacityRecovery = DestructionConfirmed
			result.CapacityRecoveryKey = bindingDigest([]byte(pvUID))
			result.CapacityReceipt = evidence.CapacityReceipt
		}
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

type DestructionProvider interface {
	PrepareDestruction(context.Context, StopTarget, string) (DestructionTarget, error)
	Destroy(context.Context, DestructionTarget) (DestructionResult, error)
}

// PrepareDestruction resolves the original CSI identity before the caller
// persists it. Destroy independently checks the writer release and PVC identity.
func (d KubernetesDestroyer) PrepareDestruction(ctx context.Context, stopped StopTarget, id string) (DestructionTarget, error) {
	claim, _, owner := names(stopped.Allocation)
	claimUID, pv, err := d.Provider.boundVolume(ctx, claim, owner)
	if err != nil {
		return DestructionTarget{}, err
	}
	if claimUID+"/"+pv.Metadata.UID != stopped.Volume ||
		pv.Metadata.Name == "" || pv.Spec.CSI.Driver == "" || pv.Spec.CSI.VolumeHandle == "" {
		return DestructionTarget{}, errors.New("original CSI binding could not be verified")
	}
	target := DestructionTarget{
		Released: stopped, OperationID: id, PVName: pv.Metadata.Name,
		Driver: pv.Spec.CSI.Driver, VolumeHandle: pv.Spec.CSI.VolumeHandle,
		DSHHome: dshWorkspaceHome, RetrievalsDrained: true,
	}
	if isRBDDriver(target.Driver) {
		target.RBD = rbdVolumeFromPV(pv)
		if !target.RBD.valid() {
			return DestructionTarget{}, errors.New("original dynamically provisioned RBD identity is incomplete")
		}
	}
	return target, nil
}

// Check the Job templates as well as live Pods. A Job can still create a Pod
// while no Pod appears in the consumer list.
func (k Kubernetes) confirmNoRetrievalJobs(ctx context.Context, claim string) error {
	data, err := k.run(ctx, nil, "get", "jobs", "-o", "json")
	if err != nil {
		return err
	}
	var jobs struct {
		Items []struct {
			Spec struct {
				Template fields
			}
		}
	}
	if json.Unmarshal(data, &jobs) != nil || jobs.Items == nil {
		return errors.New("retrieval Job list is unavailable")
	}
	for _, job := range jobs.Items {
		for _, volume := range job.Spec.Template.Spec.Volumes {
			if volume.PersistentVolumeClaim.ClaimName == claim {
				return errors.New("a Job still references the original PVC")
			}
		}
	}
	return nil
}
