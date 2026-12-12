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
		data, err := k.run(ctx, nil, "get", "configmap", DestructionReceiptName(request), "-n", namespace, "-o", "json")
		if err != nil {
			return DestructionEvidence{}, err
		}
		return readDestructionReceipt(data, request, time.Now())
	}
}

func readDestructionReceipt(data []byte, request DestructionObservation, now time.Time) (DestructionEvidence, error) {
	var config struct{ Data map[string]string }
	var receipt destructionReceipt
	if json.Unmarshal(data, &config) != nil || json.Unmarshal([]byte(config.Data["evidence"]), &receipt) != nil ||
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
