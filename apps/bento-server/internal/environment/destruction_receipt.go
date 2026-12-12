package environment

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// DestructionReceiptName binds the trusted report to one submission window.
func DestructionReceiptName(request DestructionObservation) string {
	data, _ := json.Marshal(request)
	return "destroy-" + bindingDigest(data)[:48]
}

type destructionReceipt struct {
	Observation     DestructionObservation
	ObservedAt      time.Time
	Source          string
	OnlineDeleted   bool
	StorageReceipt  CSIReclamationReceipt
	CapacityReceipt CapacityRecoveryReceipt
}

// ConfigMapDestructionProbe reads a trusted storage observer's receipt.
// The Provider and PVC deleter must both lack write access to those receipts.
func (k Kubernetes) ConfigMapDestructionProbe(namespace string) DestructionProbe {
	return func(ctx context.Context, request DestructionObservation) (DestructionEvidence, error) {
		if request.Target.RBD.valid() {
			return k.readRBDDestruction(ctx, namespace, request)
		}
		data, err := k.run(ctx, nil, "get", "configmap", DestructionReceiptName(request), "-n", namespace, "-o", "json")
		if err != nil {
			return DestructionEvidence{}, err
		}
		return readDestructionReceipt(data, request, time.Now())
	}
}

func (k Kubernetes) readRBDDestruction(ctx context.Context, namespace string, request DestructionObservation) (DestructionEvidence, error) {
	allocation, found, err := k.readRBDAllocation(ctx, namespace, request)
	if err != nil || !found {
		return DestructionEvidence{}, err
	}
	var config evidenceConfigMap
	found, err = k.readEvidence(ctx, namespace, DestructionReceiptName(request), &config)
	if err != nil {
		return DestructionEvidence{}, err
	}
	if !found {
		return DestructionEvidence{Target: request.Target, RBDAllocation: allocation}, nil
	}
	evidence, err := decodeDestructionEvidence(config.Data["evidence"], request, time.Now())
	if err != nil {
		return DestructionEvidence{}, err
	}
	if evidence.StorageReceipt.EventID != allocation.eventID() ||
		evidence.CapacityReceipt.Basis != RBDAllocationReleased ||
		evidence.CapacityReceipt.LogicalBytes != allocation.LogicalBytes {
		return DestructionEvidence{}, errors.New("RBD recovery does not match the original logical allocation")
	}
	evidence.RBDAllocation = allocation
	return evidence, nil
}

type evidenceConfigMap struct {
	Immutable bool
	Data      map[string]string
}

func (k Kubernetes) readEvidence(ctx context.Context, namespace, name string, config *evidenceConfigMap) (bool, error) {
	data, err := k.run(ctx, nil, "get", "configmap", name, "-n", namespace, "--ignore-not-found", "-o", "json")
	if err != nil || len(data) == 0 {
		return false, err
	}
	if json.Unmarshal(data, config) != nil || !config.Immutable {
		return false, errors.New("RBD evidence must be an immutable ConfigMap")
	}
	return true, nil
}

func (k Kubernetes) readRBDAllocation(ctx context.Context, namespace string, request DestructionObservation) (RBDAllocation, bool, error) {
	var config evidenceConfigMap
	var allocation RBDAllocation
	found, err := k.readEvidence(ctx, namespace, DestructionReceiptName(request)+"-rbd", &config)
	if err != nil || !found {
		return allocation, found, err
	}
	if json.Unmarshal([]byte(config.Data["evidence"]), &allocation) != nil || !allocation.confirms(request) {
		return RBDAllocation{}, false, errors.New("invalid original RBD allocation evidence")
	}
	return allocation, true, nil
}

func (k Kubernetes) createEvidence(ctx context.Context, namespace, name string, receipt any) error {
	data, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	manifest, err := json.Marshal(object{
		"apiVersion": "v1", "kind": "ConfigMap", "immutable": true,
		"metadata": object{"name": name, "namespace": namespace}, "data": object{"evidence": string(data)},
	})
	if err != nil {
		return err
	}
	_, err = k.run(ctx, manifest, "create", "-n", namespace, "-f", "-")
	return err
}

func readDestructionReceipt(data []byte, request DestructionObservation, now time.Time) (DestructionEvidence, error) {
	var config struct{ Data map[string]string }
	if err := json.Unmarshal(data, &config); err != nil {
		return DestructionEvidence{}, errors.New("invalid destruction receipt ConfigMap")
	}
	return decodeDestructionEvidence(config.Data["evidence"], request, now)
}

func decodeDestructionEvidence(data string, request DestructionObservation, now time.Time) (DestructionEvidence, error) {
	var receipt destructionReceipt
	if json.Unmarshal([]byte(data), &receipt) != nil ||
		receipt.Observation.Target != request.Target || !receipt.Observation.StartedAt.Equal(request.StartedAt) ||
		receipt.Source == "" || receipt.ObservedAt.Before(request.StartedAt) || receipt.ObservedAt.After(now) {
		return DestructionEvidence{}, errors.New("missing or mismatched destruction receipt")
	}
	if receipt.StorageReceipt != (CSIReclamationReceipt{}) && !receipt.StorageReceipt.confirms(request, receipt.ObservedAt) {
		return DestructionEvidence{}, errors.New("invalid CSI reclamation receipt")
	}
	if receipt.CapacityReceipt != (CapacityRecoveryReceipt{}) &&
		(!receipt.OnlineDeleted || !receipt.CapacityReceipt.confirms(receipt.StorageReceipt, receipt.ObservedAt)) {
		return DestructionEvidence{}, errors.New("invalid capacity recovery receipt")
	}
	return DestructionEvidence{Target: request.Target, ObservedAt: now,
		OnlineDeleted: receipt.OnlineDeleted, StorageReceipt: receipt.StorageReceipt, CapacityReceipt: receipt.CapacityReceipt}, nil
}

// PublishHostPathDestructionReceipt is run by the independent fixture observer.
func (k Kubernetes) PublishHostPathDestructionReceipt(ctx context.Context, namespace string, request DestructionObservation) error {
	evidence, err := k.ObserveHostPathDestruction(ctx, request)
	if err != nil {
		return err
	}
	// Publish this fixture's complete receipt only. A later observation after
	// log rotation must not replace evidence already available to the worker.
	if evidence.CapacityReceipt == (CapacityRecoveryReceipt{}) {
		return errors.New("HostPath allocation release is unconfirmed")
	}
	data, err := json.Marshal(destructionReceipt{
		Observation: request, ObservedAt: evidence.ObservedAt, Source: evidence.StorageReceipt.Source,
		OnlineDeleted: evidence.OnlineDeleted, StorageReceipt: evidence.StorageReceipt, CapacityReceipt: evidence.CapacityReceipt,
	})
	if err != nil {
		return err
	}
	name := DestructionReceiptName(request)
	manifest, err := json.Marshal(object{
		"apiVersion": "v1", "kind": "ConfigMap",
		"metadata": object{"name": name, "namespace": namespace}, "data": object{"evidence": string(data)},
	})
	if err != nil {
		return err
	}
	_, err = k.run(ctx, manifest, "apply", "-n", namespace, "-f", "-")
	return err
}
