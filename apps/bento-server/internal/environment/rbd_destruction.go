package environment

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

type RBDVolume struct {
	ClusterID, Pool, Namespace, Image string
}

type RBDAllocation struct {
	Observation   DestructionObservation
	FSID, ImageID string
	LogicalBytes  int64
}

func isRBDDriver(driver string) bool {
	return driver == "rbd.csi.ceph.com" || strings.HasSuffix(driver, ".rbd.csi.ceph.com")
}

func (v RBDVolume) valid() bool {
	for _, value := range []string{v.ClusterID, v.Pool, v.Image} {
		if value == "" || strings.ContainsAny(value, "/@ \t\n\r") {
			return false
		}
	}
	return !strings.ContainsAny(v.Namespace, "/@ \t\n\r")
}

func rbdVolumeFromPV(pv fields) RBDVolume {
	attributes := pv.Spec.CSI.VolumeAttributes
	if attributes.StaticVolume == "true" {
		return RBDVolume{}
	}
	return RBDVolume{
		ClusterID: attributes.ClusterID, Pool: attributes.Pool,
		Namespace: attributes.RadosNamespace, Image: attributes.ImageName,
	}
}

func (a RBDAllocation) confirms(request DestructionObservation) bool {
	return a.Observation.Target == request.Target && a.Observation.StartedAt.Equal(request.StartedAt) &&
		a.FSID != "" && a.ImageID != "" && a.LogicalBytes > 0
}

func (a RBDAllocation) eventID() string {
	return bindingDigest([]byte(DestructionReceiptName(a.Observation) + "-rbd/" + a.FSID + "/" + a.ImageID))
}

func (d KubernetesDestroyer) authorizeRBDReclamation(ctx context.Context, pv fields) error {
	if pv.Metadata.ResourceVersion == "" {
		return errors.New("original RBD PV resource version is unavailable")
	}
	patch, err := json.Marshal([]object{
		{"op": "test", "path": "/metadata/uid", "value": pv.Metadata.UID},
		{"op": "test", "path": "/metadata/resourceVersion", "value": pv.Metadata.ResourceVersion},
		{"op": "test", "path": "/spec/persistentVolumeReclaimPolicy", "value": "Retain"},
		{"op": "replace", "path": "/spec/persistentVolumeReclaimPolicy", "value": "Delete"},
	})
	if err != nil {
		return err
	}
	_, err = d.Deleter.run(ctx, nil, "patch", "pv", pv.Metadata.Name, "--type=json", "-p", string(patch))
	return err
}

// RBDDestructionObserver uses a read-only Ceph client whose cluster and pool
// are configured independently of an operation. Its Kubernetes identity may
// create immutable evidence, but has no permissions to mutate PVCs or PVs.
type RBDDestructionObserver struct {
	Kubernetes
	EvidenceNamespace                     string
	ClusterID, FSID, Pool, RadosNamespace string
}

func (o RBDDestructionObserver) Publish(ctx context.Context, request DestructionObservation) error {
	v := request.Target.RBD
	if !isRBDDriver(request.Target.Driver) || !v.valid() || request.StartedAt.IsZero() ||
		request.StartedAt.After(time.Now()) || v.ClusterID != o.ClusterID || v.Pool != o.Pool ||
		v.Namespace != o.RadosNamespace || o.FSID == "" {
		return errors.New("RBD target does not match the observer's configured cluster and pool")
	}
	fsid, err := exec.CommandContext(ctx, "ceph", "fsid").Output()
	if err != nil || strings.TrimSpace(string(fsid)) != o.FSID {
		return errors.New("RBD observer connected to an unexpected Ceph cluster")
	}
	allocationName := DestructionReceiptName(request) + "-rbd"
	allocation, found, err := o.readRBDAllocation(ctx, o.EvidenceNamespace, request)
	if err != nil {
		return err
	}
	if !found {
		return o.captureAllocation(ctx, request, allocationName)
	}
	if allocation.FSID != o.FSID {
		return errors.New("original allocation belongs to a different Ceph cluster")
	}
	if evidence, err := o.readRBDDestruction(ctx, o.EvidenceNamespace, request); err != nil {
		return err
	} else if evidence.CapacityReceipt.Basis == RBDAllocationReleased {
		return nil
	}
	if _, exists, err := o.lookup(ctx, "pv", request.Target.PVName); err != nil || exists {
		return errors.New("original RBD PV removal is unconfirmed")
	}
	if err := o.confirmImageGone(ctx, allocation); err != nil {
		return err
	}
	at := time.Now().UTC()
	_, pvUID, _ := strings.Cut(request.Target.Released.Volume, "/")
	event := allocation.eventID()
	return o.createEvidence(ctx, o.EvidenceNamespace, DestructionReceiptName(request), destructionReceipt{
		Observation: request, ObservedAt: at, Source: "ceph-rbd", OnlineDeleted: true,
		StorageReceipt: CSIReclamationReceipt{
			OperationID: request.Target.OperationID, PVUID: pvUID,
			Driver: request.Target.Driver, VolumeHandle: request.Target.VolumeHandle,
			Source: "ceph-rbd", EventID: event, CompletedAt: at,
		},
		CapacityReceipt: CapacityRecoveryReceipt{
			Basis: RBDAllocationReleased, CSIEventID: event, ObservedAt: at, LogicalBytes: allocation.LogicalBytes,
		},
	})
}

func (o RBDDestructionObserver) captureAllocation(ctx context.Context, request DestructionObservation, name string) error {
	target := request.Target
	pv, err := o.get(ctx, "pv", target.PVName)
	claimUID, pvUID, ok := strings.Cut(target.Released.Volume, "/")
	claim, _, _ := names(target.Released.Allocation)
	if err != nil || !ok || claimUID == "" || pvUID == "" ||
		pv.Metadata.UID != pvUID || pv.Metadata.DeletionTimestamp != nil || pv.Status.Phase != "Bound" ||
		pv.Spec.ClaimRef.UID != claimUID || pv.Spec.ClaimRef.Name != claim ||
		pv.Spec.ClaimRef.Namespace != o.Namespace || pv.Spec.CSI.Driver != target.Driver ||
		pv.Spec.CSI.VolumeHandle != target.VolumeHandle || rbdVolumeFromPV(pv) != target.RBD {
		return errors.New("cannot capture an allocation for a changed RBD binding")
	}
	var image struct {
		ID   string
		Size int64
	}
	if err := o.runRBD(ctx, &image, "info", "--image", target.RBD.Image); err != nil {
		return err
	}
	allocation := RBDAllocation{Observation: request, FSID: o.FSID, ImageID: image.ID, LogicalBytes: image.Size}
	if !allocation.confirms(request) {
		return errors.New("original RBD image identity or size is unavailable")
	}
	return o.createEvidence(ctx, o.EvidenceNamespace, name, allocation)
}

func (o RBDDestructionObserver) confirmImageGone(ctx context.Context, allocation RBDAllocation) error {
	var images []struct{ ID, Image string }
	if err := o.runRBD(ctx, &images, "ls", "--long"); err != nil {
		return err
	}
	imageName := allocation.Observation.Target.RBD.Image
	for _, image := range images {
		if image.ID == allocation.ImageID || image.Image == imageName {
			return errors.New("original RBD image is still present")
		}
	}
	var trash []struct{ ID, Name string }
	if err := o.runRBD(ctx, &trash, "trash", "ls"); err != nil {
		return err
	}
	for _, image := range trash {
		if image.ID == allocation.ImageID || image.Name == imageName {
			return errors.New("original RBD image is still in the trash")
		}
	}
	return nil
}

func (o RBDDestructionObserver) runRBD(ctx context.Context, result any, args ...string) error {
	options := []string{"--pool", o.Pool, "--format", "json"}
	if o.RadosNamespace != "" {
		options = append(options, "--namespace", o.RadosNamespace)
	}
	raw, err := exec.CommandContext(ctx, "rbd", append(options, args...)...).Output()
	if err != nil {
		return fmt.Errorf("RBD observation: %w", err)
	}
	if len(raw) == 0 || string(raw) == "null" || json.Unmarshal(raw, result) != nil {
		return errors.New("invalid RBD observation")
	}
	return nil
}
